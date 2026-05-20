package cache

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisStorage[T any] struct {
	Client *redis.Client // Redis 客户端
}

// NewRedisStorage 创建 RedisStorage 实例
func NewRedisStorage[T any](config *RedisConfig) (*RedisStorage[T], error) {
	if config == nil {
		return nil, errors.New("redis config is required")
	}
	
	client := redis.NewClient(&redis.Options{
		Addr:     config.Addr,
		Password: config.Password,
		DB:       config.DB,
		PoolSize: config.PoolSize,
	})
	
	// 测试连接
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, errors.New("failed to connect to Redis: " + err.Error())
	}
	
	return &RedisStorage[T]{Client: client}, nil
}

// Set 存储数据到 Redis
func (s *RedisStorage[T]) Set(ctx context.Context, key string, value *T, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.Client.Set(ctx, key, data, ttl).Err()
}

// Get 从 Redis 获取数据
func (s *RedisStorage[T]) Get(ctx context.Context, key string) (*T, error) {
	data, err := s.Client.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, errors.New("key not found")
	} else if err != nil {
		return nil, err
	}

	var d T
	err = json.Unmarshal([]byte(data), &d)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// Delete 从 Redis 删除数据
func (s *RedisStorage[T]) Delete(ctx context.Context, key string) error {
	return s.Client.Del(ctx, key).Err()
}

// Exists 检查键是否存在
func (s *RedisStorage[T]) Exists(ctx context.Context, key string) (bool, error) {
	result, err := s.Client.Exists(ctx, key).Result()
	return result > 0, err
}

// Clear 清空所有缓存（谨慎使用）
func (s *RedisStorage[T]) Clear(ctx context.Context) error {
	return s.Client.FlushDB(ctx).Err()
}

// Close 关闭Redis连接
func (s *RedisStorage[T]) Close() error {
	return s.Client.Close()
}
