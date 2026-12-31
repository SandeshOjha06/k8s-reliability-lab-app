package backend

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
)

type RedisStore struct {
	client *redis.Client
}

var _ Store = (*RedisStore)(nil)

func NewRedisStore(addr string) *RedisStore {
	return &RedisStore{
		client: redis.NewClient(&redis.Options{
			Addr:                  addr,
			MaxRetries:            -1,   // disable command retries so Redis blips surface as 503
			ContextTimeoutEnabled: true, // let per-request 500ms ctx beat the 5s socket defaults
		}),
	}
}

func (s *RedisStore) Close() error {
	return s.client.Close()
}

func (s *RedisStore) Get(ctx context.Context, id string) (string, error) {
	val, err := s.client.Get(ctx, "item:"+id).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrNotFound
	}
	return val, err
}

func (s *RedisStore) Set(ctx context.Context, id, value string) error {
	return s.client.Set(ctx, "item:"+id, value, 0).Err()
}
