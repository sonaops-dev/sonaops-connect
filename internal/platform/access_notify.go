package platform

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

// NotifyAccessChanged accelerates authorization rechecks after a committed
// mutation. Gateway's periodic database checks remain authoritative.
func NotifyAccessChanged(parent context.Context, client *redis.Client) {
	if client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), time.Second)
	defer cancel()
	if err := client.Publish(ctx, contract.AuthorizationChannel, "changed").Err(); err != nil {
		slog.Warn("authorization notification unavailable; periodic rechecks remain active")
	}
}
