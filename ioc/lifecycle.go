package ioc

import (
	"context"
	"sync"
)

// Lifecycle 定义组件生命周期钩子。
// 实现此接口的 Bean 会在容器启动/关闭时自动被调用。
type Lifecycle interface {
	// OnStart 在容器启动时被调用。
	// 如果返回错误，容器启动失败。
	OnStart(ctx context.Context) error
	// OnStop 在容器关闭时被调用。
	// 用于释放资源、关闭连接等清理工作。
	OnStop(ctx context.Context) error
}

// lifecycleHook 记录一个命名的生命周期钩子。
type lifecycleHook struct {
	Name string
	Fn   func(ctx context.Context) error
}

// LifecycleManager 管理全局生命周期钩子。
type LifecycleManager struct {
	mu       sync.RWMutex
	onStart  []lifecycleHook // 按注册顺序执行
	onStop   []lifecycleHook // 按注册逆序执行
}

// AddOnStart 注册一个启动钩子。
// 钩子按注册顺序执行。
func (m *LifecycleManager) AddOnStart(name string, fn func(ctx context.Context) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStart = append(m.onStart, lifecycleHook{Name: name, Fn: fn})
}

// AddOnStop 注册一个关闭钩子。
// 钩子按注册逆序执行（LIFO）。
func (m *LifecycleManager) AddOnStop(name string, fn func(ctx context.Context) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStop = append(m.onStop, lifecycleHook{Name: name, Fn: fn})
}

// Start 执行所有 OnStart 钩子。
// 如果任何一个钩子返回错误，之前的钩子已经执行完成（不回滚）。
// 错误格式：{hookName}: {error}
func (m *LifecycleManager) Start(ctx context.Context) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, hook := range m.onStart {
		if err := hook.Fn(ctx); err != nil {
			return &LifecycleError{Hook: hook.Name, Op: "start", Err: err}
		}
	}
	return nil
}

// Stop 执行所有 OnStop 钩子（逆序）。
// 所有钩子都会被执行，即使某个返回错误。
// 返回第一个错误（如果存在）。
func (m *LifecycleManager) Stop(ctx context.Context) error {
	m.mu.RLock()
	hooks := m.onStop // copy
	m.mu.RUnlock()

	var errs []error
	for i := len(hooks) - 1; i >= 0; i-- {
		hook := hooks[i]
		if err := hook.Fn(ctx); err != nil {
			errs = append(errs, &LifecycleError{Hook: hook.Name, Op: "stop", Err: err})
		}
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// LifecycleError 表示生命周期钩子执行失败。
type LifecycleError struct {
	Hook string // 钩子名称
	Op   string // "start" 或 "stop"
	Err  error // 原始错误
}

func (e *LifecycleError) Error() string {
	return e.Op + " hook " + e.Hook + ": " + e.Err.Error()
}

func (e *LifecycleError) Unwrap() error {
	return e.Err
}
