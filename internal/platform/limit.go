package platform

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

var countInWindow = redis.NewScript(`
for index, key in ipairs(KEYS) do
  local count = redis.call('INCR', key)
  if count == 1 then
    redis.call('PEXPIRE', key, ARGV[1])
  end
  if count > tonumber(ARGV[index + 1]) then
    return index
  end
end
return 0`)

type RateBucket struct {
	Key   string
	Limit int
}

// FirstExceededRate returns the one-based index of the first exceeded bucket,
// or zero on admission. Buckets through the rejection are counted. Later
// buckets are untouched. Each window begins at the first count for its key.
func FirstExceededRate(ctx context.Context, store *redis.Client, window time.Duration, buckets ...RateBucket) (int, error) {
	keys := make([]string, len(buckets))
	args := make([]any, len(buckets)+1)
	args[0] = window.Milliseconds()
	for i, bucket := range buckets {
		keys[i] = bucket.Key
		args[i+1] = bucket.Limit
	}
	return countInWindow.Run(ctx, store, keys, args...).Int()
}

func Allow(ctx context.Context, store *redis.Client, key string, limit int, window time.Duration) (bool, error) {
	rejected, err := FirstExceededRate(ctx, store, window, RateBucket{Key: key, Limit: limit})
	return err == nil && rejected == 0, err
}
