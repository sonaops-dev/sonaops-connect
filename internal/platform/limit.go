package platform

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

var countInWindow = redis.NewScript("local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]); end; return n")

func Allow(ctx context.Context, store *redis.Client, key string, limit int, window time.Duration) (bool, error) {
	count, err := countInWindow.Run(ctx, store, []string{key}, window.Milliseconds()).Int()
	return count <= limit, err
}
