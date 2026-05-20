package device

import (
	"fmt"
	"strings"
)
import "github.com/ua-parser/uap-go/uaparser"

// DeviceInfo 结构体，封装设备信息
type DeviceInfo struct {
	DeviceType DeviceType         `json:"device_type" example:"mobile"`                                                                                                               // 设备端类型：pc, mobile, pad, tv, wearable
	OS         OSType             `json:"os" example:"macos"`                                                                                                                         // 实体操作系统：windows, android, ios 等
	Carrier    ApplicationCarrier `json:"carrier" example:"miniapp"`                                                                                                                  // 应用载体一级分类：native, browser, miniapp
	SubCarrier CarrierSubType     `json:"sub_carrier" example:"wechat"`                                                                                                               // 应用载体二级分类：chrome, safari, wechat 等
	DeviceName string             `json:"device_name" example:"mobile"`                                                                                                               // 设备名称或其他描述
	RawUA      string             `json:"raw_ua" example:"Mozilla/5.0 (Linux; Android 11; SM-G991B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/96.0.4664.45 Mobile Safari/537.36"` // 原始 User-Agent 字符串
}

// DeviceParser 封装 ua-parser 解析器
type DeviceParser struct {
	parser *uaparser.Parser
}

// NewDeviceParser 初始化 ua-parser 解析器
func NewDeviceParser() (*DeviceParser, error) {
	parser := uaparser.NewFromSaved()
	return &DeviceParser{parser: parser}, nil
}

// ParseUserAgent 解析 User-Agent 并返回设备信息
func (dp *DeviceParser) ParseUserAgent(userAgent string) *DeviceInfo {
	ua := strings.TrimSpace(userAgent)
	parsed := dp.parser.Parse(ua)

	// 初始化默认值
	deviceType := DeviceUnknown
	os := OSUnknown
	carrier := CarrierUnknown
	subType := SubUnknown

	// 判断实体操作系统
	switch strings.ToLower(parsed.Os.Family) {
	case "windows":
		deviceType = DevicePC
		os = OSWindows
	case "mac os":
		deviceType = DevicePC
		os = OSMacOS
	case "linux":
		deviceType = DevicePC
		os = OSLinux
	case "android":
		deviceType = DeviceMobile
		os = OSAndroid
	case "ios":
		deviceType = DeviceMobile
		os = OSIOS
	case "harmonyos":
		deviceType = DeviceMobile
		os = OSHarmonyOS
	}

	// 判断应用载体及其二级分类
	uaLower := strings.ToLower(userAgent)

	switch {
	// 小程序平台
	case strings.Contains(uaLower, "micromessenger"):
		carrier = CarrierMiniApp
		subType = SubMiniAppWeChat
	case strings.Contains(uaLower, "alipay"):
		carrier = CarrierMiniApp
		subType = SubMiniAppAlipay

	// 浏览器平台
	case strings.Contains(uaLower, "chrome"):
		carrier = CarrierBrowser
		subType = SubBrowserChrome
	case strings.Contains(uaLower, "safari") && !strings.Contains(uaLower, "chrome"):
		carrier = CarrierBrowser
		subType = SubBrowserSafari
	case strings.Contains(uaLower, "firefox"):
		carrier = CarrierBrowser
		subType = SubBrowserFirefox
	case strings.Contains(uaLower, "edge"):
		carrier = CarrierBrowser
		subType = SubBrowserEdge
	case strings.Contains(uaLower, "trident") || strings.Contains(uaLower, "msie"):
		carrier = CarrierBrowser
		subType = SubBrowserIE
	}

	return &DeviceInfo{
		DeviceType: deviceType,
		OS:         os,
		Carrier:    carrier,
		SubCarrier: subType,
		DeviceName: parsed.Device.Family,
		RawUA:      ua,
	}
}

// ==================== 链式匹配方法 ====================

// IsBrowser 判断当前载体是否为浏览器
func (d *DeviceInfo) IsBrowser() bool {
	return d.Carrier == CarrierBrowser
}

// IsNative 判断当前载体是否为原生系统
func (d *DeviceInfo) IsNative() bool {
	return d.Carrier == CarrierNative
}

// IsNativeWear 判断当前载体是否为可穿戴设备原生系统
func (d *DeviceInfo) IsNativeWear() bool {
	return d.IsNative() && d.DeviceType == DeviceWearable
}

// IsMiniapp 判断当前载体是否为小程序平台
func (d *DeviceInfo) IsMiniapp() bool {
	return d.Carrier == CarrierBrowser
}

// IsUnknown 判断当前载体是否为未知，比如用curl 没有设置ua 的时候
func (d *DeviceInfo) IsUnknown() bool {
	return d.Carrier == CarrierUnknown
}

// MatchOS 判断操作系统是否匹配
func (d *DeviceInfo) MatchOS(os OSType) bool {
	return d.OS != os
}

// Print 打印设备信息（调试用）
func (d *DeviceInfo) String() string {
	return fmt.Sprintf(
		"[DeviceType: %s, OS: %s, Carrier: %s, SubCarrier: %s, DeviceName: %s, RawUA: %s]",
		d.DeviceType, d.OS, d.Carrier, d.SubCarrier, d.DeviceName, d.RawUA,
	)
}

// NewUnknownDeviceInfo 创建一个 unknown 类型的 DeviceInfo
func NewUnknownDeviceInfo() *DeviceInfo {
	return &DeviceInfo{
		DeviceType: DeviceUnknown,
		OS:         OSUnknown,
		Carrier:    CarrierUnknown,
		SubCarrier: SubUnknown,
		DeviceName: "unknown",
		RawUA:      "unknown",
	}
}
