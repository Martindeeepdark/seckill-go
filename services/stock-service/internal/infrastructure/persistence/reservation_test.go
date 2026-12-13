package persistence

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func reservationStore(t *testing.T) (*RedisStore, *miniredis.Miniredis) {
	t.Helper()
	m := miniredis.RunT(t)
	s, err := NewRedisStore(context.Background(), m.Addr(), "", 0, NewMemoryStore())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.cache.Close() })
	if err := m.Set(redisStockKey("A", "S"), "10"); err != nil {
		t.Fatal(err)
	}
	return s, m
}

func TestReservationReplay(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name                string
		limit               int64
		deduct, release     int
		wantStock, wantUsed string
	}{
		{"replay at limit", 1, 2, 0, "9", "1"},
		{"replay with headroom", 3, 2, 0, "9", "1"},
		{"release twice", 1, 1, 2, "10", "0"},
		{"release unknown", 1, 0, 1, "10", "0"},
		{"unlimited", 0, 1, 1, "10", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := reservationStore(t)
			for i := 0; i < tc.deduct; i++ {
				ok, err := s.DeductStockWithLimit(ctx, "A", "S", 7, 1, tc.limit, "O1")
				if err != nil || !ok {
					t.Errorf("reserve attempt %d: ok=%t err=%v", i+1, ok, err)
				}
			}
			for i := 0; i < tc.release; i++ {
				if err := s.ReleaseStock(ctx, "A", "S", 7, 1, "O1"); err != nil {
					t.Fatal(err)
				}
			}
			stock, _ := m.Get(redisStockKey("A", "S"))
			key := redisUserPurchaseKey(7, "A", "S")
			used := "0"
			if m.Exists(key) {
				used, _ = m.Get(key)
			}
			if stock != tc.wantStock || used != tc.wantUsed {
				t.Errorf("stock=%s quota=%s, want stock=%s quota=%s", stock, used, tc.wantStock, tc.wantUsed)
			}
		})
	}
}

func TestReservationConcurrent(t *testing.T) {
	s, m := reservationStore(t)
	ctx := context.Background()
	for _, release := range []bool{false, true} {
		var wg sync.WaitGroup
		for i := 0; i < 32; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if release {
					if err := s.ReleaseStock(ctx, "A", "S", 7, 1, "O1"); err != nil {
						t.Error(err)
					}
				} else if ok, err := s.DeductStockWithLimit(ctx, "A", "S", 7, 1, 32, "O1"); !ok || err != nil {
					t.Errorf("reserve ok=%t err=%v", ok, err)
				}
			}()
		}
		wg.Wait()
		stock, _ := m.Get(redisStockKey("A", "S"))
		key := redisUserPurchaseKey(7, "A", "S")
		used := "0"
		if m.Exists(key) {
			used, _ = m.Get(key)
		}
		if !release && (stock != "9" || used != "1" || m.TTL(key) != 24*time.Hour) {
			t.Errorf("after 32 reserves stock=%s used=%s ttl=%v", stock, used, m.TTL(key))
		}
		if release && (stock != "10" || used != "0") {
			t.Errorf("after 32 releases stock=%s used=%s", stock, used)
		}
	}
}

func TestLegacyStockRead(t *testing.T) {
	s, m := reservationStore(t)
	m.Del(redisStockKey("A", "S"))
	if err := m.Set(legacyRedisStockKey("A", "S"), "7"); err != nil {
		t.Fatal(err)
	}
	got, err := s.PeekStock(context.Background(), "A", "S")
	if err != nil || got != 7 {
		t.Fatalf("first read of legacy stock: got=%d err=%v", got, err)
	}
}

func TestStockRejectionAndRedisError(t *testing.T) {
	s, m := reservationStore(t)
	ctx := context.Background()
	if ok, err := s.DeductStockWithLimit(ctx, "A", "S", 7, 1, 1, "O1"); err != nil || !ok {
		t.Fatalf("first reserve=%t err=%v", ok, err)
	}
	for _, tc := range []struct {
		sku        string
		qty, limit int64
	}{{"S", 1, 1}, {"S", 10, 20}, {"unknown", 1, 2}} {
		if ok, err := s.DeductStockWithLimit(ctx, "A", tc.sku, 7, tc.qty, tc.limit, "O2"); err != nil || ok {
			t.Fatalf("wanted business rejection: ok=%t err=%v", ok, err)
		}
	}
	if stock, _ := m.Get(redisStockKey("A", "S")); stock != "9" {
		t.Fatalf("stock=%s", stock)
	}
	if used, _ := m.Get(redisUserPurchaseKey(7, "A", "S")); used != "1" {
		t.Fatalf("quota=%s", used)
	}
	if err := m.Set(redisUserPurchaseKey(7, "A", "S"), "bad"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.DeductStockWithLimit(ctx, "A", "S", 7, 1, 2, "O3"); err == nil || ok {
		t.Fatalf("corrupt counter: ok=%t err=%v", ok, err)
	}
}

func TestReservationCleanup(t *testing.T) {
	for _, skus := range [][]string{nil, {"S"}} {
		s, m := reservationStore(t)
		ctx := context.Background()
		if ok, err := s.DeductStockWithLimit(ctx, "A", "S", 7, 1, 2, "O1"); err != nil || !ok {
			t.Fatalf("reserve=%t err=%v", ok, err)
		}
		if _, err := s.CleanupActivityStock(ctx, "A", skus); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{redisStockKey("A", "S"), redisReservedKey("A", "S"), redisReservationMetaKey("A", "S")} {
			if m.Exists(k) {
				t.Fatalf("cleanup left %q", k)
			}
		}
		if !m.Exists(redisUserPurchaseKey(7, "A", "S")) {
			t.Fatal("purchase cleanup should be separate")
		}
	}
}

func TestReleaseLegacyReservation(t *testing.T) {
	s, m := reservationStore(t)
	ctx := context.Background()
	if _, err := m.SAdd(redisReservedKey("A", "S"), "old"); err != nil {
		t.Fatal(err)
	}
	if err := m.Set(redisUserPurchaseKey(7, "A", "S"), "1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.ReleaseStock(ctx, "A", "S", 7, 1, "old"); err != nil {
			t.Fatal(err)
		}
	}
	if stock, _ := m.Get(redisStockKey("A", "S")); stock != "11" {
		t.Fatalf("legacy stock=%s", stock)
	}
	if m.Exists(redisUserPurchaseKey(7, "A", "S")) {
		t.Fatal("legacy counter not removed")
	}
}
