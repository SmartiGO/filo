package device

// DeviceType 枚举：设备端类型
type DeviceType string

const (
	DevicePC       DeviceType = "pc"       // 电脑端
	DeviceMobile   DeviceType = "mobile"   // 手机端
	DevicePad      DeviceType = "pad"      // 平板端
	DeviceTV       DeviceType = "tv"       // 电视端
	DeviceWearable DeviceType = "wearable" // 穿戴设备 需要细分，穿戴类范围过大
	DeviceUnknown  DeviceType = "unknown"  // 未知设备
)

// OSType 枚举：实体操作系统
type OSType string

const (
	OSWindows   OSType = "windows"
	OSMacOS     OSType = "macos"
	OSLinux     OSType = "linux"
	OSAndroid   OSType = "android"
	OSIOS       OSType = "ios"
	OSHarmonyOS OSType = "harmonyos"
	OSTizen     OSType = "tizen"
	OSWebOS     OSType = "webos"
	OSWatchOS   OSType = "watchos"
	OSWearOS    OSType = "wearos"
	OSUnknown   OSType = "unknown"
)

// ApplicationCarrier 枚举：应用载体类型
type ApplicationCarrier string

const (
	CarrierNative  ApplicationCarrier = "native"  // 原生系统应用
	CarrierBrowser ApplicationCarrier = "browser" // 浏览器
	CarrierMiniApp ApplicationCarrier = "miniapp" // 小程序平台
	CarrierUnknown ApplicationCarrier = "unknown" // 未知平台
)

// CarrierSubType 应用载体二级分类
type CarrierSubType string

const (
	// 浏览器子类
	SubBrowserChrome  CarrierSubType = "chrome"
	SubBrowserSafari  CarrierSubType = "safari"
	SubBrowserFirefox CarrierSubType = "firefox"
	SubBrowserEdge    CarrierSubType = "edge"
	SubBrowserIE      CarrierSubType = "ie"

	// 小程序子类
	SubMiniAppWeChat CarrierSubType = "wechat"
	SubMiniAppAlipay CarrierSubType = "alipay"

	// 未知子类
	SubUnknown CarrierSubType = "unknown"
)
