package context

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/smarteam999/smart-media/filo/flog"
)

// BeanDefinition holds the bean instance and its type
type BeanDefinition struct {
	Instance   interface{}
	Type       reflect.Type
	PrimaryFor map[string]bool
}

// BeanContainer 容器
type BeanContainer[T any] struct {
	beans map[string]*BeanDefinition // 按名称存储实例
	//types     map[reflect.Type]T // 按类型存储实例
	//injected map[string]bool //存储实例注入标记
	lock      sync.RWMutex
	typeCache map[reflect.Type][]string
}

// NewBeanContainer 获取新容器
func NewBeanContainer() *BeanContainer[any] {
	return &BeanContainer[any]{
		beans: make(map[string]*BeanDefinition),
		//types:     make(map[reflect.Type]any),
		//injected: make(map[string]bool),
		typeCache: make(map[reflect.Type][]string),
	}
}

// Register 自动注册实例到容器，使用时用类型注入
func (c *BeanContainer[T]) Register(instance T) error {
	typ := reflect.TypeOf(instance)

	// 检查类型是否为指针
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem() // 获取指针指向的类型
	}

	// 自动生成注册名
	registerName := c.getRegisterName(typ)
	// 存储实例，同时存储按名字和按类型
	return c.RegisterWithName(registerName, instance)
	//c.types[typ] = instance
}

// getRegisterName 通过类型获取注册名
func (c *BeanContainer[T]) getRegisterName(typ reflect.Type) string {
	// 检查类型是否为指针
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem() // 获取指针指向的类型
	}

	// 获取包名
	pkgPath := typ.PkgPath()
	typeName := typ.Name()

	// 检查类型是否为接口,如果为接口则改用名称获取
	if typ.Kind() == reflect.Interface {
		// 根据约定，当 typeName 的首位为 I 时，移除 I 即为真实注册名
		if len(typeName) > 1 && typeName[0] == 'I' && typeName[1] >= 'A' && typeName[1] <= 'Z' {
			typeName = typeName[1:] // 去掉首字母 'I'
		}
	}

	// 自动生成注册名
	registerName := fmt.Sprintf("%s.%s", pkgPath, typeName)
	return registerName
}

// RegisterWithName 通过指定名注册实例,当同一个struct有多个实例要注册时，采用指定名注册，以便区分
func (c *BeanContainer[T]) RegisterWithName(name string, instance T) error {
	c.lock.Lock()
	defer c.lock.Unlock()

	typ := reflect.TypeOf(instance)
	// 检查类型是否为指针,限制只能注册指针
	if typ.Kind() != reflect.Ptr {
		return fmt.Errorf("Only Register PTR instance ！ current try register instance is : %v", instance)
	}

	if _, exists := c.beans[name]; exists {
		return errors.New("bean already registered: " + name)
	}

	flog.Log().Info("register instance [%v]", name)
	c.beans[name] = &BeanDefinition{
		Instance:   instance,
		Type:       reflect.TypeOf(instance),
		PrimaryFor: make(map[string]bool),
	}

	//c.instances[name] = instance
	//c.injected[name] = false
	//注意，当出现不同名字但同一个类型时，会出现覆盖！！
	//c.types[reflect.TypeOf(instance)] = instance
	return nil
}

func (c *BeanContainer[T]) MarkPrimaryFor(name string, iface string) error {
	c.lock.Lock()
	defer c.lock.Unlock()
	bean, ok := c.beans[name]
	if !ok {
		return fmt.Errorf("no such bean: %s", name)
	}
	bean.PrimaryFor[strings.ToLower(iface)] = true
	return nil
}

func (c *BeanContainer[T]) ValidatePrimaries() error {
	c.lock.RLock()
	defer c.lock.RUnlock()
	counter := make(map[string]int)
	for _, def := range c.beans {
		for k, v := range def.PrimaryFor {
			if v {
				counter[k]++
				if counter[k] > 1 {
					return fmt.Errorf("multiple primary beans for interface: %s", k)
				}
			}
		}
	}
	return nil
}

// GetByName 获取实例（按名称）
func (c *BeanContainer[T]) GetByName(name string) (T, error) {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.getByNameInternal(name)
}

func (c *BeanContainer[T]) getByNameInternal(name string) (T, error) {
	bean, exists := c.beans[name]
	if !exists {
		var zero T
		return zero, errors.New("no such bean: " + name)
	}

	// Assert the type to BeanDefinition[T]
	beanInstance := bean.Instance
	beanDef, ok := beanInstance.(T)
	if !ok {
		var zero T
		return zero, errors.New("type mismatch for bean: " + name)
	}

	return beanDef, nil
}

func (c *BeanContainer[T]) getCandidatesForInterfaceInternal(typ reflect.Type) ([]string, error) {
	if cached, ok := c.typeCache[typ]; ok {
		return cached, nil
	}

	var names []string
	for name, bean := range c.beans {
		bt := bean.Type
		if bt.Implements(typ) || (bt.Kind() == reflect.Ptr && bt.Elem().Implements(typ)) {
			names = append(names, name)
		}
	}

	if len(names) == 0 {
		flog.Log().Error("No bean implements interface: %s. Total beans: %d", typ.String(), len(c.beans))
		return nil, fmt.Errorf("no bean implements interface: %s", typ.String())
	}

	c.typeCache[typ] = names
	return names, nil
}

// Deprecated: use getCandidatesForInterfaceInternal
func (c *BeanContainer[T]) getCandidatesForInterface(typ reflect.Type) ([]string, error) {
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.getCandidatesForInterfaceInternal(typ)
}

func toShortName(typ reflect.Type) string {
	n := typ.Name()
	if len(n) > 1 && n[0] == 'I' && n[1] >= 'A' && n[1] <= 'Z' {
		return n[1:]
	}
	return n
}

func structShortName(t reflect.Type) string {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t.Name()
}

func cleanName(name string) string {
	name = strings.ToLower(name)
	suffixes := []string{"impl", "default", "standard", "base", "simple", "mock", "stub", "proxy"}
	for _, s := range suffixes {
		name = strings.TrimSuffix(name, s)
	}
	return name
}

func bigrams(s string) map[string]int {
	s = cleanName(s)
	m := make(map[string]int)
	if len(s) < 2 {
		if len(s) == 1 {
			m[s]++
		}
		return m
	}
	for i := 0; i < len(s)-1; i++ {
		m[s[i:i+2]]++
	}
	return m
}

func diceSimilarity(a, b string) float64 {
	ma := bigrams(a)
	mb := bigrams(b)
	inter := 0
	sizeA := 0
	sizeB := 0
	for _, v := range ma {
		sizeA += v
	}
	for _, v := range mb {
		sizeB += v
	}
	for k, va := range ma {
		if vb, ok := mb[k]; ok {
			if va < vb {
				inter += va
			} else {
				inter += vb
			}
		}
	}
	if sizeA+sizeB == 0 {
		return 0
	}
	return float64(2*inter) / float64(sizeA+sizeB)
}

// GetByType 获取实例（按类型）
// 当前golang有个问题，一般注册时都是用的实例，但是通过type获取时，有可能是接口，导致无法直接type获取
// 当出现这种问题时，可以通过模拟实例来获取真实类型 @GetByInstance
// 或直接通过GetByName来获取，更直接
func (c *BeanContainer[T]) GetByType(typ reflect.Type) (T, error) {
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.getByTypeInternal(typ)
}

func (c *BeanContainer[T]) getByTypeInternal(typ reflect.Type) (T, error) {
	// 检查类型是否为指针
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem() // 获取指针指向的类型
	}

	// log the type kind
	flog.Log().Debug("GetByType: type %s, kind %s", typ.String(), typ.Kind().String())

	// 如果是接口类型，遍历容器中所有bean，查找唯一实现类
	if typ.Kind() == reflect.Interface {
		names, err := c.getCandidatesForInterfaceInternal(typ)
		if err != nil {
			var zero T
			return zero, err
		}
		if len(names) == 1 {
			inst, _ := c.getByNameInternal(names[0])
			return inst, nil
		}
		short := strings.ToLower(toShortName(typ))
		var primary string
		for _, n := range names {
			def := c.beans[n]
			if def.PrimaryFor[short] {
				primary = n
				break
			}
		}
		if primary != "" {
			inst, _ := c.getByNameInternal(primary)
			return inst, nil
		}

		// Use cleaned interface name for similarity comparison
		shortClean := cleanName(short)

		typeScores := make([]struct {
			name  string
			score float64
			sname string
		}, 0, len(names))
		for _, n := range names {
			def := c.beans[n]
			sname := structShortName(def.Type)
			// diceSimilarity internally calls cleanName via bigrams, but let's be explicit about intention
			score := diceSimilarity(shortClean, sname)
			typeScores = append(typeScores, struct {
				name  string
				score float64
				sname string
			}{name: n, score: score, sname: sname})
		}
		best := typeScores[0]
		for _, it := range typeScores[1:] {
			if it.score > best.score {
				best = it
			} else if it.score == best.score {
				if strings.Compare(it.sname, best.sname) < 0 {
					best = it
				}
			}
		}
		inst, _ := c.getByNameInternal(best.name)
		return inst, nil
	}

	// 非接口类型，按类型名转为注册名再查找
	registerName := c.getRegisterName(typ)
	instance, err := c.getByNameInternal(registerName)
	if err != nil {
		var zero T
		return zero, err
	}

	return instance, nil
}

func (c *BeanContainer[T]) GetInstancesByType(typ reflect.Type) ([]T, error) {
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Interface {
		inst, err := c.GetByType(typ)
		if err != nil {
			return nil, err
		}
		return []T{inst}, nil
	}
	names, err := c.getCandidatesForInterface(typ)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, n := range names {
		inst, err := c.GetByName(n)
		if err == nil {
			out = append(out, inst)
		}
	}
	return out, nil
}

// GetByInstance 通过模拟实例动态获取类型并返回真实实例
func (c *BeanContainer[T]) GetByInstance(instance interface{}) (T, error) {
	typ := reflect.TypeOf(instance) // 动态获取类型
	return c.GetByType(typ)
}

// Inject 自动分析并处理依赖注入
func (c *BeanContainer[T]) Inject() error {
	c.lock.Lock()
	defer c.lock.Unlock()

	for name, bean := range c.beans {
		// 检查是否是指针类型，bean固定是*BeanDefinition,不需要再判断
		//val := reflect.ValueOf(bean)
		//if val.Kind() != reflect.Ptr || val.Elem().Kind() != reflect.Struct {
		//	continue // 非结构体指针跳过
		//}

		// 自动注入结构体字段
		if err := c.injectStruct(bean.Instance); err != nil {
			return fmt.Errorf("failed to inject %s: %w", name, err)
		}
		//flog.Log().Debug("inject %v,  %+v \n", name, instance)
	}

	//flog.Log().Debug("injectAll instances %+v \n", c.instances)
	//flog.Log().Debug("injectAll types %+v \n", c.types)
	return nil
}

// injectStruct 注入结构体字段
func (c *BeanContainer[T]) injectStruct(instance interface{}) error {
	val := reflect.ValueOf(instance).Elem()
	typ := val.Type()

	//flog.Log().Debug("start injectStruct name is: %v , instance is %v \n", c.getRegisterName(typ), instance)

	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		fieldType := typ.Field(i)

		// 检查是否有 inject 标签
		tag, hasTag := fieldType.Tag.Lookup("inject")

		var dependency interface{}
		var registerName string
		var err error

		if hasTag {
			if tag != "" {
				// 如果标签有值，按名称查找
				registerName = tag
				dependency, err = c.getByNameInternal(registerName)
			} else {
				// 如果标签值为空，按类型查找（支持接口字段按实现匹配）
				dependency, err = c.getByTypeInternal(field.Type())
			}

			//在明确标记了tag的情况下，不允许出现找不到的情况
			if err != nil || dependency == nil {
				return fmt.Errorf("failed to inject field %s，cannot found dependency！", fieldType.Name)
			}
		} else {
			// 如果没有 inject 标签，则跳过，不要尝试无tag注入，因为会注入很多外部struct，导致情况失控
			continue
			//忽略基本类型
			//if isBasicType(field.Type()) {
			//	continue
			//}
			//
			////如果是指针或结构体，则尝试注入，允许出现找不到的情况
			//if reflect.ValueOf(dependency).Kind() == reflect.Ptr && reflect.ValueOf(dependency).Elem().Kind() == reflect.Struct {
			//	registerName = c.getRegisterName(field.Type())
			//	dependency, err = c.GetByName(registerName)
			//	if dependency == nil {
			//		continue
			//	}
			//}
		}

		if err != nil {
			return fmt.Errorf("failed to inject field %s: %w", fieldType.Name, err)
		}

		// 递归注入依赖的字段
		if reflect.ValueOf(dependency).Kind() == reflect.Ptr && reflect.ValueOf(dependency).Elem().Kind() == reflect.Struct {
			if err := c.injectStruct(dependency); err != nil {
				return fmt.Errorf("failed to recursively inject dependency for field %s: %w", fieldType.Name, err)
			}
		}

		//开始执行DI
		if field.CanSet() {
			field.Set(reflect.ValueOf(dependency))
		} else {
			// 如果字段不可设置，尝试调用 Set 方法, 字段名的首字母需要大写
			methodName := "Set" + capitalize(fieldType.Name)
			setter := val.Addr().MethodByName(methodName) // 确保是指针类型的调用
			if setter.IsValid() && setter.Type().NumIn() == 1 {
				// 检查参数类型是否匹配
				dependencyValue := reflect.ValueOf(dependency)
				if dependencyValue.Type().AssignableTo(setter.Type().In(0)) {
					// 调用 Set 方法
					setter.Call([]reflect.Value{dependencyValue})
					//flog.Log().Debug("inject struct %+v \n", instance)
				} else {
					return fmt.Errorf("field %s: dependency type mismatch for setter", fieldType.Name)
				}
			} else {
				// 如果字段不可设置且无有效 Set 方法，抛出异常
				return fmt.Errorf("field %s: cannot be set and no valid setter found", fieldType.Name)
			}
		}

		//flog.Log().Debug("end injectStruct name is: %v , instance is %+v \n", c.getRegisterName(typ), instance)
	}
	return nil
}

// capitalize 将字符串首字母大写
func capitalize(str string) string {
	if str == "" {
		return str
	}
	return strings.ToUpper(str[:1]) + str[1:]
}

// isBasicType 判断类型是否为基本类型
func IsBasicType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64,
		reflect.Complex64, reflect.Complex128,
		reflect.String:
		return true
	default:
		return false
	}
}
