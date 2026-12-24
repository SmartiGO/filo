package flog

import (
	"sync"
	"testing"
)

// resetForTest 把全局 logger 复位到「未初始化」状态。
// 只有测试可写：current 是 atomic.Pointer，可安全 Store(nil)。
func resetForTest() {
	current.Store(nil)
}

// TestConcurrentFirstUse_NoRace 回归测试：并发首次使用包级日志函数时，
// 原实现里 BuildLogger 对全局 logger/packageLogger 的写与 getWrapperLogger 的读并发，
// 在 -race 下会报 DATA RACE（读方还可能拿到 WithSkip 尚未写完 zapLogger 字段的半构造实例）。
func TestConcurrentFirstUse_NoRace(t *testing.T) {
	resetForTest()

	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			Debugf("concurrent first use %d", n)
			Infof("concurrent first use %d", n)
			_ = IsDebug()
			_ = ZapLog()
		}(i)
	}
	wg.Wait()

	if current.Load() == nil {
		t.Fatal("并发首次使用后 current 应已被初始化")
	}
}

// TestConcurrentRebuild_NoRace 覆盖运行期重新构建 logger 与并发读同时发生的情形。
func TestConcurrentRebuild_NoRace(t *testing.T) {
	resetForTest()
	BuildLogger("debug", "")

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if n%8 == 0 {
				BuildLogger("info", "")
				return
			}
			Debugf("rebuild %d", n)
			_ = ZapLog()
		}(i)
	}
	wg.Wait()
}
