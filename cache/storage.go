package cache

import (
	"context"
	"time"
)

// Storage 缓存存储接口，支持泛型
type Storage[T any] interface {
	Set(ctx context.Context, key string, value *T, ttl time.Duration) error
	Get(ctx context.Context, key string) (*T, error)
	Delete(ctx context.Context, key string) error
	Exists(ctx context.Context, key string) (bool, error)
	Clear(ctx context.Context) error
}

// CacheConfig 缓存配置
type CacheConfig struct {
	Type     CacheType     `json:"type" yaml:"type"`         // 缓存类型
	Redis    *RedisConfig  `json:"redis" yaml:"redis"`       // Redis配置
	Local    *LocalConfig  `json:"local" yaml:"local"`       // 本地缓存配置
}

// CacheType 缓存类型
type CacheType string

const (
	CacheTypeLocal CacheType = "local"
	CacheTypeRedis CacheType = "redis"
)

// RedisConfig Redis配置
type RedisConfig struct {
	Addr     string `json:"addr" yaml:"addr"`
	Password string `json:"password" yaml:"password"`
	DB       int    `json:"db" yaml:"db"`
	PoolSize int    `json:"pool_size" yaml:"pool_size"`
}

// LocalConfig 本地缓存配置
type LocalConfig struct {
	MaxSize      int           `json:"max_size" yaml:"max_size"`           // 最大缓存条目数
	DefaultTTL   time.Duration `json:"default_ttl" yaml:"default_ttl"`     // 默认TTL
	CleanupInterval time.Duration `json:"cleanup_interval" yaml:"cleanup_interval"` // 清理间隔
}
