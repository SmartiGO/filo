package context

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/SmartiGO/filo/flog"
)

// Lifecycle defines the contract for components that have a start/stop lifecycle.
type Lifecycle interface {
	// Name returns the component name for logging/debugging.
	Name() string
	// OnStart is called when the application starts.
	OnStart(ctx context.Context) error
	// OnStop is called when the application stops.
	OnStop(ctx context.Context) error
}

// LifecycleWithPriority is an optional extension to declare component priority directly.
// If not implemented, a default priority will be applied.
type LifecycleWithPriority interface {
	Priority() LifecyclePriority
}

// LifecycleWithHooks allows components to define around hooks.
type LifecycleWithHooks interface {
	BeforeStart(ctx context.Context) error
	AfterStart(ctx context.Context) error
	BeforeStop(ctx context.Context) error
	AfterStop(ctx context.Context) error
}

// LifecyclePriority determines the order of startup (Ascending) and shutdown (Descending).
// Lower values start first and stop last.
type LifecyclePriority int

const (
	// PrioritySystem for core system components (e.g., Database, Config).
	PrioritySystem LifecyclePriority = 0
	// PriorityInfrastructure for infra components (e.g., Cache, Messaging).
	PriorityInfrastructure LifecyclePriority = 100
	// PriorityDomain for business domain services.
	PriorityDomain LifecyclePriority = 200
	// PriorityInterface for external interfaces (e.g., HTTP Server, RPC).
	PriorityInterface LifecyclePriority = 300
)

// lifecycleEntry wraps a component with its priority.
type lifecycleEntry struct {
	component Lifecycle
	priority  LifecyclePriority
}

// LifecycleManager manages the application lifecycle.
type LifecycleManager struct {
	components []lifecycleEntry
	lock       sync.RWMutex
	started    bool
}

// NewLifecycleManager creates a new lifecycle manager.
func NewLifecycleManager() *LifecycleManager {
	return &LifecycleManager{
		components: make([]lifecycleEntry, 0),
	}
}

// Register adds a component to the lifecycle manager.
func (lm *LifecycleManager) Register(component Lifecycle, priority LifecyclePriority) {
	lm.lock.Lock()
	defer lm.lock.Unlock()
	lm.components = append(lm.components, lifecycleEntry{
		component: component,
		priority:  priority,
	})
	flog.Log().Debug("Lifecycle component registered: %s (Priority: %d)", component.Name(), priority)
}

// LoadFromContainer discovers lifecycle components from the bean container and registers them.
// If a bean implements Lifecycle, it will be included. Priority is determined by:
// 1) LifecycleWithPriority if implemented; otherwise
// 2) default PriorityDomain.
func (lm *LifecycleManager) LoadFromContainer(container *BeanContainer[any]) {
	lm.lock.Lock()
	defer lm.lock.Unlock()

	var discovered []lifecycleEntry

	// Iterate all beans in container
	container.lock.RLock()
	for name, def := range container.beans {
		inst := def.Instance
		// Check if instance implements Lifecycle
		if lc, ok := inst.(Lifecycle); ok {
			priority := PriorityDomain
			// If instance declares explicit priority, use it
			if wp, ok2 := inst.(LifecycleWithPriority); ok2 {
				priority = wp.Priority()
			} else {
				// Try to infer based on type/package name heuristics (optional)
				// For safety, keep PriorityDomain as default.
				_ = name
			}
			discovered = append(discovered, lifecycleEntry{
				component: lc,
				priority:  priority,
			})
		}
	}
	container.lock.RUnlock()

	// Merge discovered into components
	lm.components = append(lm.components, discovered...)

	if len(discovered) > 0 {
		flog.Log().Info("Discovered %d lifecycle components from container", len(discovered))
	} else {
		flog.Log().Info("No lifecycle components discovered from container")
	}
}

// StartAll starts all registered components in ascending order of priority.
func (lm *LifecycleManager) StartAll(ctx context.Context) error {
	lm.lock.Lock()
	defer lm.lock.Unlock()

	if lm.started {
		return fmt.Errorf("lifecycle manager already started")
	}

	sort.Slice(lm.components, func(i, j int) bool {
		return lm.components[i].priority < lm.components[j].priority
	})

	flog.Log().Info("Starting application lifecycle components...")

	ranges := [][2]LifecyclePriority{
		{0, 99},
		{100, 199},
		{200, 299},
		{300, 999999},
	}

	for _, rg := range ranges {
		for _, entry := range lm.components {
			if entry.priority >= rg[0] && entry.priority <= rg[1] {
				comp := entry.component
				flog.Log().Info("[Lifecycle] Starting %s...", comp.Name())
				if h, ok := comp.(LifecycleWithHooks); ok {
					if err := h.BeforeStart(ctx); err != nil {
						flog.Log().Error("[Lifecycle] BeforeStart failed for %s: %v", comp.Name(), err)
						return fmt.Errorf("before start failed for %s: %w", comp.Name(), err)
					}
				}
				if err := comp.OnStart(ctx); err != nil {
					flog.Log().Error("[Lifecycle] Failed to start %s: %v", comp.Name(), err)
					return fmt.Errorf("failed to start %s: %w", comp.Name(), err)
				}
				if h, ok := comp.(LifecycleWithHooks); ok {
					if err := h.AfterStart(ctx); err != nil {
						flog.Log().Error("[Lifecycle] AfterStart failed for %s: %v", comp.Name(), err)
						return fmt.Errorf("after start failed for %s: %w", comp.Name(), err)
					}
				}
				flog.Log().Info("[Lifecycle] Started %s", comp.Name())
			}
		}
	}

	lm.started = true
	flog.Log().Info("Application started successfully")
	return nil
}

// StopAll stops all registered components in descending order of priority (Reverse of Start).
func (lm *LifecycleManager) StopAll(ctx context.Context) error {
	lm.lock.Lock()
	defer lm.lock.Unlock()

	if !lm.started {
		return nil
	}

	flog.Log().Info("Stopping application lifecycle components...")

	var joinedErr error
	for i := len(lm.components) - 1; i >= 0; i-- {
		entry := lm.components[i]
		comp := entry.component
		flog.Log().Info("[Lifecycle] Stopping %s...", comp.Name())
		if h, ok := comp.(LifecycleWithHooks); ok {
			if err := h.BeforeStop(ctx); err != nil {
				flog.Log().Error("[Lifecycle] BeforeStop error for %s: %v", comp.Name(), err)
			}
		}
		if err := comp.OnStop(ctx); err != nil {
			flog.Log().Error("[Lifecycle] Error stopping %s: %v", comp.Name(), err)
			joinedErr = fmt.Errorf("%w", err)
		} else {
			flog.Log().Info("[Lifecycle] Stopped %s", comp.Name())
		}
		if h, ok := comp.(LifecycleWithHooks); ok {
			if err := h.AfterStop(ctx); err != nil {
				flog.Log().Error("[Lifecycle] AfterStop error for %s: %v", comp.Name(), err)
				joinedErr = fmt.Errorf("%w", err)
			}
		}
	}

	lm.started = false
	flog.Log().Info("Application stopped")
	return joinedErr
}

// --- Helper for functional components ---

// FunctionalLifecycle adapts functions to the Lifecycle interface.
type FunctionalLifecycle struct {
	name        string
	onStart     func(ctx context.Context) error
	onStop      func(ctx context.Context) error
	priority    LifecyclePriority
	beforeStart func(ctx context.Context) error
	afterStart  func(ctx context.Context) error
	beforeStop  func(ctx context.Context) error
	afterStop   func(ctx context.Context) error
}

func NewFunctionalLifecycle(name string, start func(ctx context.Context) error, stop func(ctx context.Context) error) *FunctionalLifecycle {
	return &FunctionalLifecycle{
		name:     name,
		onStart:  start,
		onStop:   stop,
		priority: PriorityDomain,
	}
}

func NewFunctionalLifecycleWithPriority(name string, p LifecyclePriority, start func(ctx context.Context) error, stop func(ctx context.Context) error) *FunctionalLifecycle {
	return &FunctionalLifecycle{
		name:     name,
		onStart:  start,
		onStop:   stop,
		priority: p,
	}
}

func (f *FunctionalLifecycle) Name() string {
	return f.name
}

func (f *FunctionalLifecycle) OnStart(ctx context.Context) error {
	if f.onStart != nil {
		return f.onStart(ctx)
	}
	return nil
}

func (f *FunctionalLifecycle) OnStop(ctx context.Context) error {
	if f.onStop != nil {
		return f.onStop(ctx)
	}
	return nil
}

func (f *FunctionalLifecycle) Priority() LifecyclePriority {
	return f.priority
}

func (f *FunctionalLifecycle) BeforeStart(ctx context.Context) error {
	if f.beforeStart != nil {
		return f.beforeStart(ctx)
	}
	return nil
}

func (f *FunctionalLifecycle) AfterStart(ctx context.Context) error {
	if f.afterStart != nil {
		return f.afterStart(ctx)
	}
	return nil
}

func (f *FunctionalLifecycle) BeforeStop(ctx context.Context) error {
	if f.beforeStop != nil {
		return f.beforeStop(ctx)
	}
	return nil
}

func (f *FunctionalLifecycle) AfterStop(ctx context.Context) error {
	if f.afterStop != nil {
		return f.afterStop(ctx)
	}
	return nil
}
