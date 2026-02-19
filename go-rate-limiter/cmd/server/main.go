package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/example/go-rate-limiter/internal/config"
	"github.com/example/go-rate-limiter/internal/httpserver"
	"github.com/example/go-rate-limiter/internal/limiter"
	"github.com/example/go-rate-limiter/internal/storage/redisstore"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	store, err := redisstore.New(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		log.Fatalf("redis connect error: %v", err)
	}
	defer store.Close()

	rl := limiter.New(limiter.Options{
		EnableIP:     cfg.EnableIP,
		EnableToken:  cfg.EnableToken,
		IPLimitRPS:   cfg.IPLimitRPS,
		IPBlockFor:   cfg.IPBlockFor,
		TokenDefault: cfg.TokenDefault,
		TokenRules:   cfg.TokenRules,
		Store:        store,
	})

	srv := httpserver.New(httpserver.Options{
		Addr:       ":8080",
		Limiter:    rl,
		BehindProxy: cfg.BehindProxy,
		TrustedProxies: cfg.TrustedProxies,
	})

	// Graceful shutdown
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("server listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		fmt.Fprintf(os.Stderr, "shutdown error: %v\n", err)
	}
}
