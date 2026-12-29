package flog

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
)

func captureSpecOutput(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}
	os.Stdout = w
	func() {
		defer func() {
			os.Stdout = old
			resetForTest()
		}()
		fn()
	}()
	if err := w.Close(); err != nil {
		t.Fatalf("关闭管道失败: %v", err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("读取管道失败: %v", err)
	}
	_ = r.Close()
	return string(data)
}

func TestParseLogLevel(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"error", "error"},
		{"ERROR", "error"},
		{"warn", "warn"},
		{"WARN", "warn"},
		{"warning", "warn"},
		{"Warning", "warn"},
		{"info", "info"},
		{"INFO", "info"},
		{"debug", "debug"},
		{" DEBUG ", "debug"},
		{"", "info"},
		{"unknown", "info"},
	}
	for _, tc := range cases {
		if got := parseLogLevel(tc.in).String(); got != tc.want {
			t.Errorf("parseLogLevel(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildLoggerWithConfig_SpecJSON(t *testing.T) {
	out := captureSpecOutput(t, func() {
		BuildLoggerWithConfig(LoggerConfig{
			Level:       "INFO",
			Format:      "json",
			ServiceName: "superstrm",
			Environment: "production",
			Spec:        true,
		})
		WithEvent("user.login.success").WithAttributes(map[string]any{
			"user_id":       42,
			"ok":            true,
			"error_code":    "E_TEST",
			"error_kind":    "business_error",
			"error_message": "bad credentials",
		}).Info("登录成功 %s", "alice")
	})

	var payload map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "登录成功") {
			continue
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("JSON 行解析失败: %v line=%q", err, raw)
		}
		break
	}
	if payload == nil {
		t.Fatalf("未找到目标日志行: %q", out)
	}
	if _, ok := payload["time"]; ok {
		t.Error("规范 JSON 不应包含 legacy time 键")
	}
	if _, ok := payload["msg"]; ok {
		t.Error("规范 JSON 不应包含 legacy msg 键")
	}
	if payload["level"] != "info" || payload["service_name"] != "superstrm" ||
		payload["environment"] != "production" || payload["event_name"] != "user.login.success" ||
		payload["message"] != "登录成功 alice" {
		t.Errorf("规范字段异常: %+v", payload)
	}
	ts, _ := payload["timestamp"].(string)
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`).MatchString(ts) {
		t.Errorf("timestamp = %q，期望 RFC3339 UTC 毫秒格式", ts)
	}
	if payload["error_code"] != "E_TEST" || payload["error_kind"] != "business_error" ||
		payload["error_message"] != "bad credentials" {
		t.Errorf("错误字段未提升到顶层: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("attributes 类型异常: %T", payload["attributes"])
	}
	if attrs["user_id"] != float64(42) || attrs["ok"] != true {
		t.Errorf("attributes 内容异常: %+v", attrs)
	}
	if _, exists := attrs["error_code"]; exists {
		t.Error("error_code 不应重复出现在 attributes 中")
	}
}

func TestBuildLoggerWithConfig_SpecConsole(t *testing.T) {
	out := captureSpecOutput(t, func() {
		BuildLoggerWithConfig(LoggerConfig{
			Level:       "debug",
			Format:      "console",
			ServiceName: "superstrm",
			Spec:        true,
		})
		WithEvent("http.request").WithAttributes(map[string]any{
			"method":     "GET",
			"latency_ms": 35,
		}).Info("HTTP 请求完成")
	})

	var line string
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.Contains(raw, "HTTP 请求完成") {
			line = raw
			break
		}
	}
	if line == "" {
		t.Fatalf("未找到目标日志行: %q", out)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} INFO \[`).MatchString(line) {
		t.Errorf("终端规范布局头异常: %q", line)
	}
	for _, want := range []string{
		"spec_test.go:",
		"HTTP 请求完成",
		"service_name=superstrm",
		"event_name=http.request",
		"method=GET",
		"latency_ms=35",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("终端日志缺少 %q: %q", want, line)
		}
	}
}

func TestBuildLoggerWithConfig_SpecDefaults(t *testing.T) {
	out := captureSpecOutput(t, func() {
		BuildLoggerWithConfig(LoggerConfig{Level: "info", Format: "json", Spec: true})
		Info("hello")
	})
	var payload map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "hello") {
			continue
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("JSON 行解析失败: %v line=%q", err, raw)
		}
		break
	}
	if payload == nil {
		t.Fatalf("未找到目标日志行: %q", out)
	}
	if payload["service_name"] != "unknown" || payload["environment"] != "unknown" || payload["event_name"] != "general" {
		t.Errorf("默认字段异常: %+v", payload)
	}
}

func TestSpecEnvironmentConflictAndEmptyReservedField(t *testing.T) {
	out := captureSpecOutput(t, func() {
		BuildLoggerWithConfig(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "cfg-env",
			Spec:        true,
		})
		WithAttributes(map[string]any{
			"environment": "attr-env",
			"trace_id":    "",
			"user_id":     1,
		}).Info("env conflict")
	})
	var payload map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "env conflict") {
			continue
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("JSON 行解析失败: %v line=%q", err, raw)
		}
		break
	}
	if payload == nil {
		t.Fatalf("未找到目标日志行: %q", out)
	}
	if payload["environment"] != "attr-env" {
		t.Errorf("environment 应使用 attributes 覆盖值，实际 %+v", payload["environment"])
	}
	if v, ok := payload["trace_id"]; !ok || v != "" {
		t.Errorf("显式传入的空 trace_id 应保留在顶层，实际 ok=%v value=%#v", ok, v)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("attributes 类型异常: %T", payload["attributes"])
	}
	if _, exists := attrs["environment"]; exists {
		t.Error("environment 不应同时出现在 attributes")
	}
	if _, exists := attrs["trace_id"]; exists {
		t.Error("trace_id 不应同时出现在 attributes")
	}

	out = captureSpecOutput(t, func() {
		BuildLoggerWithConfig(LoggerConfig{
			Level:       "info",
			Format:      "console",
			ServiceName: "svc",
			Environment: "cfg-env",
			Spec:        true,
		})
		WithAttributes(map[string]any{
			"environment": "attr-env",
			"trace_id":    "",
		}).Info("env console")
	})
	var line string
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.Contains(raw, "env console") {
			line = raw
			break
		}
	}
	if line == "" {
		t.Fatalf("未找到目标日志行: %q", out)
	}
	if strings.Count(line, "environment=") != 1 || !strings.Contains(line, "environment=attr-env") {
		t.Errorf("console environment 应仅输出一次且取覆盖值: %q", line)
	}
	if !strings.Contains(line, `trace_id=""`) {
		t.Errorf("console 应保留空 trace_id: %q", line)
	}
}

func TestBuildLogger_LegacyFormatsUnchanged(t *testing.T) {
	out := captureSpecOutput(t, func() {
		BuildLogger("info", "")
		Info("legacy console line")
	})
	var consoleLine string
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.Contains(raw, "legacy console line") {
			consoleLine = raw
			break
		}
	}
	if consoleLine == "" {
		t.Fatalf("未找到 legacy console 日志行: %q", out)
	}
	if !regexp.MustCompile(`\d{4}/\d{2}/\d{2} - \d{2}:\d{2}:\d{2}`).MatchString(consoleLine) {
		t.Errorf("legacy console 时间布局变化: %q", consoleLine)
	}
	if strings.Contains(consoleLine, "service_name=") || strings.Contains(consoleLine, "event_name=") {
		t.Errorf("legacy console 不应包含规范字段: %q", consoleLine)
	}

	out = captureSpecOutput(t, func() {
		BuildLogger("info", "json")
		Infof("legacy json %s", "x")
	})
	var payload map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "legacy json") {
			continue
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("legacy JSON 解析失败: %v line=%q", err, raw)
		}
		break
	}
	if payload == nil {
		t.Fatalf("未找到 legacy JSON 日志行: %q", out)
	}
	if _, ok := payload["time"]; !ok {
		t.Error("legacy JSON 应保留 time 键")
	}
	if _, ok := payload["msg"]; !ok {
		t.Error("legacy JSON 应保留 msg 键")
	}
	if _, ok := payload["timestamp"]; ok {
		t.Error("legacy JSON 不应包含 timestamp 键")
	}
	if payload["msg"] != "legacy json x" {
		t.Errorf("legacy JSON msg = %v", payload["msg"])
	}
}
