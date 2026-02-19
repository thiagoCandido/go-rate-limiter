package httpserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/example/go-rate-limiter/internal/limiter"
)

type Options struct {
	Addr           string
	Limiter        *limiter.Limiter
	BehindProxy    bool
	TrustedProxies []string
}

func New(opts Options) *http.Server {
	mux := http.NewServeMux()

	// Basic endpoint
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"message": "hello",
			"time":    time.Now().Format(time.RFC3339),
		})
	})

	// Healthcheck
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	h := rateLimitMiddleware(opts.Limiter, opts.BehindProxy)(mux)

	return &http.Server{
		Addr:         opts.Addr,
		Handler:      h,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
}

func rateLimitMiddleware(l *limiter.Limiter, behindProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clientIP := clientIPFromRequest(r, behindProxy)

			dec, err := l.Decide(r.Context(), r, clientIP)
			if err != nil {
				// Fail-open could be debated; for challenge we fail-closed to protect services.
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte("you have reached the maximum number of requests or actions allowed within a certain time frame"))
				return
			}
			if !dec.Allowed {
				w.Header().Set("Retry-After", intToStringCeilSeconds(dec.BlockedFor))
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte("you have reached the maximum number of requests or actions allowed within a certain time frame"))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func clientIPFromRequest(r *http.Request, behindProxy bool) string {
	if behindProxy {
		// Common reverse proxy headers. Take the left-most IP in X-Forwarded-For.
		xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
		if xff != "" {
			parts := strings.Split(xff, ",")
			if len(parts) > 0 {
				return strings.TrimSpace(parts[0])
			}
		}
		xrip := strings.TrimSpace(r.Header.Get("X-Real-IP"))
		if xrip != "" {
			return xrip
		}
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return ip
	}
	return r.RemoteAddr
}

func intToStringCeilSeconds(d time.Duration) string {
	sec := int64(d.Seconds())
	if sec <= 0 {
		sec = 1
	}
	return strconvFormatInt(sec)
}

// small helper to avoid importing strconv in multiple files for one-liners
func strconvFormatInt(v int64) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	buf := make([]byte, 0, 20)
	for v > 0 {
		r := v % 10
		buf = append(buf, digits[r])
		v /= 10
	}
	// reverse
	for i, j := 0, len(buf)-1; i < j; i, j = i+1, j-1 {
		buf[i], buf[j] = buf[j], buf[i]
	}
	if neg {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}

type ctxKey string

func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, ctxKey("client_ip"), ip)
}

func ClientIP(ctx context.Context) (string, bool) {
	v := ctx.Value(ctxKey("client_ip"))
	if v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}
