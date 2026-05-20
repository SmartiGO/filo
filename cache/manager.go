package cache

import (
	"context"
	"errors"
	"github.com/smarteam999/smart-media/filo/flog"
	"sync"
	"time"
)

// Manager 缓存管理器，统一管理不同类型的缓存
type Manager[T any] struct {
	storage Storage[T]
	config  *CacheConfig
	mu      sync.RWMutex
}

// NewManager 创建缓存管理器
func NewManager[T any](config *CacheConfig) (*Manager[T], error) {
	if config == nil {
		config = &CacheConfig{
			Type: CacheTypeLocal,
			Local: &LocalConfig{
				MaxSize:         1000,
				DefaultTTL:      time.Hour,
				CleanupInterval: time.Minute * 10,
			},
		}
	}

	manager := &Manager[T]{
		config: config,
	}

	if err := manager.initStorage(); err != nil {
		return nil, err
	}

	return manager, nil
}

// initStorage 初始化存储
func (m *Manager[T]) initStorage() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch m.config.Type {
	case CacheTypeLocal:
		m.storage = NewLocalStorage[T](m.config.Local)
		flog.Log().Info("Initialized local cache storage")
	case CacheTypeRedis:
		if m.config.Redis == nil {
			return errors.New("redis config is required for redis cache type")
		}
		storage, err := NewRedisStorage[T](m.config.Redis)
		if err != nil {
			// 如果Redis连接失败，回退到本地缓存
			flog.Log().Warning("Failed to connect to Redis, falling back to local cache: %v", err)
			m.storage = NewLocalStorage[T](m.config.Local)
			m.config.Type = CacheTypeLocal
		} else {
			m.storage = storage
			flog.Log().Info("Initialized Redis cache storage")
		}
	default:
		return errors.New("unsupported cache type: " + string(m.config.Type))
	}

	return nil
}

// Set 设置缓存
func (m *Manager[T]) Set(ctx context.Context, key string, value *T, ttl time.Duration) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.storage.Set(ctx, key, value, ttl)
}

// Get 获取缓存
func (m *Manager[T]) Get(ctx context.Context, key string) (*T, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.storage.Get(ctx, key)
}

// Delete 删除缓存
func (m *Manager[T]) Delete(ctx context.Context, key string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.storage.Delete(ctx, key)
}

// Exists 检查键是否存在
func (m *Manager[T]) Exists(ctx context.Context, key string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.storage.Exists(ctx, key)
}

// Clear 清空缓存
func (m *Manager[T]) Clear(ctx context.Context) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.storage.Clear(ctx)
}

// SwitchStorage 切换存储类型
func (m *Manager[T]) SwitchStorage(newConfig *CacheConfig) error {
	if newConfig == nil {
		return errors.New("config cannot be nil")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// 关闭当前存储
	m.closeCurrentStorage()

	// 更新配置
	m.config = newConfig

	// 初始化新存储
	return m.initStorage()
}

// GetCurrentType 获取当前缓存类型
func (m *Manager[T]) GetCurrentType() CacheType {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.config.Type
}

// Close 关闭缓存管理器
func (m *Manager[T]) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeCurrentStorage()
}

// closeCurrentStorage 关闭当前存储
func (m *Manager[T]) closeCurrentStorage() error {
	if m.storage == nil {
		return nil
	}

	switch storage := m.storage.(type) {
	case *LocalStorage[T]:
		storage.Close()
	case *RedisStorage[T]:
		return storage.Close()
	}

	return nil
}

// GlobalManager 全局缓存管理器实例
var (
	globalManagers = make(map[string]interface{})
	globalMu       sync.RWMutex
)

// GetGlobalManager 获取全局缓存管理器
func GetGlobalManager[T any](name string) *Manager[T] {
	globalMu.RLock()
	if manager, exists := globalManagers[name]; exists {
		globalMu.RUnlock()
		return manager.(*Manager[T])
	}
	globalMu.RUnlock()

	// 创建新的管理器
	globalMu.Lock()
	defer globalMu.Unlock()

	// 双重检查
	if manager, exists := globalManagers[name]; exists {
		return manager.(*Manager[T])
	}

	// 使用默认配置创建管理器
	manager, err := NewManager[T](nil)
	if err != nil {
		flog.Log().Error("Failed to create global cache manager %s: %v", name, err)
		return nil
	}

	globalManagers[name] = manager
	return manager
}

// SetGlobalManager 设置全局缓存管理器
func SetGlobalManager[T any](name string, config *CacheConfig) (*Manager[T], error) {
	manager, err := NewManager[T](config)
	if err != nil {
		return nil, err
	}

	globalMu.Lock()
	defer globalMu.Unlock()

	// 关闭旧的管理器
	if oldManager, exists := globalManagers[name]; exists {
		if old, ok := oldManager.(*Manager[T]); ok {
			old.Close()
		}
	}

	globalManagers[name] = manager
	return manager, nil
}

// CloseAllGlobalManagers 关闭所有全局管理器
func CloseAllGlobalManagers() {
	globalMu.Lock()
	defer globalMu.Unlock()

	for name, manager := range globalManagers {
		if closer, ok := manager.(interface{ Close() error }); ok {
			if err := closer.Close(); err != nil {
				flog.Log().Error("Failed to close global cache manager %s: %v", name, err)
			}
		}
	}

	globalManagers = make(map[string]interface{})
}