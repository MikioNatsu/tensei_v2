// Package queue wraps asynq: the API and bot enqueue background jobs, the
// worker runs them. Task type names live here so producers and the worker agree.
package queue

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
)

// Task types. Add new ones here, register handlers in cmd/worker.
const (
	TypeHeartbeat = "system:heartbeat"
	// TypePaymentsSweep re-checks pending payments with the provider.
	TypePaymentsSweep = "payments:sweep"
	// TypeVIPBonus grants due monthly VIP crystals.
	TypeVIPBonus = "subs:vip_bonus"
	// TypeBotNotify queues and sends bot notifications.
	TypeBotNotify = "bot:notify"
	// TypeBotCleanup removes old outbox rows and website-login requests.
	TypeBotCleanup = "bot:cleanup"
	// TypeMediaTranscode turns an uploaded episode source into HLS.
	TypeMediaTranscode = "media:transcode"
	// TypeAiringSync refreshes airing shows' next episode from AniList.
	TypeAiringSync = "catalog:airing_sync"
	// TypeYuukiPurge deletes Yuuki chats older than yuuki.rules.keep_days.
	TypeYuukiPurge = "yuuki:purge"
)

// Queues and their relative priority.
var Queues = map[string]int{"critical": 6, "default": 3, "low": 1}

// Client enqueues tasks.
type Client struct{ c *asynq.Client }

func NewClient(redisURL string) (*Client, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("queue redis url: %w", err)
	}
	return &Client{c: asynq.NewClient(opt)}, nil
}

func (c *Client) Close() error { return c.c.Close() }

// Enqueue JSON-encodes payload as a task of the given type.
func (c *Client) Enqueue(ctx context.Context, taskType string, payload any, opts ...asynq.Option) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.c.EnqueueContext(ctx, asynq.NewTask(taskType, b), opts...)
	return err
}

// NewServer builds the worker server.
func NewServer(redisURL string, concurrency int) (*asynq.Server, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("queue redis url: %w", err)
	}
	return asynq.NewServer(opt, asynq.Config{Concurrency: concurrency, Queues: Queues}), nil
}

// NewScheduler builds the periodic task scheduler (run by the worker).
func NewScheduler(redisURL string) (*asynq.Scheduler, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("queue redis url: %w", err)
	}
	return asynq.NewScheduler(opt, nil), nil
}

// Decode unmarshals a task payload.
func Decode[T any](t *asynq.Task) (T, error) {
	var v T
	err := json.Unmarshal(t.Payload(), &v)
	return v, err
}
