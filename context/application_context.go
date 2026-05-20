package context

import (
	stdContext "context"
	"fmt"
	"reflect"
	"sync"
)

//// BeanDefinition holds the bean instance and its type
//type BeanDefinition struct {
//	Instance interface{}
//	Type     reflect.Type
//}

// ApplicationContext is the core context manager
type ApplicationContext struct {
	beanContainer    *BeanContainer[any]
	lifecycleManager *LifecycleManager
	lock             sync.RWMutex
}

var (
	applicationInstance *ApplicationContext
	applicationOnce     sync.Once
)

// GetApplicationContext 获取当前应用的单例上下文空间
func GetApplicationContext() *ApplicationContext {
	//单例上下文
	applicationOnce.Do(func() {
		applicationInstance = &ApplicationContext{
			beanContainer:    NewBeanContainer(),
			lifecycleManager: NewLifecycleManager(),
		}
	})
	return applicationInstance
}

func (ctx *ApplicationContext) GetBeanContext() *BeanContainer[any] {
	return ctx.beanContainer
}

// RegisterLifecycle registers a component to the lifecycle manager.
func (ctx *ApplicationContext) RegisterLifecycle(component Lifecycle, priority LifecyclePriority) {
	ctx.lifecycleManager.Register(component, priority)
}

// StartLifecycle starts all registered lifecycle components.
func (ctx *ApplicationContext) StartLifecycle(stdCtx stdContext.Context) error {
	if err := ctx.beanContainer.ValidatePrimaries(); err != nil {
		panic(err)
	}
	// Auto-discover lifecycle components from container before starting
	ctx.lifecycleManager.LoadFromContainer(ctx.beanContainer)
	return ctx.lifecycleManager.StartAll(stdCtx)
}

// StopLifecycle stops all registered lifecycle components.
func (ctx *ApplicationContext) StopLifecycle(stdCtx stdContext.Context) error {
	return ctx.lifecycleManager.StopAll(stdCtx)
}

// GetInstanceByType 泛型获取实例的函数
// 注意！！！这里泛型暂不支持填写指针类型，只支持非指针类型,实际container存储的都是指针类型，所以这里返回的也是指针
func GetInstanceByType[T any]() (*T, error) {
	typ := reflect.TypeOf((*T)(nil)).Elem() // 获取泛型类型的反射类型

	//flog.Log().Debug("GetInstanceByType typ %+v \n", typ)
	instance, err := GetApplicationContext().beanContainer.GetByType(typ)
	if err != nil {
		return nil, err
	}
	//flog.Log().Debug("GetInstanceByType instance %+v \n", instance)
	//flog.Log().Debug("Type mismatch: actual %s, expected %s \n", actualType, expectedType)

	//断言成功
	if typedInstance, ok := instance.(*T); ok {
		return typedInstance, nil
	}

	// 显式类型断言
	actualType := reflect.TypeOf(instance)
	expectedType := reflect.TypeOf((*T)(nil))
	return nil, fmt.Errorf("GetInstanceByType failure!! The type mismatch: actual %s, expected %s", actualType, expectedType)
}

func GetInstanceByName[T any](name string) (T, error) {
	v, err := GetApplicationContext().beanContainer.GetByName(name)
	if err != nil {
		var zero T
		return zero, err
	}
	if typed, ok := v.(T); ok {
		return typed, nil
	}
	var zero T
	return zero, fmt.Errorf("GetInstanceByName failure!! The type mismatch")
}

// GetInterfaceByType 泛型获取接口实例
// T 必须是接口类型
func GetInterfaceByType[T any]() (T, error) {
	var zero T
	typ := reflect.TypeOf((*T)(nil)).Elem()

	if typ.Kind() != reflect.Interface {
		return zero, fmt.Errorf("GetInterfaceByType: T must be an interface type")
	}

	instance, err := GetApplicationContext().beanContainer.GetByType(typ)
	if err != nil {
		return zero, err
	}

	if typedInstance, ok := instance.(T); ok {
		return typedInstance, nil
	}

	actualType := reflect.TypeOf(instance)
	return zero, fmt.Errorf("GetInterfaceByType failure!! The type mismatch: actual %s, expected %s", actualType, typ)
}

// GetInstance 统一获取实例（所见即所得）
// 用法 1 (结构体指针): GetInstance[*BotManager]()
// 用法 2 (接口):      GetInstance[AgentRuleRepository]()
func GetInstance[T any]() (T, error) {
	var zero T
	typ := reflect.TypeOf((*T)(nil)).Elem()

	instance, err := GetApplicationContext().beanContainer.GetByType(typ)
	if err != nil {
		return zero, err
	}

	if typedInstance, ok := instance.(T); ok {
		return typedInstance, nil
	}

	actualType := reflect.TypeOf(instance)
	return zero, fmt.Errorf("GetInstance failure!! The type mismatch: actual %s, expected %s", actualType, typ)
}
