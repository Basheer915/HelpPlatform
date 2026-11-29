package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"helpplatform/internal/config"
	"helpplatform/internal/httpapi"
	"helpplatform/internal/store"
	"helpplatform/internal/worker"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := connectDatabase(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	tickets := store.New(db)
	if err := tickets.Migrate(ctx); err != nil {
		log.Fatalf("initialize database schema: %v", err)
	}

	if strings.EqualFold(cfg.Role, "worker") {
		runWorker(ctx, cfg, tickets)
		return
	}

	cache := redis.NewClient(&redis.Options{Addr: cfg.RedisAddress, Password: cfg.RedisPassword})
	defer cache.Close()

	handler := httpapi.New(tickets, cache)
	server := &http.Server{
		Addr:              cfg.HTTPAddress,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("HTTP server shutdown: %v", err)
		}
	}()

	log.Printf("API listening on %s", cfg.HTTPAddress)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP server: %v", err)
	}
}

func connectDatabase(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	var lastErr error
	for attempt := 1; attempt <= 30; attempt++ {
		db, err := pgxpool.New(ctx, databaseURL)
		if err == nil {
			err = db.Ping(ctx)
			if err == nil {
				return db, nil
			}
			db.Close()
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil, errors.New("connect to PostgreSQL after 30 attempts: " + lastErr.Error())
}

func runWorker(ctx context.Context, cfg config.Config, tickets *store.Store) {
	cache := redis.NewClient(&redis.Options{Addr: cfg.RedisAddress, Password: cfg.RedisPassword})
	defer cache.Close()
	log.Printf("ticket automation worker started")
	if err := worker.New(tickets, cache).Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("ticket automation worker: %v", err)
	}
}
