package di

import (
    "fmt"
    "reflect"
)

// Injectable 是标识可被扫描和注入的接口
type Injectable interface {
    DiName() string
}

type Di struct {}

// InterfaceDIName 以接口类型生成容器使用的注册名
// 传入参数必须是“接口类型的指针”，例如：InterfaceDIName((*mypkg.MyInterface)(nil))
func InterfaceDIName(ptrToInterface any) string {
    t := reflect.TypeOf(ptrToInterface)
    if t == nil || t.Kind() != reflect.Ptr || t.Elem().Kind() != reflect.Interface {
        panic("InterfaceDIName expects a pointer to an interface type, e.g., (*pkg.Interface)(nil)")
    }

    iface := t.Elem()
    name := iface.Name()
    // 与 BeanContainer.getRegisterName 的接口命名约定保持一致
    if len(name) > 1 && name[0] == 'I' && name[1] >= 'A' && name[1] <= 'Z' {
        name = name[1:]
    }
    return fmt.Sprintf("%s.%s", iface.PkgPath(), name)
}

// ScanAndRegister 自动扫描实现 Injectable 接口的类型并注册
//func (Di) ScanAndRegister(container *Container, objs ...interface{}) {
//	for _, obj := range objs {
//		t := reflect.TypeOf(obj)
//		if t.Kind() == reflect.Ptr {
//			t = t.Elem()
//		}
//
//		// 检查是否实现 Injectable 接口
//		if reflect.TypeOf(obj).Implements(reflect.TypeOf((*Injectable)(nil)).Elem()) {
//			instance := reflect.New(t).Interface()
//			name := instance.(Injectable).DiName()
//			container.Register(name, instance)
//			fmt.Printf("Registered service: %s\n", name)
//		}
//	}
//}

// ScanPackage 扫描包，检查是否实现接口并注册
//func (d Di) ScanPackage(container *Container, interfaceType types.Type, pkgPaths []string) {
//	fmt.Println("Constructed interfaceType:", interfaceType)
//	cfg := &packages.Config{
//		Mode: packages.LoadTypes | packages.NeedSyntax,
//	}
//
//	// 加载包
//	for _, pkgPath := range pkgPaths {
//		pkgs, err := packages.Load(cfg, pkgPath+"/...")
//		if err != nil {
//			fmt.Println("Error loading packages:", err)
//			return
//		}
//
//		for _, pkg := range pkgs {
//			scope := pkg.Types.Scope()
//			for _, name := range scope.Names() {
//				obj := scope.Lookup(name)
//
//				// 检查是否是类型定义
//				if typeName, ok := obj.(*types.TypeName); ok {
//					named, ok := typeName.Type().(*types.Named)
//					if !ok {
//						continue
//					}
//
//					// 检查是否实现目标接口
//					if types.Implements(named, interfaceType.Underlying().(*types.Interface)) {
//						// 获取服务名并注册
//						//serviceName := fmt.Sprintf("%s_service", typeName.Name()) // 自定义服务命名规则
//						//container.Register(serviceName, named)
//						//fmt.Printf("Registered service: %s with type %s\n", serviceName, named.String())
//
//					}
//				}
//			}
//		}
//	}
//}
//
//func (d Di) ScanPackageForInterfaces(container *Container, interfaceTypes []types.Type, pkgPaths []string) {
//	for _, iface := range interfaceTypes {
//		d.ScanPackage(container, iface, pkgPaths)
//	}
//}
