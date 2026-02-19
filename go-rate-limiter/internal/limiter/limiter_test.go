package limiter_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/example/go-rate-limiter/internal/limiter"
)

type memStore struct {
	mu     sync.Mutex
	values map[string]int64
	block  map[string]time.Time
	// current time function for tests
	now func() time.Time
}

func newMemStore() *memStore {
	return &memStore{
		values: map[string]int64{},
		block:  map[string]time.Time{},
		now:    time.Now,
	}
}

func (m *memStore) IsBlocked(ctx context.Context, key string) (time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.block[key]
	if !ok {
		return 0, nil
	}
	rem := time.Until(exp)
	if rem <= 0 {
		delete(m.block, key)
		return 0, nil
	}
	return rem, nil
}

func (m *memStore) IncFixedWindow(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key]++
	// ttl ignored in this unit test store
	return m.values[key], nil
}

func (m *memStore) Block(ctx context.Context, key string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.block[key] = m.now().Add(ttl)
	return nil
}

func TestIPLimitBlocks(t *testing.T) {
	store := newMemStore()
	rl := limiter.New(limiter.Options{
		EnableIP:    true,
		EnableToken: false,
		IPLimitRPS:  5,
		IPBlockFor:  2 * time.Second,
		Store:       store,
	})

	r, _ := http.NewRequest("GET", "http://example/", nil)
	ip := "192.168.1.1"

	for i := 0; i < 5; i++ {
		dec, err := rl.Decide(context.Background(), r, ip)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if !dec.Allowed {
			t.Fatalf("expected allowed at i=%d", i)
		}
	}

	dec, _ := rl.Decide(context.Background(), r, ip)
	if dec.Allowed {
		t.Fatalf("expected blocked on 6th")
	}
}

func TestTokenOverridesIP(t *testing.T) {
	store := newMemStore()
	rl := limiter.New(limiter.Options{
		EnableIP:    true,
		EnableToken: true,
		IPLimitRPS:  2,
		IPBlockFor:  5 * time.Minute,
		TokenDefault: limiter.TokenRule{
			LimitRPS: 10,
			BlockFor: 2 * time.Second,
		},
		TokenRules: map[string]limiter.TokenRule{
			"abc123": {LimitRPS: 3, BlockFor: 2 * time.Second},
		},
		Store: store,
	})

	r, _ := http.NewRequest("GET", "http://example/", nil)
	r.Header.Set(limiter.HeaderAPIKey, "abc123")
	ip := "10.0.0.1"

	for i := 0; i < 3; i++ {
		dec, _ := rl.Decide(context.Background(), r, ip)
		if !dec.Allowed {
			t.Fatalf("expected allowed at i=%d", i)
		}
		if dec.LimitRPS != 3 {
			t.Fatalf("expected token limit 3, got %d", dec.LimitRPS)
		}
	}
	dec, _ := rl.Decide(context.Background(), r, ip)
	if dec.Allowed {
		t.Fatalf("expected blocked on 4th")
	}
}
