package application

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// MemoryRetryQueue keeps idempotent cleanup tasks until a dependency recovers.
// Pending tasks are bounded and survive dependency outages, but not Gateway restarts.
type MemoryRetryQueue struct {
	mu       sync.Mutex
	pending  map[CleanupTask]struct{}
	capacity int
}

func NewMemoryRetryQueue(capacity int) *MemoryRetryQueue {
	return &MemoryRetryQueue{pending: make(map[CleanupTask]struct{}), capacity: capacity}
}

func (q *MemoryRetryQueue) Enqueue(ctx context.Context, task CleanupTask) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.pending[task]; exists {
		return nil
	}
	if len(q.pending) >= q.capacity {
		return errors.New("cleanup queue is full")
	}
	q.pending[task] = struct{}{}
	return nil
}

func (q *MemoryRetryQueue) Run(ctx context.Context, interval, timeout time.Duration, cleanup func(context.Context, CleanupTask) error, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			q.mu.Lock()
			tasks := make([]CleanupTask, 0, len(q.pending))
			for task := range q.pending {
				tasks = append(tasks, task)
			}
			q.mu.Unlock()
			for _, task := range tasks {
				if ctx.Err() != nil {
					return
				}
				attempt, cancel := context.WithTimeout(ctx, timeout)
				err := cleanup(attempt, task)
				cancel()
				if err != nil {
					logger.Warn("cleanup will be retried", "kind", task.Kind, "uid", task.UID, "error", err)
					continue
				}
				q.mu.Lock()
				delete(q.pending, task)
				q.mu.Unlock()
			}
		}
	}
}
