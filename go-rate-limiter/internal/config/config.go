package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/example/go-rate-limiter/internal/limiter"
)

type Config struct {
	EnableIP     bool
	EnableToken  bool
	IPLimitRPS   int
	IPBlockFor   time.Duration
	TokenDefault limiter.TokenRule // default rule when token is present but not explicitly listed
	TokenRules   map[string]limiter.TokenRule

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// If true, the server will consider X-Forwarded-For / X-Real-IP for client IP.
	BehindProxy     bool
	TrustedProxies  []string // optional allow-list (CIDR) for proxy IPs; kept simple in this challenge.

	EnvFile string
}

func Load() (Config, error) {
	// Load .env if present (no error if missing)
	_ = LoadDotEnv(".env")

	cfg := Config{
		EnableIP:    envBool("RL_ENABLE_IP", true),
		EnableToken: envBool("RL_ENABLE_TOKEN", true),

		IPLimitRPS: envInt("RL_IP_LIMIT_RPS", 5),
		IPBlockFor: envDuration("RL_IP_BLOCK_FOR", 5*time.Minute),

		TokenDefault: limiter.TokenRule{
			LimitRPS: envInt("RL_TOKEN_DEFAULT_LIMIT_RPS", 10),
			BlockFor: envDuration("RL_TOKEN_DEFAULT_BLOCK_FOR", 5*time.Minute),
		},
		TokenRules: parseTokenRules(os.Getenv("RL_TOKEN_RULES")),

		RedisAddr:     envString("REDIS_ADDR", "localhost:6379"),
		RedisPassword: envString("REDIS_PASSWORD", ""),
		RedisDB:       envInt("REDIS_DB", 0),

		BehindProxy:    envBool("BEHIND_PROXY", false),
		TrustedProxies: parseList(envString("TRUSTED_PROXIES", "")),
	}

	if !cfg.EnableIP && !cfg.EnableToken {
		return cfg, errors.New("both RL_ENABLE_IP and RL_ENABLE_TOKEN are disabled; at least one must be enabled")
	}
	if cfg.IPLimitRPS <= 0 && cfg.EnableIP {
		return cfg, fmt.Errorf("RL_IP_LIMIT_RPS must be > 0 when IP limiting is enabled")
	}
	if cfg.TokenDefault.LimitRPS <= 0 && cfg.EnableToken {
		return cfg, fmt.Errorf("RL_TOKEN_DEFAULT_LIMIT_RPS must be > 0 when token limiting is enabled")
	}
	return cfg, nil
}

func parseTokenRules(raw string) map[string]limiter.TokenRule {
	// Format:
	// RL_TOKEN_RULES="abc123:10:300,def456:100:60"
	// token:limitRPS:blockSeconds
	rules := map[string]limiter.TokenRule{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return rules
	}
	parts := strings.Split(raw, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		seg := strings.Split(p, ":")
		if len(seg) < 2 {
			continue
		}
		tok := strings.TrimSpace(seg[0])
		lim, err := strconv.Atoi(strings.TrimSpace(seg[1]))
		if err != nil || lim <= 0 || tok == "" {
			continue
		}
		blockSec := 0
		if len(seg) >= 3 {
			blockSec, _ = strconv.Atoi(strings.TrimSpace(seg[2]))
		}
		block := 5 * time.Minute
		if blockSec > 0 {
			block = time.Duration(blockSec) * time.Second
		}
		rules[tok] = limiter.TokenRule{LimitRPS: lim, BlockFor: block}
	}
	return rules
}

func envString(key, def string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	return v
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return i
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envDuration(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}

func parseList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	items := strings.Split(raw, ",")
	out := make([]string, 0, len(items))
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it != "" {
			out = append(out, it)
		}
	}
	return out
}
