package limiter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	HeaderAPIKey = "API_KEY"
)

var ErrRateLimited = errors.New("rate limited")

type TokenRule struct {
	LimitRPS int
	BlockFor time.Duration
}

type Store interface {
	// IsBlocked returns remaining TTL if blocked, or 0 if not blocked.
	IsBlocked(ctx context.Context, key string) (time.Duration, error)
	// IncFixedWindow increments a counter and sets TTL if this is the first increment.
	IncFixedWindow(ctx context.Context, key string, ttl time.Duration) (int64, error)
	// Block sets a block key with TTL.
	Block(ctx context.Context, key string, ttl time.Duration) error
}

type Options struct {
	EnableIP    bool
	EnableToken bool

	IPLimitRPS int
	IPBlockFor time.Duration

	TokenDefault TokenRule
	TokenRules   map[string]TokenRule

	Store Store
}

type Limiter struct {
	opts Options
}

func New(opts Options) *Limiter {
	return &Limiter{opts: opts}
}

type Decision struct {
	Allowed   bool
	ReasonKey string // the identifier key used (ip:<ip> or token:<token>)
	BlockedFor time.Duration
	LimitRPS  int
}

func (l *Limiter) Decide(ctx context.Context, r *http.Request, clientIP string) (Decision, error) {
	idType, idValue, rule, ok := l.selectRule(r, clientIP)
	if !ok {
		// If nothing selected, allow (shouldn't happen if config validation was respected)
		return Decision{Allowed: true}, nil
	}

	blockKey := fmt.Sprintf("rl:block:%s:%s", idType, idValue)
	remaining, err := l.opts.Store.IsBlocked(ctx, blockKey)
	if err != nil {
		return Decision{}, err
	}
	if remaining > 0 {
		return Decision{
			Allowed:   false,
			ReasonKey: fmt.Sprintf("%s:%s", idType, idValue),
			BlockedFor: remaining,
			LimitRPS:  rule.LimitRPS,
		}, nil
	}

	// Fixed window 1 second
	nowSec := time.Now().Unix()
	windowKey := fmt.Sprintf("rl:count:%s:%s:%d", idType, idValue, nowSec)

	count, err := l.opts.Store.IncFixedWindow(ctx, windowKey, 2*time.Second)
	if err != nil {
		return Decision{}, err
	}
	if int(count) > rule.LimitRPS {
		// Exceeded: block
		if err := l.opts.Store.Block(ctx, blockKey, rule.BlockFor); err != nil {
			return Decision{}, err
		}
		return Decision{
			Allowed:   false,
			ReasonKey: fmt.Sprintf("%s:%s", idType, idValue),
			BlockedFor: rule.BlockFor,
			LimitRPS:  rule.LimitRPS,
		}, nil
	}

	return Decision{
		Allowed:   true,
		ReasonKey: fmt.Sprintf("%s:%s", idType, idValue),
		LimitRPS:  rule.LimitRPS,
	}, nil
}

func (l *Limiter) selectRule(r *http.Request, clientIP string) (idType, idValue string, rule TokenRule, ok bool) {
	// Token overrides IP when present (and token limiting enabled).
	if l.opts.EnableToken {
		tok := strings.TrimSpace(r.Header.Get(HeaderAPIKey))
		if tok != "" {
			if tr, found := l.opts.TokenRules[tok]; found {
				return "token", sanitizeToken(tok), TokenRule(tr), true
			}
			return "token", sanitizeToken(tok), TokenRule(l.opts.TokenDefault), true
		}
	}

	if l.opts.EnableIP {
		ip := normalizeIP(clientIP)
		if ip == "" {
			ip = "unknown"
		}
		return "ip", ip, TokenRule{LimitRPS: l.opts.IPLimitRPS, BlockFor: l.opts.IPBlockFor}, true
	}

	return "", "", TokenRule{}, false
}

func normalizeIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return ""
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		// Maybe host:port
		host, _, err := net.SplitHostPort(ip)
		if err == nil {
			parsed = net.ParseIP(host)
			if parsed != nil {
				return parsed.String()
			}
		}
		return ""
	}
	return parsed.String()
}

func sanitizeToken(tok string) string {
	// Tokens may contain weird chars; keep it Redis-key safe-ish.
	// Not cryptographic; just to avoid whitespace and very long keys.
	tok = strings.TrimSpace(tok)
	if len(tok) > 128 {
		tok = tok[:128]
	}
	// Replace spaces with underscore
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			return '_'
		case r == ':':
			return '_'
		default:
			return r
		}
	}, tok)
}
