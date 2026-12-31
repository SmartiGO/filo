package flog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap/zapcore"
	glogger "gorm.io/gorm/logger"
)

func parseOnlyJSONLine(t *testing.T, out string) map[string]any {
	t.Helper()
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("JSON 行解析失败: %v line=%q", err, raw)
		}
		return payload
	}
	t.Fatalf("未找到日志行: %q", out)
	return nil
}

func TestNewDoesNotPublishGlobal(t *testing.T) {
	resetForTest()
	defer resetForTest()
	if _, err := New(LoggerConfig{Level: "info"}); err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if current.Load() != nil {
		t.Fatal("New 不应写入全局 current")
	}
}

func TestNewInfoMsgTypedFieldsSpecJSON(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("hello %s",
			String("user_id", "u1"),
			Int("attempt", 2),
			Int64("total", 10),
			Bool("ok", true),
			Any("extra", "x"),
		)
	})
	payload := parseOnlyJSONLine(t, out)
	if payload["message"] != "hello %s" || payload["level"] != "info" {
		t.Fatalf("payload 异常: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("attributes 类型异常: %T", payload["attributes"])
	}
	if attrs["user_id"] != "u1" || attrs["attempt"] != float64(2) ||
		attrs["total"] != float64(10) || attrs["ok"] != true || attrs["extra"] != "x" {
		t.Fatalf("attributes 内容异常: %+v", attrs)
	}
}

func TestEnabledSetLevelAndIsMethods(t *testing.T) {
	l, err := New(LoggerConfig{Level: "warn"})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if l.Enabled(zapcore.DebugLevel) || l.Enabled(zapcore.InfoLevel) {
		t.Fatal("warn 级别不应启用 debug/info")
	}
	if !l.Enabled(zapcore.WarnLevel) || !l.Enabled(zapcore.ErrorLevel) {
		t.Fatal("warn 级别应启用 warn/error")
	}
	if l.IsDebug() || l.IsInfo() || !l.IsWarn() || l.IsError() {
		t.Fatal("Is* 应保持“当前配置级别精确等于”的兼容语义")
	}
	l.SetLevel(zapcore.DebugLevel)
	if !l.Enabled(zapcore.DebugLevel) || !l.Enabled(zapcore.InfoLevel) || !l.Enabled(zapcore.WarnLevel) || !l.Enabled(zapcore.ErrorLevel) {
		t.Fatal("SetLevel(debug) 后 Enabled 应启用全部级别")
	}
	if !l.IsDebug() || l.IsInfo() || l.IsWarn() || l.IsError() {
		t.Fatal("SetLevel(debug) 后 Is* 应仍保持精确等于语义")
	}
	if l.currentLevel() != zapcore.DebugLevel {
		t.Fatalf("currentLevel = %v", l.currentLevel())
	}
}

type testContextKey struct{}

func TestWithContextAndWithFields(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
			ContextFields: func(ctx context.Context) []Field {
				if ctx.Value(testContextKey{}) == "req-1" {
					return []Field{String("request_id", "req-1"), String("trace_id", "trace-1")}
				}
				return nil
			},
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		ctx := context.WithValue(context.Background(), testContextKey{}, "req-1")
		l.WithContext(ctx).Named("storage").InfoMsg("ctx fields")
	})
	payload := parseOnlyJSONLine(t, out)
	if payload["request_id"] != "req-1" || payload["trace_id"] != "trace-1" {
		t.Fatalf("链路字段未提升到顶层: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok || attrs["component"] != "storage" {
		t.Fatalf("attributes 内容异常: %+v", payload["attributes"])
	}
}

func TestFieldTransformHook(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
			FieldTransform: func(key string, value any) (any, bool) {
				switch key {
				case "password":
					return "***", true
				case "secret":
					return nil, false
				case "error_message":
					return "redacted", true
				default:
					return value, true
				}
			},
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.ErrorMsg("failed",
			String("password", "p@ss"),
			String("secret", "s3cr3t"),
			String("error_code", "E1"),
			String("error_kind", "system_error"),
			String("error_message", "token=abc"),
			String("keep", "yes"),
		)
	})
	payload := parseOnlyJSONLine(t, out)
	if payload["error_message"] != "redacted" || payload["level"] != "error" {
		t.Fatalf("payload 异常: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("attributes 类型异常: %T", payload["attributes"])
	}
	if attrs["password"] != "***" || attrs["keep"] != "yes" {
		t.Fatalf("transform 结果异常: %+v", attrs)
	}
	if _, exists := attrs["secret"]; exists {
		t.Fatal("secret 应被 transform 丢弃")
	}
}

func TestDurationAsMillisOption(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:            "info",
			Format:           "json",
			ServiceName:      "svc",
			Environment:      "test",
			Spec:             true,
			DurationAsMillis: true,
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("duration", Any("d", 1500*time.Millisecond))
	})
	payload := parseOnlyJSONLine(t, out)
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok || attrs["d"] != float64(1500) {
		t.Fatalf("DurationAsMillis 输出异常: %+v", payload["attributes"])
	}

	out = captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("duration", Any("d", 1500*time.Millisecond))
	})
	payload = parseOnlyJSONLine(t, out)
	attrs, ok = payload["attributes"].(map[string]any)
	if !ok || attrs["d"] != "1.5s" {
		t.Fatalf("默认 Duration 应保持字符串兼容: %+v", payload["attributes"])
	}
}

func TestSpecJSONPreservesStacktrace(t *testing.T) {
	enc := newSpecEncoder(specEncoderConfig{isJSON: true, serviceName: "svc", environment: "test"})
	buf, err := enc.EncodeEntry(zapcore.Entry{
		Time:    time.Now(),
		Level:   zapcore.ErrorLevel,
		Message: "boom",
		Stack:   "line1\nline2",
	}, nil)
	if err != nil {
		t.Fatalf("EncodeEntry() error = %v", err)
	}
	payload := parseOnlyJSONLine(t, buf.String())
	if payload["stacktrace"] != "line1\nline2" {
		t.Fatalf("stacktrace 未输出: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if ok {
		if _, exists := attrs["stacktrace"]; exists {
			t.Fatal("stacktrace 不应出现在 attributes")
		}
	}
}

func TestStacktraceLevelOption(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:           "error",
			Format:          "json",
			ServiceName:     "svc",
			Environment:     "test",
			Spec:            true,
			StacktraceLevel: "error",
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.ErrorMsg("boom")
	})
	payload := parseOnlyJSONLine(t, out)
	stack, _ := payload["stacktrace"].(string)
	if !strings.Contains(stack, "api_test.go") {
		t.Fatalf("stacktrace 未输出或内容异常: %+v", payload)
	}
}

func TestGormStructuredTrace(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		g := NewGormZapLoggerWithConfig(l, GormLoggerConfig{Structured: true, DBSystem: "sqlite"})
		g.Trace(context.Background(), time.Now().Add(-time.Second),
			func() (string, int64) { return "SELECT * FROM users", 3 }, nil)
	})
	payload := parseOnlyJSONLine(t, out)
	if payload["level"] != "warn" || payload["message"] != "database slow query" {
		t.Fatalf("payload 异常: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("attributes 类型异常: %T", payload["attributes"])
	}
	if attrs["db.system"] != "sqlite" || attrs["db.operation"] != "select" ||
		attrs["db.rows_affected"] != float64(3) {
		t.Fatalf("DB 字段异常: %+v", attrs)
	}
	fp, _ := attrs["db.query_fingerprint"].(string)
	if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Fatalf("db.query_fingerprint 异常: %q", fp)
	}
	if latency, ok := attrs["db.latency_ms"].(float64); !ok || latency < 0 {
		t.Fatalf("db.latency_ms 异常: %#v", attrs["db.latency_ms"])
	}
	if strings.Contains(out, "SELECT * FROM users") {
		t.Fatal("结构化模式不应输出原始 SQL")
	}
}

func TestNewWithOutputWriter(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{
		Level:       "info",
		Format:      "json",
		ServiceName: "svc",
		Environment: "test",
		Spec:        true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	l.InfoMsg("hello", String("k", "v"))
	payload := parseOnlyJSONLine(t, buf.String())
	if payload["message"] != "hello" {
		t.Fatalf("payload 异常: %+v", payload)
	}
}

func TestNewRejectsUnknownLevel(t *testing.T) {
	if _, err := New(LoggerConfig{Level: "bogus"}); err == nil {
		t.Fatal("未知 Level 应返回 error")
	}
	if _, err := New(LoggerConfig{Level: "info", StacktraceLevel: "bogus"}); err == nil {
		t.Fatal("未知 StacktraceLevel 应返回 error")
	}
}

func TestJSONEncodingEdgeCases(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "info",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("special <>&\u2028\u2029\n\t\x00",
			String("s", "<>&\u2028\u2029\n\t\x00"),
			String("invalid", string([]byte{0xff})),
			Any("nilSlice", []any(nil)),
			Any("nilMap", map[string]any(nil)),
			Float64("f", 1.5),
		)
	})
	if strings.Contains(out, "<") || strings.Contains(out, ">") || strings.Contains(out, "&") {
		t.Fatalf("输出未转义 HTML 字符: %q", out)
	}
	payload := parseOnlyJSONLine(t, out)
	if payload["message"] != "special <>&\u2028\u2029\n\t\x00" {
		t.Fatalf("message 解码异常: %q", payload["message"])
	}
	attrs := payload["attributes"].(map[string]any)
	if attrs["s"] != "<>&\u2028\u2029\n\t\x00" {
		t.Fatalf("s 解码异常: %q", attrs["s"])
	}
	if attrs["invalid"] != "\ufffd" {
		t.Fatalf("无效 UTF-8 应解码为替换字符: %q", attrs["invalid"])
	}
	if !strings.Contains(out, `\ufffd`) {
		t.Fatalf("无效 UTF-8 应转义为 \\ufffd: %q", out)
	}
	if _, ok := attrs["nilSlice"]; !ok || attrs["nilSlice"] != nil {
		t.Fatalf("typed nil slice 应输出 null: %#v", attrs["nilSlice"])
	}
	if _, ok := attrs["nilMap"]; !ok || attrs["nilMap"] != nil {
		t.Fatalf("typed nil map 应输出 null: %#v", attrs["nilMap"])
	}
	if attrs["f"] != 1.5 {
		t.Fatalf("float 值异常: %#v", attrs["f"])
	}
}

func TestJSONNonFiniteFloatEncodedAsNull(t *testing.T) {
	enc := newSpecEncoder(specEncoderConfig{isJSON: true, serviceName: "svc", environment: "test"})
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		buf, err := enc.EncodeEntry(zapcore.Entry{Time: time.Now(), Level: zapcore.InfoLevel, Message: "bad"}, []zapcore.Field{Float64("f", value)})
		if err != nil {
			t.Fatalf("非有限 float %v 不应返回 error: %v", value, err)
		}
		payload := parseOnlyJSONLine(t, buf.String())
		attrs := payload["attributes"].(map[string]any)
		if v, exists := attrs["f"]; !exists || v != nil {
			t.Fatalf("非有限 float %v 应输出 null: %#v", value, v)
		}
	}
}

func TestConsoleStacktraceAndDurationAsMillis(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:            "info",
			Format:           "console",
			ServiceName:      "svc",
			Environment:      "test",
			Spec:             true,
			DurationAsMillis: true,
			StacktraceLevel:  "info",
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("console", Duration("d", 1500*time.Millisecond))
	})
	if !strings.Contains(out, "d=1500") {
		t.Fatalf("console duration 数值毫秒异常: %q", out)
	}
	if !strings.Contains(out, "stacktrace=") {
		t.Fatalf("console 未输出 stacktrace: %q", out)
	}
}

func TestFieldTransformCanDropStacktrace(t *testing.T) {
	enc := newSpecEncoder(specEncoderConfig{
		isJSON:      true,
		serviceName: "svc",
		environment: "test",
		fieldTransform: func(key string, value any) (any, bool) {
			if key == "stacktrace" {
				return nil, false
			}
			return value, true
		},
	})
	buf, err := enc.EncodeEntry(zapcore.Entry{
		Time:    time.Now(),
		Level:   zapcore.ErrorLevel,
		Message: "boom",
		Stack:   "line1",
	}, nil)
	if err != nil {
		t.Fatalf("EncodeEntry() error = %v", err)
	}
	payload := parseOnlyJSONLine(t, buf.String())
	if _, exists := payload["stacktrace"]; exists {
		t.Fatalf("被 transform 丢弃的 stacktrace 不应回填: %+v", payload)
	}
}

func TestDebugMsgAndLegacyWithAttributesTransform(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "debug",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
			FieldTransform: func(key string, value any) (any, bool) {
				if key == "password" {
					return "***", true
				}
				return value, true
			},
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.DebugMsg("dbg", String("k", "v"))
		l.WithEvent("legacy").WithAttributes(map[string]any{"password": "p"}).Info("legacy")
		l.With(String("password", "p2")).InfoMsg("bound")
	})
	var lines []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("JSON 行解析失败: %v line=%q", err, raw)
		}
		lines = append(lines, payload)
	}
	if len(lines) != 3 {
		t.Fatalf("期望 3 行日志，实际 %d: %q", len(lines), out)
	}
	if lines[0]["level"] != "debug" || lines[0]["message"] != "dbg" {
		t.Fatalf("DebugMsg 输出异常: %+v", lines[0])
	}
	attrs := lines[1]["attributes"].(map[string]any)
	if attrs["password"] != "***" {
		t.Fatalf("旧接口 WithAttributes 未经过 transform: %+v", attrs)
	}
	boundAttrs := lines[2]["attributes"].(map[string]any)
	if boundAttrs["password"] != "***" {
		t.Fatalf("With 绑定字段未经过 transform: %+v", boundAttrs)
	}
}

func TestCallerLocations(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{Level: "info", Format: "console", ServiceName: "svc", Environment: "test", Spec: true})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("new-msg")
		l.With(String("k", "v")).InfoMsg("new-with-msg")
	})
	for _, msg := range []string{"new-msg", "new-with-msg"} {
		line := findSpecConsoleLine(out, msg)
		if !strings.Contains(line, "api_test.go:") {
			t.Fatalf("%s caller 定位异常: %q", msg, line)
		}
	}

	out = captureSpecOutput(t, func() {
		BuildLoggerWithConfig(LoggerConfig{Level: "info", Format: "console", ServiceName: "svc", Environment: "test", Spec: true})
		WithEvent("pkg").InfoMsg("pkg-evt-msg")
		Log().With(String("k", "v")).InfoMsg("pkg-log-msg")
		Info("pkg-func-msg")
		WithEvent("legacy").Info("pkg-legacy-evt-msg")
		WithAttributes(map[string]any{"k": "v"}).Info("pkg-legacy-attr-msg")
	})
	for _, msg := range []string{"pkg-evt-msg", "pkg-log-msg", "pkg-func-msg", "pkg-legacy-evt-msg", "pkg-legacy-attr-msg"} {
		line := findSpecConsoleLine(out, msg)
		if !strings.Contains(line, "api_test.go:") {
			t.Fatalf("%s caller 定位异常: %q", msg, line)
		}
	}
}

func findSpecConsoleLine(out, marker string) string {
	for _, raw := range strings.Split(out, "\n") {
		if strings.Contains(raw, marker) {
			return raw
		}
	}
	return ""
}

func TestGormFingerprintNormalizesLiterals(t *testing.T) {
	fp1 := gormSQLFingerprint("SELECT * FROM users WHERE id = 1 AND name = 'alice'")
	fp2 := gormSQLFingerprint("SELECT * FROM users WHERE id = 2 AND name = 'bob'")
	if fp1 != fp2 {
		t.Fatalf("字面量不同的同构 SQL 应得到相同指纹: %s != %s", fp1, fp2)
	}
	if fp1 != gormSQLFingerprint("select * from users where id = -2 and name = 'bob'") {
		t.Fatal("大小写/负数差异应归一为同指纹")
	}
	if fp1 != gormSQLFingerprint("/* c */ SELECT * FROM users WHERE id = 1 AND name = 'alice' -- tail") {
		t.Fatal("SQL 注释不应影响指纹")
	}
	if gormSQLFingerprint("/*c*/SELECT 1") != gormSQLFingerprint("SELECT 1") {
		t.Fatal("无空格前置块注释不应影响指纹或被吞字符")
	}
	if gormSQLFingerprint("SELECT 1-- comment\nFROM t") != gormSQLFingerprint("SELECT 1 FROM t") {
		t.Fatal("数字后无空格行注释不应影响指纹")
	}
	if gormSQLFingerprint("SELECT 1/*c*/FROM t") != gormSQLFingerprint("SELECT 1 FROM t") {
		t.Fatal("数字后无空格块注释不应影响指纹")
	}
	if gormSQLFingerprint("SELECT * FROM t WHERE x = .5") != gormSQLFingerprint("SELECT * FROM t WHERE x = 0.5") {
		t.Fatal("省略前导零的小数应与 0.x 同指纹")
	}
	if fp1 == gormSQLFingerprint("SELECT * FROM orders WHERE id = 1 AND name = 'alice'") {
		t.Fatal("不同表 SQL 不应得到相同指纹")
	}
	if op := gormSQLOperation("WITH cte AS (SELECT 1) UPDATE users SET name = ?"); op != "update" {
		t.Fatalf("WITH CTE 应识别顶层操作: %q", op)
	}
	if op := gormSQLOperation("/*c*/SELECT 1"); op != "select" {
		t.Fatalf("无空格注释开头应识别操作: %q", op)
	}
}

func TestGormLogModeOverridesSetLevel(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{Level: "info", Format: "json", ServiceName: "svc", Environment: "test", Spec: true, Output: &buf})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	g := NewGormZapLoggerWithConfig(l, GormLoggerConfig{Structured: true, DBSystem: "sqlite"})
	g.LogMode(glogger.Error)
	l.SetLevel(zapcore.InfoLevel)
	g.Trace(context.Background(), time.Now().Add(-time.Second),
		func() (string, int64) { return "SELECT 1", 0 }, nil)
	if buf.Len() != 0 {
		t.Fatalf("LogMode 显式设置 Error 后不应被 SetLevel(Info) 改变: %q", buf.String())
	}
}

func TestGormConcurrentLogMode(t *testing.T) {
	l, err := New(LoggerConfig{Level: "info", Format: "json", ServiceName: "svc", Environment: "test", Spec: true, Output: io.Discard})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	g := NewGormZapLoggerWithConfig(l, GormLoggerConfig{Structured: true, DBSystem: "sqlite"})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			g.LogMode(glogger.Warn)
		}()
		go func() {
			defer wg.Done()
			g.Trace(context.Background(), time.Now(), func() (string, int64) { return "SELECT 1", 1 }, nil)
		}()
	}
	wg.Wait()
}

func TestGormStructuredSemantics(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{
		Level:       "error",
		Format:      "json",
		ServiceName: "svc",
		Environment: "test",
		Spec:        true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	g := NewGormZapLoggerWithConfig(l, GormLoggerConfig{
		Structured: true,
		DBSystem:   "sqlite",
		ErrorCode:  "E_DB",
		ErrorKind:  "system_error",
	})
	g.Trace(context.Background(), time.Now(),
		func() (string, int64) { return "SELECT 1", 1 }, errors.New("query failed"))
	l.SetLevel(zapcore.InfoLevel)
	g.Trace(context.Background(), time.Now().Add(-time.Second),
		func() (string, int64) { return "SELECT * FROM t WHERE id = 1", 0 }, nil)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("期望 2 条日志，实际 %d: %q", len(lines), buf.String())
	}
	errPayload := parseOnlyJSONLine(t, lines[0])
	if errPayload["error_code"] != "E_DB" || errPayload["error_kind"] != "system_error" ||
		errPayload["error_message"] != "query failed" {
		t.Fatalf("结构化错误字段异常: %+v", errPayload)
	}
	slowPayload := parseOnlyJSONLine(t, lines[1])
	if slowPayload["level"] != "warn" || slowPayload["message"] != "database slow query" {
		t.Fatalf("SetLevel 后动态级别/慢查询输出异常: %+v", slowPayload)
	}
	slowAttrs := slowPayload["attributes"].(map[string]any)
	if _, exists := slowAttrs["db.rows_affected"]; !exists {
		t.Fatalf("rows=0 应输出 db.rows_affected: %+v", slowAttrs)
	}
	if strings.Contains(buf.String(), "SELECT * FROM t WHERE id = 1") {
		t.Fatal("结构化模式不应输出原始 SQL")
	}
}

func TestGormStructuredSlowQueryConfig(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{
		Level:       "info",
		Format:      "json",
		ServiceName: "svc",
		Environment: "test",
		Spec:        true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	slowLogger := l.With(
		String("event_name", "app.database.slowquery.completed"),
		String("stage", "slow_query"),
		String("outcome", "degraded"),
	)
	g := NewGormZapLoggerWithConfig(slowLogger, GormLoggerConfig{
		Structured:       true,
		DBSystem:         "sqlite",
		SlowThreshold:    time.Second,
		LogLevel:         glogger.Warn,
		SuppressErrorLog: true,
		TraceOnly:        true,
	})
	g.Trace(context.Background(), time.Now(), func() (string, int64) { return "SELECT 1", 0 }, errors.New("boom"))
	g.Trace(context.Background(), time.Now().Add(-500*time.Millisecond), func() (string, int64) { return "SELECT 1", 1 }, nil)
	g.Info(context.Background(), "generic info")
	g.Warn(context.Background(), "generic warn")
	g.Error(context.Background(), "generic error")
	if buf.Len() != 0 {
		t.Fatalf("错误/未超阈值/通用方法不应输出日志: %q", buf.String())
	}

	g.Trace(context.Background(), time.Now().Add(-2*time.Second),
		func() (string, int64) { return "SELECT * FROM users WHERE id = 1", -1 }, nil)
	payload := parseOnlyJSONLine(t, buf.String())
	if payload["level"] != "warn" || payload["message"] != "database slow query" ||
		payload["event_name"] != "app.database.slowquery.completed" {
		t.Fatalf("慢查询 payload 异常: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("attributes 类型异常: %T", payload["attributes"])
	}
	if attrs["db.system"] != "sqlite" || attrs["db.operation"] != "select" ||
		attrs["stage"] != "slow_query" || attrs["outcome"] != "degraded" {
		t.Fatalf("慢查询字段异常: %+v", attrs)
	}
	if _, exists := attrs["db.rows_affected"]; exists {
		t.Fatalf("rows=-1 时不应输出 db.rows_affected: %+v", attrs)
	}
	if strings.Contains(buf.String(), "SELECT * FROM users") {
		t.Fatal("结构化模式不应输出原始 SQL")
	}
}

func TestStringLevelAPIs(t *testing.T) {
	l, err := New(LoggerConfig{
		Level:       "info",
		Format:      "json",
		ServiceName: "svc",
		Environment: "test",
		Spec:        true,
		Output:      io.Discard,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if l.EnabledString("debug") {
		t.Fatal("初始 info 不应启用 debug")
	}
	if !l.EnabledString("INFO") {
		t.Fatal("初始 info 应启用 info")
	}
	if err := l.SetLevelString("DEBUG"); err != nil {
		t.Fatalf("SetLevelString(DEBUG) error = %v", err)
	}
	if !l.EnabledString("debug") {
		t.Fatal("SetLevelString(DEBUG) 后应启用 debug")
	}
	if err := l.SetLevelString("warn"); err != nil {
		t.Fatalf("SetLevelString(warn) error = %v", err)
	}
	if l.EnabledString("info") || !l.EnabledString("warning") {
		t.Fatal("SetLevelString(warn) 后应仅启用 warn 及以上级别")
	}
	if err := l.SetLevelString("bogus"); err == nil {
		t.Fatal("SetLevelString(bogus) 应返回错误")
	}
	if l.EnabledString("bogus") {
		t.Fatal("EnabledString(bogus) 应返回 false")
	}
	if l.EnabledString("debug") {
		t.Fatal("非法级别不应修改当前级别")
	}
}

func TestGormStructuredOmitsUnknownRows(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{Level: "info", Format: "json", ServiceName: "svc", Environment: "test", Spec: true, Output: &buf})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	g := NewGormZapLoggerWithConfig(l, GormLoggerConfig{Structured: true, DBSystem: "sqlite"})
	g.Trace(context.Background(), time.Now().Add(-time.Second),
		func() (string, int64) { return "SELECT 1", -1 }, nil)
	payload := parseOnlyJSONLine(t, buf.String())
	attrs := payload["attributes"].(map[string]any)
	if _, exists := attrs["db.rows_affected"]; exists {
		t.Fatalf("rows=-1 时不应输出 db.rows_affected: %+v", attrs)
	}
}

func TestBuildFallbackPreservesConfig(t *testing.T) {
	defer resetForTest()
	var buf bytes.Buffer
	BuildLoggerWithConfig(LoggerConfig{
		Level:       "bogus",
		Format:      "json",
		ServiceName: "svc",
		Environment: "env",
		Spec:        true,
		Output:      &buf,
	})
	payload := parseOnlyJSONLine(t, buf.String())
	if payload["level"] != "info" || payload["service_name"] != "svc" || payload["environment"] != "env" {
		t.Fatalf("fallback 未保留配置或未降级为 info: %+v", payload)
	}
}

func TestWithContextWithoutFieldsReturnsSame(t *testing.T) {
	l, err := New(LoggerConfig{
		Level:  "info",
		Output: &bytes.Buffer{},
		ContextFields: func(context.Context) []Field {
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if got := l.WithContext(context.Background()); got != l {
		t.Fatal("ContextFields 返回空时应返回原 Logger")
	}
}

func TestGetJsonSpecCompatible(t *testing.T) {
	l, err := New(LoggerConfig{
		Level:       "info",
		Format:      "json",
		ServiceName: "svc",
		Environment: "test",
		Spec:        true,
		Output:      &bytes.Buffer{},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	raw, err := l.GetJson(String("k", "v"))
	if err != nil {
		t.Fatalf("GetJson() error = %v", err)
	}
	payload := parseOnlyJSONLine(t, raw)
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok || attrs["k"] != "v" {
		t.Fatalf("GetJson 输出异常: %+v", payload)
	}
	if payload["timestamp"] != "0001-01-01T00:00:00.000Z" || payload["level"] != "info" || payload["message"] != "" {
		t.Fatalf("GetJson 零值 Entry 行为变化: %+v", payload)
	}

	raw, err = l.With(String("bound", "b")).GetJson(String("k", "v"))
	if err != nil {
		t.Fatalf("GetJson(child) error = %v", err)
	}
	payload = parseOnlyJSONLine(t, raw)
	attrs, ok = payload["attributes"].(map[string]any)
	if !ok || attrs["bound"] != "b" || attrs["k"] != "v" {
		t.Fatalf("GetJson 未包含 With 绑定字段: %+v", payload)
	}
}

func TestReservedIDOmissionAndSampled(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{Level: "info", Format: "json", ServiceName: "svc", Environment: "test", Spec: true, Output: &buf})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	l.InfoMsg("sampled test",
		String("trace_id", ""),
		String("request_id", "  "),
		Any("span_id", nil),
		Sampled(true),
		String("k", "v"),
	)
	payload := parseOnlyJSONLine(t, buf.String())
	if payload["sampled"] != true {
		t.Fatalf("sampled 应提升到顶层: %+v", payload)
	}
	for _, key := range []string{"trace_id", "request_id", "span_id"} {
		if _, exists := payload[key]; exists {
			t.Fatalf("空/空的 ID 字段 %s 应省略: %+v", key, payload)
		}
	}
	attrs := payload["attributes"].(map[string]any)
	if attrs["k"] != "v" {
		t.Fatalf("attributes 异常: %+v", attrs)
	}

	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{Level: "info", Format: "console", ServiceName: "svc", Environment: "test", Spec: true})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.InfoMsg("sampled console", String("trace_id", ""), Any("span_id", nil), Sampled(true))
	})
	line := findSpecConsoleLine(out, "sampled console")
	if !strings.Contains(line, "sampled=true") {
		t.Fatalf("console 缺少 sampled=true: %q", line)
	}
	if strings.Contains(line, "trace_id=") || strings.Contains(line, "span_id=") {
		t.Fatalf("console 应省略空 ID 字段: %q", line)
	}
}

func TestFieldTransformProtectsMustFields(t *testing.T) {
	enc := newSpecEncoder(specEncoderConfig{
		isJSON:      true,
		serviceName: "svc",
		environment: "test",
		fieldTransform: func(key string, value any) (any, bool) {
			if key == "error_code" {
				return nil, true
			}
			return nil, false
		},
	})
	buf, err := enc.EncodeEntry(zapcore.Entry{Time: time.Now(), Level: zapcore.ErrorLevel, Message: "boom"}, []zapcore.Field{
		String("service_name", "custom"),
		String("trace_id", "t1"),
		Sampled(true),
		String("error_code", "E1"),
		String("error_kind", "system_error"),
		String("error_message", "msg"),
		String("secret", "drop"),
	})
	if err != nil {
		t.Fatalf("EncodeEntry() error = %v", err)
	}
	payload := parseOnlyJSONLine(t, buf.String())
	if payload["service_name"] != "custom" || payload["trace_id"] != "t1" || payload["sampled"] != true ||
		payload["error_code"] != "E1" || payload["error_kind"] != "system_error" || payload["error_message"] != "msg" {
		t.Fatalf("受保护保留字段不应被丢弃或置空: %+v", payload)
	}
	attrs := payload["attributes"].(map[string]any)
	if _, exists := attrs["secret"]; exists {
		t.Fatalf("非保留字段应被丢弃: %+v", attrs)
	}
}

func TestWarnMsgMethods(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{Level: "warn", Format: "json", ServiceName: "svc", Environment: "test", Spec: true, Output: &buf})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	l.WarnMsg("warn-msg", String("k", "v"))
	l.WarningMsg("warning-msg", Int("n", 1))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("期望 2 行日志，实际 %d", len(lines))
	}
	p1 := parseOnlyJSONLine(t, lines[0])
	if p1["level"] != "warn" || p1["message"] != "warn-msg" {
		t.Fatalf("WarnMsg 输出异常: %+v", p1)
	}
	p2 := parseOnlyJSONLine(t, lines[1])
	if p2["level"] != "warn" || p2["message"] != "warning-msg" {
		t.Fatalf("WarningMsg 输出异常: %+v", p2)
	}
}

func TestErrorMessageNilAndRaw(t *testing.T) {
	var buf bytes.Buffer
	l, err := New(LoggerConfig{Level: "error", Format: "json", ServiceName: "svc", Environment: "test", Spec: true, Output: &buf})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	l.ErrorMsg("nil-error", ErrorMessage(nil))
	l.ErrorMsg("raw-error", ErrorMessage(errors.New("raw /path token")))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("期望 2 行日志，实际 %d", len(lines))
	}
	nilPayload := parseOnlyJSONLine(t, lines[0])
	if _, exists := nilPayload["error_message"]; exists {
		t.Fatalf("ErrorMessage(nil) 不应输出 error_message: %+v", nilPayload)
	}
	rawPayload := parseOnlyJSONLine(t, lines[1])
	if rawPayload["error_message"] != "raw /path token" {
		t.Fatalf("ErrorMessage 应原样输出错误文本: %+v", rawPayload)
	}
}

func TestLoggerLogMethod(t *testing.T) {
	out := captureSpecOutput(t, func() {
		l, err := New(LoggerConfig{
			Level:       "warn",
			Format:      "json",
			ServiceName: "svc",
			Environment: "test",
			Spec:        true,
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		l.Log(zapcore.WarnLevel, "warn literal %s", String("k", "v"))
	})
	payload := parseOnlyJSONLine(t, out)
	if payload["level"] != "warn" || payload["message"] != "warn literal %s" {
		t.Fatalf("payload 异常: %+v", payload)
	}
	attrs, ok := payload["attributes"].(map[string]any)
	if !ok || attrs["k"] != "v" {
		t.Fatalf("attributes 异常: %+v", payload["attributes"])
	}
}
