// Package dashboard exposes the optional operations console on a dedicated listener.
package dashboard

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Martindeeepdark/go-common/job"
)

//go:embed index.html app.js style.css
var assets embed.FS

type Broker interface {
	Retry(context.Context, string, string) error
	Depths(context.Context, string) map[string]map[string]uint64
}

type Console struct {
	Store        *job.Store
	Broker       Broker
	Queue, Group string
	jaeger       string
}

// Serve is disabled unless a token is configured. Never accept tokens in the URL.
func (c Console) Serve(ctx context.Context) error {
	token := os.Getenv("JOB_DASHBOARD_TOKEN")
	if token == "" {
		return nil
	}
	if len(token) < 16 || strings.TrimSpace(token) != token {
		return errors.New("JOB_DASHBOARD_TOKEN must have at least 16 characters and no surrounding whitespace")
	}
	if c.Store == nil || c.Broker == nil {
		return errors.New("job dashboard requires NATS and Redis")
	}
	addr := os.Getenv("JOB_DASHBOARD_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8090"
	}
	c.jaeger = strings.TrimRight(os.Getenv("JAEGER_UI_URL"), "/")
	if c.jaeger == "" {
		c.jaeger = "http://127.0.0.1:16686"
	}
	u, err := url.Parse(c.jaeger)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid JAEGER_UI_URL")
	}
	srv := http.Server{Addr: addr, Handler: c.handler(token), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("job dashboard: %w", err)
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(stop)
		case <-done:
		}
	}()
	defer close(done)
	if err = srv.Serve(listener); errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (c Console) handler(token string) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/overview", c.overview)
	api.HandleFunc("POST /api/pause", c.control)
	api.HandleFunc("POST /api/resume", c.control)
	api.HandleFunc("POST /api/retry/{id}", c.control)
	static := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		switch r.URL.Path {
		case "/", "/style.css", "/app.js":
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				static.ServeHTTP(w, r)
				return
			}
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 13*time.Second)
		defer cancel()
		api.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (c Console) control(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	actor := "operator@" + host
	var err error
	if id := r.PathValue("id"); id != "" {
		if _, e := hex.DecodeString(id); len(id) != 32 || e != nil {
			http.Error(w, "invalid id", 400)
			return
		}
		err = c.Broker.Retry(r.Context(), id, actor)
	} else {
		err = c.Store.SetPaused(r.Context(), c.Queue, actor, r.URL.Path == "/api/pause")
	}
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, job.ErrMissing):
		http.Error(w, "expired", 404)
	case errors.Is(err, job.ErrConflict), errors.Is(err, job.ErrPaused):
		http.Error(w, "state changed or paused", 409)
	default:
		http.Error(w, "operation unavailable", 503)
	}
}

type metrics struct {
	Sample    int   `json:"sample"`
	Succeeded int   `json:"succeeded"`
	Minute    int   `json:"minute"`
	P99       int64 `json:"p99"`
}

func summarize(rows []job.Record, now time.Time) metrics {
	var m metrics
	var times []int64
	for _, r := range rows {
		if r.State != job.Succeeded && r.State != job.Failed {
			continue
		}
		if r.State == job.Succeeded {
			m.Succeeded++
		}
		if now.Sub(r.UpdatedAt) < time.Minute {
			m.Minute++
		}
		times = append(times, r.DurationMS)
	}
	if m.Sample = len(times); m.Sample != 0 {
		slices.Sort(times)
		m.P99 = times[(99*m.Sample+99)/100-1]
	}
	return m
}

func (c Console) overview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	q := r.URL.Query()
	offset, err := strconv.ParseInt("0"+q.Get("offset"), 10, 64)
	state := q.Get("state")
	if err != nil || offset < 0 || !slices.Contains([]string{"", "all", job.Pending, job.Running, job.Succeeded, job.Failed, job.Retrying, job.Skipped}, state) || len(q.Get("order")) > 128 {
		http.Error(w, "invalid filter", 400)
		return
	}
	s, err := c.Store.Snapshot(ctx, state, offset)
	if err != nil {
		http.Error(w, "ledger unavailable", 503)
		return
	}
	if ref := q.Get("order"); ref != "" {
		row, e := c.Store.Get(ctx, job.ID("close_order", ref))
		s.Runs = []job.Record{}
		if e == nil {
			s.Runs = append(s.Runs, row)
		} else if !errors.Is(e, job.ErrMissing) {
			http.Error(w, "ledger unavailable", 503)
			return
		}
	}
	paused, err := c.Store.Paused(ctx, c.Queue)
	if err != nil {
		http.Error(w, "ledger unavailable", 503)
		return
	}
	now := time.Now()
	m := summarize(s.Recent, now)
	s.Recent = nil
	depths := c.Broker.Depths(ctx, c.Group)
	alerts := []string{}
	for _, queue := range []string{c.Queue, "schedule"} {
		if !slices.ContainsFunc(s.Workers, func(h job.Heartbeat) bool { return h.Queue == queue }) {
			alerts = append(alerts, queue+" 没有在线 Worker")
		}
	}
	if paused {
		alerts = append(alerts, "关单队列已暂停")
	}
	if n := s.Counts[job.Failed]; n > 0 {
		alerts = append(alerts, fmt.Sprintf("%d 条失败记录待排查", n))
	}
	for k, d := range depths {
		if d == nil {
			alerts = append(alerts, k+" 无法读取队列深度")
		}
	}
	for k, t := range s.Schedules {
		if now.After(t.Last.Next.Add(max(30*time.Second, time.Duration(t.IntervalMS)*time.Millisecond))) {
			alerts = append(alerts, k+" 超过预期执行时间")
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"snapshot": s, "paused": paused, "queue": c.Queue, "metrics": m, "depths": depths, "alerts": alerts, "jaeger": c.jaeger, "now": now})
}
