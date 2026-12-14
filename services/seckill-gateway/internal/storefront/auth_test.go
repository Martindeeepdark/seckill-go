package storefront

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type inbox struct{ code string }

func (i *inbox) Send(_ context.Context, _ string, code string) error { i.code = code; return nil }

func TestSessionBoundary(t *testing.T) {
	m := miniredis.RunT(t)
	db := redis.NewClient(&redis.Options{Addr: m.Addr()})
	defer db.Close()
	box := &inbox{}
	s := &Store{db: db, key: []byte(strings.Repeat("k", 32)), origin: "https://store.example", secure: true, mode: "wallet", mail: box}
	r := gin.New()
	r.Use(s.Boundary())
	Routes{Store: s}.Register(r)
	r.GET("/api/me", func(c *gin.Context) { c.String(200, "%s", c.GetHeader("X-User-Id")) })
	var cookie *http.Cookie
	call := func(route, origin, code string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method, path := "POST", "/api/session/"+route
		if route == "me" {
			method, path = "GET", "/api/me"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(`{"email":"demo@example.org","code":"`+code+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User-Id", "123")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Store-Action", "1")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}
		return w
	}
	if call("me", "", "", 200).Body.Len() != 0 {
		t.Fatal("trusted forged identity")
	}
	call("send", "https://other.example", "", 403)
	call("send", s.origin, "", 200)
	call("send", s.origin, "", 429)
	resp := call("verify", s.origin, box.code, 200)
	cookie = resp.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode && cookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("invalid cookie flags")
	}
	call("verify", s.origin, box.code, 401)
	if call("me", "", "", 200).Body.String() != s.subject("demo@example.org") {
		t.Fatal("invalid identity")
	}
	call("logout", s.origin, "", 204)
	if call("me", "", "", 200).Body.Len() != 0 {
		t.Fatal("session survived logout")
	}
	m.FastForward(time.Minute)
	call("send", s.origin, "", 200)
	for range 5 {
		call("verify", s.origin, "xxxxxx", 401)
	}
	call("verify", s.origin, box.code, 401)
	m.FastForward(6 * time.Minute)
	call("send", s.origin, "", 200)
	m.FastForward(6 * time.Minute)
	call("verify", s.origin, box.code, 401)
}
