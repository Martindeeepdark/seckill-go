package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Martindeeepdark/go-common/job"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type fakeBroker struct{ retried string }

func (b *fakeBroker) Retry(_ context.Context, id, actor string) error {
	b.retried = id
	return job.ErrConflict
}
func (*fakeBroker) Depths(context.Context, string) map[string]map[string]uint64 { return nil }

func TestConsole(t *testing.T) {
	const token = "test-token-not-for-production"
	db := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { _ = db.Close() })
	store := job.NewStore(db, "test", time.Hour)
	broker := new(fakeBroker)
	handler := Console{Store: store, Queue: "q", Broker: broker}.handler(token)
	request := func(method, path string, auth bool, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s status=%d body=%s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	request(http.MethodGet, "/", false, 200)
	request("GET", "/api/overview?token="+token, false, 401)
	request("POST", "/api/pause", false, 401)
	request("GET", "/api/pause", true, 405)
	request("POST", "/api/pause", true, 204)
	request("GET", "/api/overview?state=wrong", true, 400)
	if !strings.Contains(request("GET", "/api/overview", true, 200), `"paused":true`) {
		t.Fatal("pause lost")
	}
	request("POST", "/api/resume", true, 204)
	request("POST", "/api/retry/invalid", true, 400)
	if broker.retried != "" {
		t.Fatal("unexpected publish")
	}
	id := job.ID("close_order", "42")
	request("POST", "/api/retry/"+id, true, 409)
	if broker.retried != id {
		t.Fatal("wrong replay id")
	}
	if err := store.Published(t.Context(), job.Record{Name: "close_order", Ref: "42", Queue: "q"}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(request("GET", "/api/overview?order=42", true, 200), id) {
		t.Fatal("missing order")
	}
}

func TestMetrics(t *testing.T) {
	now := time.Now()
	rows := []job.Record{{State: job.Skipped, DurationMS: 9999, UpdatedAt: now}, {State: job.Failed, DurationMS: 20, UpdatedAt: now.Add(-time.Hour)}, {State: job.Succeeded, DurationMS: 5, UpdatedAt: now}}
	got := summarize(rows, now)
	if got != (metrics{Sample: 2, Succeeded: 1, Minute: 1, P99: 20}) {
		t.Fatal(got)
	}
}
