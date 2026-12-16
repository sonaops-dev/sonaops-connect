package gateway

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

var acquireStreams = redis.NewScript(`local now=redis.call('TIME'); local t=now[1]*1000+math.floor(now[2]/1000); for i,k in ipairs(KEYS) do redis.call('ZREMRANGEBYSCORE',k,'-inf',t); if redis.call('ZCARD',k)>=tonumber(ARGV[i+2]) then return 0 end end; for _,k in ipairs(KEYS) do redis.call('ZADD',k,t+ARGV[2],ARGV[1]); redis.call('PEXPIRE',k,ARGV[2]*2) end; return 1`)
var renewStreams = redis.NewScript(`local now=redis.call('TIME'); local t=now[1]*1000+math.floor(now[2]/1000); for _,k in ipairs(KEYS) do local score=redis.call('ZSCORE',k,ARGV[1]); if not score or tonumber(score)<=t then return 0 end end; for _,k in ipairs(KEYS) do redis.call('ZADD',k,t+ARGV[2],ARGV[1]); redis.call('PEXPIRE',k,ARGV[2]*2) end; return 1`)
var releaseStreams = redis.NewScript(`for _,k in ipairs(KEYS) do redis.call('ZREM',k,ARGV[1]) end;return 1`)

type streamLease struct {
	client *redis.Client
	keys   []string
	id     string
}

func (s *Service) acquireStream(ctx context.Context, item *route, app string) (*streamLease, bool, error) {
	p := s.release.Load().policy
	lease := &streamLease{s.resources.Redis, []string{"sonaops:streams:app:" + app, "sonaops:streams:api:" + item.spec.ID, "sonaops:streams:upstream:" + item.spec.UpstreamID, "sonaops:streams:instance:" + s.status.InstanceID}, platform.UUID()}
	limitCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	n, err := acquireStreams.Run(limitCtx, lease.client, lease.keys, lease.id, 30000, p.MaxStreamsPerApplication, p.MaxStreamsPerAPI, p.MaxStreamsPerUpstream, p.MaxStreamsPerInstance).Int()
	return lease, n == 1, err
}
func (l *streamLease) renew(ctx context.Context) error {
	limited, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	n, err := renewStreams.Run(limited, l.client, l.keys, l.id, 30000).Int()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("stream lease lost")
	}
	return nil
}
func (l *streamLease) release() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = releaseStreams.Run(ctx, l.client, l.keys, l.id).Err()
}
