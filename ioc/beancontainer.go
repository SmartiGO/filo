package ioc

import (
"errors"
"fmt"
"maps"
"reflect"
"sync"
)

// ErrNotFound 表示容器中不存在指定 Bean。
var ErrNotFound = errors.New("bean not found")

// ErrCyclicDependency 表示解析过程中检测到循环依赖。
var ErrCyclicDependency = errors.New("cyclic dependency detected")

var errorType = reflect.TypeFor[error]()

// BeanDesc 描述一个已注册的 Bean。
type BeanDesc struct {
	Name        string
	Constructor any
	Singleton   bool
	Instance    any
	created     bool
	creating    bool
	wait        chan struct{}
}

type BeanContainer struct {
LifecycleManager // 生命周期钩子管理
mu        sync.RWMutex
beans     map[string]*BeanDesc
resolving map[string]bool
}
// New 创建一个新的 BeanContainer。
func New() *BeanContainer {
return &BeanContainer{
beans:     make(map[string]*BeanDesc),
resolving: make(map[string]bool),
}
}

// Register 注册一个 Bean 构造函数。
// 构造函数必须返回 value 或 (value, error)。
func (c *BeanContainer) Register(name string, constructor any, singleton bool) {
	if name == "" {
		panic("bean name cannot be empty")
	}

	fnType := reflect.TypeOf(constructor)
	if fnType == nil || fnType.Kind() != reflect.Func {
		panic("constructor must be a function")
	}
	if err := validateConstructor(fnType); err != nil {
		panic(err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.beans[name]; exists {
		panic(fmt.Sprintf("bean %q already registered", name))
	}
	c.beans[name] = &BeanDesc{
		Name:        name,
		Constructor: constructor,
		Singleton:   singleton,
	}
}

// RegisterSingleton 是 Register(name, constructor, true) 的简写。
func (c *BeanContainer) RegisterSingleton(name string, constructor any) {
	c.Register(name, constructor, true)
}

// Resolve 解析指定名称的 Bean。
func (c *BeanContainer) Resolve(name string) (any, error) {
	return c.resolve(name, make(map[string]bool))
}

func (c *BeanContainer) resolve(name string, chain map[string]bool) (any, error) {
	if chain[name] {
		return nil, fmt.Errorf("%w: %q", ErrCyclicDependency, name)
	}

	c.mu.RLock()
	desc, ok := c.beans[name]
	if !ok {
		c.mu.RUnlock()
		return nil, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	if desc.Singleton && desc.created {
		inst := desc.Instance
		c.mu.RUnlock()
		return inst, nil
	}
	if desc.Singleton && desc.creating {
		wait := desc.wait
		c.mu.RUnlock()
		<-wait
		return c.resolve(name, chain)
	}
	c.mu.RUnlock()

	if desc.Singleton {
		return c.resolveSingleton(desc, chain)
	}
	return c.resolvePrototype(desc, chain)
}

func (c *BeanContainer) resolveSingleton(desc *BeanDesc, chain map[string]bool) (any, error) {
	c.mu.Lock()
	if desc.created {
		inst := desc.Instance
		c.mu.Unlock()
		return inst, nil
	}
	if desc.creating {
		wait := desc.wait
		c.mu.Unlock()
		<-wait
		return c.resolve(desc.Name, chain)
	}
	desc.creating = true
	desc.wait = make(chan struct{})
	c.resolving[desc.Name] = true
	c.mu.Unlock()

	nextChain := cloneChain(chain)
	nextChain[desc.Name] = true
	inst, err := c.create(desc, nextChain)

	c.mu.Lock()
	delete(c.resolving, desc.Name)
	desc.creating = false
	if err == nil && !desc.created {
		desc.Instance = inst
		desc.created = true
	}
	close(desc.wait)
	desc.wait = nil
	if desc.created {
		inst = desc.Instance
	}
	c.mu.Unlock()

	if err != nil {
		return nil, err
	}
	return inst, nil
}

func (c *BeanContainer) resolvePrototype(desc *BeanDesc, chain map[string]bool) (any, error) {
	nextChain := cloneChain(chain)
	nextChain[desc.Name] = true

	c.mu.Lock()
	c.resolving[desc.Name] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.resolving, desc.Name)
		c.mu.Unlock()
	}()

	return c.create(desc, nextChain)
}

// create 调用构造函数并自动解析其参数依赖。
func (c *BeanContainer) create(desc *BeanDesc, chain map[string]bool) (any, error) {
	fn := reflect.ValueOf(desc.Constructor)
	fnType := fn.Type()
	if err := validateConstructor(fnType); err != nil {
		return nil, err
	}

	args := make([]reflect.Value, fnType.NumIn())
	for i := 0; i < fnType.NumIn(); i++ {
		argType := fnType.In(i)
		dep, err := c.resolveByType(argType, chain)
		if err != nil {
			return nil, fmt.Errorf("resolve arg %d (%v): %w", i, argType, err)
		}
		depValue := reflect.ValueOf(dep)
		if !depValue.IsValid() {
			return nil, fmt.Errorf("resolve arg %d (%v): invalid dependency", i, argType)
		}
		if !depValue.Type().AssignableTo(argType) {
			if depValue.Type().ConvertibleTo(argType) {
				depValue = depValue.Convert(argType)
			} else {
				return nil, fmt.Errorf("resolve arg %d (%v): got %v", i, argType, depValue.Type())
			}
		}
		args[i] = depValue
	}

	results := fn.Call(args)
	switch len(results) {
	case 1:
		return results[0].Interface(), nil
	case 2:
		if !fnType.Out(1).Implements(errorType) {
			return nil, errors.New("constructor second return value must be error")
		}
		if !results[1].IsNil() {
			return nil, results[1].Interface().(error)
		}
		return results[0].Interface(), nil
	default:
		return nil, errors.New("constructor must return value or (value, error)")
	}
}

// resolveByType 根据参数类型查找并解析匹配的 Bean。
func (c *BeanContainer) resolveByType(targetType reflect.Type, chain map[string]bool) (any, error) {
	candidateNames := c.findCandidates(targetType)
	if len(candidateNames) > 0 {
		return c.resolve(candidateNames[0], chain)
	}

	if targetType.Kind() == reflect.Interface {
		for _, name := range registerNamesForType(targetType) {
			inst, err := c.resolve(name, chain)
			if err == nil {
				return inst, nil
			}
			if !errors.Is(err, ErrNotFound) {
				return nil, err
			}
		}
	}

	return nil, fmt.Errorf("no bean found for type %v", targetType)
}

func (c *BeanContainer) findCandidates(targetType reflect.Type) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	matches := make([]string, 0)
	for _, desc := range c.beans {
		fnType := reflect.TypeOf(desc.Constructor)
		if fnType == nil || fnType.Kind() != reflect.Func || fnType.NumOut() == 0 {
			continue
		}
		retType := fnType.Out(0)
		if retType.AssignableTo(targetType) || (targetType.Kind() == reflect.Interface && retType.Implements(targetType)) {
			matches = append(matches, desc.Name)
		}
	}
	return matches
}

func registerNamesForType(targetType reflect.Type) []string {
	typeName := targetType.Name()
	trimmedName := trimInterfacePrefix(typeName)
	pkgName := targetType.PkgPath()

	names := []string{
		typeName,
		trimmedName,
		"*" + typeName,
		"*" + trimmedName,
	}
	if pkgName != "" {
		names = append(names,
			pkgName+"."+typeName,
			pkgName+"."+trimmedName,
			"*"+pkgName+"."+typeName,
			"*"+pkgName+"."+trimmedName,
		)
	}
	return uniqueStrings(names)
}

func trimInterfacePrefix(name string) string {
	if len(name) > 1 && name[0] == 'I' && name[1] >= 'A' && name[1] <= 'Z' {
		return name[1:]
	}
	return name
}

func uniqueStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}

func cloneChain(src map[string]bool) map[string]bool {
	dst := make(map[string]bool, len(src)+1)
	maps.Copy(dst, src)
	return dst
}

func validateConstructor(fnType reflect.Type) error {
	if fnType == nil || fnType.Kind() != reflect.Func {
		return errors.New("constructor must be a function")
	}
	switch fnType.NumOut() {
	case 1:
		return nil
	case 2:
		if !fnType.Out(1).Implements(errorType) {
			return errors.New("constructor second return value must be error")
		}
		return nil
	default:
		return errors.New("constructor must return value or (value, error)")
	}
}

// MustResolve 与 Resolve 类似，但出错时直接 panic。
func (c *BeanContainer) MustResolve(name string) any {
	v, err := c.Resolve(name)
	if err != nil {
		panic(err)
	}
	return v
}
