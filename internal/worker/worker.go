package worker

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/redis/go-redis/v9"

	"helpplatform/internal/store"
)

const queueName = "tickets:automation"

type Worker struct {
	tickets *store.Store
	cache   *redis.Client
}

func New(tickets *store.Store, cache *redis.Client) *Worker {
	return &Worker{tickets: tickets, cache: cache}
}

func (w *Worker) Run(ctx context.Context) error {
	reconcile := time.NewTicker(5 * time.Second)
	defer reconcile.Stop()

	for {
		if err := w.processPending(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("reconcile unprocessed tickets: %v", err)
		}

		// PostgreSQL is the durable source of truth; Redis only reduces queue latency.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-reconcile.C:
			continue
		default:
		}

		items, err := w.cache.BLPop(ctx, 2*time.Second, queueName).Result()
		if err != nil {
			if !errors.Is(err, redis.Nil) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				log.Printf("read automation queue: %v", err)
				if err := pause(ctx, time.Second); err != nil {
					return err
				}
			}
			continue
		}
		if len(items) == 2 {
			if err := w.tickets.Automate(ctx, items[1]); err != nil {
				log.Printf("automate ticket %s: %v", items[1], err)
			}
		}
	}
}

func (w *Worker) processPending(ctx context.Context) error {
	ids, err := w.tickets.PendingAutomation(ctx, 100)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := w.tickets.Automate(ctx, id); err != nil {
			log.Printf("automate ticket %s: %v", id, err)
		}
	}
	return nil
}

func pause(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
