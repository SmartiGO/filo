package cache

import (
	"context"
	"errors"
	"github.com/smarteam999/smart-media/filo/flog"
	"sync"
	"time"
)

type cacheItem[T any] struct {
	value     *T
	expiredAt time.Time
}

type LocalStorage[T any] struct {
	store       sync.Map // 使用 sync.Map 实现本地存储
	maxSize     int
	defaultTTL  time.Duration
	cleanupTicker *time.Ticker
	stopCleanup chan struct{}
}

// NewLocalStorage 创建本地存储实例
func NewLocalStorage[T any](config *LocalConfig) *LocalStorage[T] {
	if config == nil {
		config = &LocalConfig{
			MaxSize:         1000,
			DefaultTTL:      time.Hour,
			CleanupInterval: time.Minute * 10,
		}
	}
	
	ls := &LocalStorage[T]{
		maxSize:     config.MaxSize,
		defaultTTL:  config.DefaultTTL,
		stopCleanup: make(chan struct{}),
	}
	
	// 启动清理协程
	if config.CleanupInterval > 0 {
		ls.cleanupTicker = time.NewTicker(config.CleanupInterval)
		go ls.cleanup()
	}
	
	return ls
}

// Set 存储数据到本地
func (s *LocalStorage[T]) Set(ctx context.Context, key string, value *T, ttl time.Duration) error {
	if ttl <= 0 {
		ttl = s.defaultTTL
	}
	
	item := &cacheItem[T]{
		value:     value,
		expiredAt: time.Now().Add(ttl),
	}
	
	s.store.Store(key, item)
	return nil
}

// Get 从本地存储中获取数据
func (s *LocalStorage[T]) Get(ctx context.Context, key string) (*T, error) {
	value, ok := s.store.Load(key)
	if !ok {
		return nil, errors.New("key not found")
	}
	
	item := value.(*cacheItem[T])
	if time.Now().After(item.expiredAt) {
		s.store.Delete(key)
		return nil, errors.New("key expired")
	}
	
	return item.value, nil
}

// Delete 从本地存储中删除数据
func (s *LocalStorage[T]) Delete(ctx context.Context, key string) error {
	s.store.Delete(key)
	return nil
}

// Exists 检查键是否存在且未过期
func (s *LocalStorage[T]) Exists(ctx context.Context, key string) (bool, error) {
	value, ok := s.store.Load(key)
	if !ok {
		return false, nil
	}
	
	item := value.(*cacheItem[T])
	if time.Now().After(item.expiredAt) {
		s.store.Delete(key)
		return false, nil
	}
	
	return true, nil
}

// Clear 清空所有缓存
func (s *LocalStorage[T]) Clear(ctx context.Context) error {
	s.store.Range(func(key, value interface{}) bool {
		s.store.Delete(key)
		return true
	})
	return nil
}

// Close 关闭本地存储，停止清理协程
func (s *LocalStorage[T]) Close() {
	if s.cleanupTicker != nil {
		s.cleanupTicker.Stop()
	}
	close(s.stopCleanup)
}

// cleanup 定期清理过期的缓存项
func (s *LocalStorage[T]) cleanup() {
	for {
		select {
		case <-s.cleanupTicker.C:
			now := time.Now()
			s.store.Range(func(key, value interface{}) bool {
				item := value.(*cacheItem[T])
				if now.After(item.expiredAt) {
					s.store.Delete(key)
					flog.Log().Debug("Cleaned up expired cache key: %v", key)
				}
				return true
			})
		case <-s.stopCleanup:
			return
		}
	}
}
