package flog

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SmartiGO/filo/flog/color"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	_levelToColor = map[zapcore.Level]color.Color{
		zapcore.DebugLevel:  color.Magenta,
		zapcore.InfoLevel:   color.Blue,
		zapcore.WarnLevel:   color.Yellow,
		zapcore.ErrorLevel:  color.Red,
		zapcore.DPanicLevel: color.Red,
		zapcore.PanicLevel:  color.Red,
		zapcore.FatalLevel:  color.Red,
	}
	_unknownLevelColor = color.Red

	_levelToLowercaseColorString = make(map[zapcore.Level]string, len(_levelToColor))
	_levelToCapitalColorString   = make(map[zapcore.Level]string, len(_levelToColor))
)

func init() {
	for level, color := range _levelToColor {
		_levelToLowercaseColorString[level] = color.Add(level.String())
		_levelToCapitalColorString[level] = color.Add(level.CapitalString())
	}
}

// loggerHolder 承载一次构建产出的全局 logger 与包级 wrapper。
// 两个指针放在同一 holder 里发布，读方要么看到旧的一整套，要么看到新的一整套。
type loggerHolder struct {
	logger        *Logger
	packageLogger *Logger
}

var (
	current atomic.Pointer[loggerHolder]
	initMu  sync.Mutex
)

// Logger 日志
type Logger struct {
	zapLogger     *zap.Logger
	msgLogger     *zap.Logger
	isJson        bool
	encoder       zapcore.Encoder
	atomicLevel   *zap.AtomicLevel
	format        string
	contextFields func(context.Context) []Field
	boundFields   []Field
}

// WithSkip 返回一个新的 Logger 实例，该实例会跳过指定数量的调用栈帧
func (l *Logger) WithSkip(skip int) *Logger {
	newLogger := *l
	newLogger.zapLogger = l.zapLogger.WithOptions(zap.AddCallerSkip(skip))
	if l.msgLogger != nil {
		newLogger.msgLogger = l.msgLogger.WithOptions(zap.AddCallerSkip(skip))
	}
	return &newLogger
}

func (ll *Logger) withLegacyCallerSkip(skip int) *Logger {
	if ll == nil {
		return nil
	}
	clone := *ll
	clone.zapLogger = ll.zapLogger.WithOptions(zap.AddCallerSkip(skip))
	return &clone
}

func (ll *Logger) cloneWithFields(fields ...Field) *Logger {
	if ll == nil {
		return nil
	}
	clone := *ll
	clone.zapLogger = ll.zapLogger.With(fields...)
	if ll.msgLogger != nil {
		clone.msgLogger = ll.msgLogger.With(fields...)
	} else {
		clone.msgLogger = clone.zapLogger
	}
	if len(fields) > 0 {
		clone.boundFields = append(append([]Field(nil), ll.boundFields...), fields...)
	}
	return &clone
}

// Field 是结构化日志字段类型，与 zap.Field 兼容。
type Field = zapcore.Field

// FieldTransformer 在规范模式输出前改写、脱敏或丢弃字段（含保留字段）；keep=false 表示丢弃该字段。
// 必须保留字段 service_name/environment/event_name/error_code/error_kind/error_message/
// trace_id/request_id/span_id/sampled 不可丢弃或置 null（keep=false 或 nil 被忽略并保留原值）；
// 仅 stacktrace 保留字段允许丢弃。如需脱敏请返回替换值并 keep=true。
type FieldTransformer func(key string, value any) (newValue any, keep bool)

// String 构造字符串字段。
func String(k, v string) Field { return zap.String(k, v) }

// Int 构造整数字段。
func Int(k string, v int) Field { return zap.Int(k, v) }

// Int64 构造 64 位整数字段。
func Int64(k string, v int64) Field { return zap.Int64(k, v) }

// Bool 构造布尔字段。
func Bool(k string, v bool) Field { return zap.Bool(k, v) }

// Err 构造错误字段（兼容 zap 语义，key 为 "error"，会落入 attributes.error）。
func Err(err error) Field { return zap.Error(err) }

// ErrorMessage 构造规范保留字段 error_message；err 为 nil 时返回跳过字段。
// 注意：不会自动脱敏，err.Error() 可能包含路径/URL/Token，调用方须自行脱敏或配合 Spec=true + FieldTransform。
func ErrorMessage(err error) Field {
	if err == nil {
		return zap.Skip()
	}
	return String("error_message", err.Error())
}

// Any 构造任意类型字段。
func Any(k string, v any) Field { return zap.Any(k, v) }

// Uint32 构造 32 位无符号整数字段。
func Uint32(k string, v uint32) Field { return zap.Uint32(k, v) }

// Duration 构造时长字段（规范模式下是否输出数值毫秒受 DurationAsMillis 控制）。
func Duration(k string, v time.Duration) Field { return zap.Duration(k, v) }

// Float64 构造 64 位浮点字段。
func Float64(k string, v float64) Field { return zap.Float64(k, v) }

// Sampled 构造规范保留字段 sampled（采样日志标记）。
func Sampled(v bool) Field { return zap.Bool("sampled", v) }

// LoggerConfig 是 BuildLoggerWithConfig / New 的日志器配置。
//
// Spec=true 时启用团队日志规范输出：JSON 使用 timestamp/message/level/service_name/event_name/attributes，
// 终端使用 timestamp LEVEL [caller] message key=value；Spec=false 时保持旧 BuildLogger 行为。
//
// 注意：Spec 模式下位置参数（如 Info("x %s", v) 中的 v）只用于格式化 message，
// 不会像旧 JSON 模式那样展开为 arg1/arg2 属性；结构化字段请使用 WithAttributes 或 With。
type LoggerConfig struct {
	Level            string                            // 日志级别：error / warn / warning / info / debug（大小写不敏感）
	Format           string                            // 输出格式：console（默认）/ json
	ServiceName      string                            // 规范字段 service_name；Spec 模式下为空时回退 unknown
	Environment      string                            // 规范字段 environment；为空时回退 unknown（规范输出恒存在）
	Spec             bool                              // 是否启用团队日志规范输出布局
	FieldTransform   FieldTransformer                  // 规范模式字段变换 hook（仅 Spec=true 生效）
	ContextFields    func(ctx context.Context) []Field // WithContext 使用的上下文字段提取 hook
	DurationAsMillis bool                              // 规范模式下 time.Duration 字段输出数值毫秒（默认 false 保持时长字符串兼容）
	StacktraceLevel  string                            // 开启堆栈的最低级别（error/warn/info/debug）；空值不附加堆栈
	Output           io.Writer                         // 输出目标；nil 时默认 os.Stdout
}

// parseLogLevel 将级别词表归一为 zapcore.Level（大小写不敏感，warn/warning 兼容）。
func parseLogLevel(level string) zapcore.Level {
	parsed, _ := parseLogLevelStrict(level)
	return parsed
}

func parseLogLevelStrict(level string) (zapcore.Level, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error":
		return zapcore.ErrorLevel, nil
	case "warn", "warning":
		return zapcore.WarnLevel, nil
	case "debug":
		return zapcore.DebugLevel, nil
	case "info", "":
		return zapcore.InfoLevel, nil
	default:
		return zapcore.InfoLevel, fmt.Errorf("flog: unknown log level %q", level)
	}
}

// BuildLogger 构建 logger，支持根据环境切换日志格式（保持旧行为，规范输出请用 BuildLoggerWithConfig）。
func BuildLogger(level string, logFormat string) {
	BuildLoggerWithConfig(LoggerConfig{Level: level, Format: logFormat})
}

// New 按配置构建独立的 Logger 实例，不写入全局 logger。
func New(cfg LoggerConfig) (*Logger, error) {
	zapLevel, err := parseLogLevelStrict(cfg.Level)
	if err != nil {
		return nil, err
	}
	useJSON := strings.EqualFold(strings.TrimSpace(cfg.Format), "json")

	// 自定义时间输出格式
	customTimeEncoder := func(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
		enc.AppendString("[" + t.Format("2006/01/02 - 15:04:05") + "]")
	}
	// 自定义彩色日志级别显示
	customLevelEncoder := func(level zapcore.Level, enc zapcore.PrimitiveArrayEncoder) {
		s, ok := _levelToCapitalColorString[level]
		if !ok {
			s = _unknownLevelColor.Add(level.CapitalString())
		}
		enc.AppendString("[" + s + "]")
	}

	// 自定义文件：行号输出项
	customCallerEncoder := func(caller zapcore.EntryCaller, enc zapcore.PrimitiveArrayEncoder) {
		//enc.AppendString("[" + l.traceId + "]")
		enc.AppendString("[" + caller.TrimmedPath() + "]")
	}

	// 根据配置决定日志格式
	var encoder zapcore.Encoder
	var format string
	var isJSON bool

	switch {
	case cfg.Spec:
		serviceName := strings.TrimSpace(cfg.ServiceName)
		if serviceName == "" {
			serviceName = "unknown"
		}
		encoder = newSpecEncoder(specEncoderConfig{
			isJSON:           useJSON,
			serviceName:      serviceName,
			environment:      strings.TrimSpace(cfg.Environment),
			fieldTransform:   cfg.FieldTransform,
			durationAsMillis: cfg.DurationAsMillis,
		})
		if useJSON {
			format = "spec-json"
		} else {
			format = "spec-console"
		}
		isJSON = false
	case useJSON:
		// 使用 JSON 格式
		encoderConfig := zapcore.EncoderConfig{
			TimeKey:     "time",
			LevelKey:    "level",
			MessageKey:  "msg",
			CallerKey:   "caller",
			EncodeLevel: zapcore.LowercaseLevelEncoder, // 小写日志级别
			//EncodeTime:   zapcore.ISO8601TimeEncoder,    // ISO8601 时间格式
			EncodeTime:   customTimeEncoder,
			EncodeCaller: zapcore.ShortCallerEncoder, // 调用者信息
		}
		encoder = zapcore.NewJSONEncoder(encoderConfig)
		format = "json"
		isJSON = true
	default:
		// 开发环境使用行日志格式
		encoderConfig := zapcore.EncoderConfig{
			TimeKey:       "time",
			LevelKey:      "level",
			MessageKey:    "msg",
			CallerKey:     "caller",
			StacktraceKey: "stacktrace",
			LineEnding:    zapcore.DefaultLineEnding,
			EncodeLevel:   customLevelEncoder,  // 自定义彩色日志级别
			EncodeTime:    customTimeEncoder,   // 自定义时间格式
			EncodeCaller:  customCallerEncoder, // 自定义调用者信息
		}
		encoder = zapcore.NewConsoleEncoder(encoderConfig)
		format = "console"
		isJSON = false
	}

	// 创建日志核心组件
	atomicLevel := zap.NewAtomicLevelAt(zapLevel)
	output := cfg.Output
	if output == nil {
		output = os.Stdout
	}
	core := zapcore.NewCore(
		encoder,                 // 根据环境选择的日志编码器
		zapcore.AddSync(output), // 输出到配置的 Writer（默认标准输出）
		atomicLevel,             // 动态日志级别
	)

	//日志文件写入 https://cloud.tencent.com/developer/article/1811437
	//opts := []zapcore.WriteSyncer{
	//	zapcore.AddSync(&lumberjack.Logger{
	//		Filename:  filepath.Join(l.logDir, l.logFileName), // ⽇志⽂件路径
	//		MaxSize:   l.logMaxSize,                           // 单位为MB,默认为512MB
	//		MaxAge:    l.logMaxAge,                            // 文件最多保存多少天
	//		LocalTime: l.localTime,                            // 采用本地时间
	//		Compress:  l.logCompress,                          // 是否压缩日志
	//	}),
	//}
	//if l.stdout {
	//	opts = append(opts, zapcore.AddSync(os.Stdout))
	//}
	//
	//syncWriter := zapcore.NewMultiWriteSyncer(opts...)

	// 创建 zap Logger
	zapOpts := []zap.Option{zap.AddCaller(), zap.AddCallerSkip(1)} // 调整了统一跳过的栈深
	if level := strings.TrimSpace(cfg.StacktraceLevel); level != "" {
		stackLevel, parseErr := parseLogLevelStrict(level)
		if parseErr != nil {
			return nil, fmt.Errorf("flog: invalid stacktrace level: %w", parseErr)
		}
		zapOpts = append(zapOpts, zap.AddStacktrace(stackLevel))
	}
	zapLogger := zap.New(core, zapOpts...)

	// 保存到自定义 Logger
	l := &Logger{
		zapLogger:     zapLogger,
		msgLogger:     zapLogger,
		isJson:        isJSON,
		encoder:       encoder.Clone(),
		atomicLevel:   &atomicLevel,
		format:        format,
		contextFields: cfg.ContextFields,
	}
	return l, nil
}

// BuildLoggerWithConfig 按配置构建全局 logger。
func BuildLoggerWithConfig(cfg LoggerConfig) {
	l, err := New(cfg)
	if err != nil {
		fallback := cfg
		fallback.Level = "info"
		fallback.StacktraceLevel = ""
		l, _ = New(fallback)
	}
	if l == nil {
		l, _ = New(LoggerConfig{Level: "info"})
	}

	// packageLogger 仅在旧式 Logger.Info 等方法上多跳过一层包级函数帧；
	// msgLogger 保持归一后的 skip，供纯消息方法直接链式调用时定位真实调用方。
	current.Store(&loggerHolder{logger: l, packageLogger: l.withLegacyCallerSkip(1)})

	// 打印当前日志配置
	l.Info("Logger initialized: level=%s, format=%s\n", l.currentLevel().String(), l.format)
}

// WithEvent 返回绑定 event_name 的日志器副本（规范模式下写入顶层 event_name）。
//
// Deprecated: 新代码优先使用 With(String("event_name", eventName)) 或结构化事件字段。
func (ll *Logger) WithEvent(eventName string) *Logger {
	return ll.cloneWithFields(String("event_name", strings.TrimSpace(eventName)))
}

// WithAttributes 返回绑定一组扁平 attributes 的日志器副本，按 key 排序保证输出稳定。
//
// Deprecated: 新代码优先使用 With 与类型化 Field 构造器。
func (ll *Logger) WithAttributes(attrs map[string]any) *Logger {
	if ll == nil || len(attrs) == 0 {
		return ll
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fields := make([]Field, 0, len(keys))
	for _, k := range keys {
		fields = append(fields, Any(k, attrs[k]))
	}
	return ll.cloneWithFields(fields...)
}

// WithEvent 绑定 event_name 的包级便捷函数。
//
// Deprecated: 新代码优先使用 With(String("event_name", eventName))。
func WithEvent(eventName string) *Logger {
	return Log().WithEvent(eventName)
}

// WithAttributes 绑定扁平 attributes 的包级便捷函数。
//
// Deprecated: 新代码优先使用 With 与类型化 Field 构造器。
func WithAttributes(attrs map[string]any) *Logger {
	return Log().WithAttributes(attrs)
}

// With 返回附加结构化字段的 Logger 副本。
func (ll *Logger) With(fields ...Field) *Logger {
	if ll == nil || len(fields) == 0 {
		return ll
	}
	return ll.cloneWithFields(fields...)
}

// WithContext 通过 ContextFields hook 从 ctx 提取字段并附加到 Logger 副本。
func (ll *Logger) WithContext(ctx context.Context) *Logger {
	if ll == nil || ll.contextFields == nil || ctx == nil {
		return ll
	}
	fields := ll.contextFields(ctx)
	if len(fields) == 0 {
		return ll
	}
	return ll.With(fields...)
}

// Enabled 报告指定级别是否启用。
func (ll *Logger) Enabled(level zapcore.Level) bool {
	if ll == nil || ll.zapLogger == nil || ll.zapLogger.Core() == nil {
		return false
	}
	return ll.zapLogger.Core().Enabled(level)
}

// EnabledString 按级别名称报告是否启用（大小写不敏感，未知级别返回 false）。
// 供不直接依赖 zapcore 的上层门面使用。
func (ll *Logger) EnabledString(level string) bool {
	parsed, err := parseLogLevelStrict(level)
	if err != nil {
		return false
	}
	return ll.Enabled(parsed)
}

// SetLevel 动态调整日志级别。
func (ll *Logger) SetLevel(level zapcore.Level) {
	if ll == nil || ll.atomicLevel == nil {
		return
	}
	ll.atomicLevel.SetLevel(level)
}

// SetLevelString 按级别名称动态调整日志级别（大小写不敏感，支持 debug/info/warn/warning/error）。
// 供不直接依赖 zapcore 的上层门面使用；未知级别返回错误且不修改当前级别。
func (ll *Logger) SetLevelString(level string) error {
	parsed, err := parseLogLevelStrict(level)
	if err != nil {
		return err
	}
	ll.SetLevel(parsed)
	return nil
}

// Named 返回带 component 字段的 Logger 副本（写入 attributes.component）。
func (ll *Logger) Named(component string) *Logger {
	component = strings.TrimSpace(component)
	if ll == nil || component == "" {
		return ll
	}
	return ll.With(String("component", component))
}

func (ll *Logger) emitLogger() *zap.Logger {
	if ll == nil {
		return nil
	}
	if ll.msgLogger != nil {
		return ll.msgLogger
	}
	return ll.zapLogger
}

// InfoMsg 输出不带 printf 格式化的 INFO 日志。
func (ll *Logger) InfoMsg(msg string, fields ...Field) {
	if z := ll.emitLogger(); z != nil {
		z.Info(msg, fields...)
	}
}

// WarnMsg 输出不带 printf 格式化的 WARN 日志。
func (ll *Logger) WarnMsg(msg string, fields ...Field) {
	if z := ll.emitLogger(); z != nil {
		z.Warn(msg, fields...)
	}
}

// WarningMsg 是 WarnMsg 的别名。
func (ll *Logger) WarningMsg(msg string, fields ...Field) {
	ll.WarnMsg(msg, fields...)
}

// ErrorMsg 输出不带 printf 格式化的 ERROR 日志。
func (ll *Logger) ErrorMsg(msg string, fields ...Field) {
	if z := ll.emitLogger(); z != nil {
		z.Error(msg, fields...)
	}
}

// DebugMsg 输出不带 printf 格式化的 DEBUG 日志。
func (ll *Logger) DebugMsg(msg string, fields ...Field) {
	if z := ll.emitLogger(); z != nil {
		z.Debug(msg, fields...)
	}
}

// Log 输出指定级别的纯消息日志与结构化字段。
func (ll *Logger) Log(level zapcore.Level, msg string, fields ...Field) {
	if z := ll.emitLogger(); z != nil {
		z.Log(level, msg, fields...)
	}
}

// Log 返回日志对象
func Log() *Logger {
	if h := current.Load(); h != nil {
		return h.logger
	}
	initMu.Lock()
	defer initMu.Unlock()
	if h := current.Load(); h != nil {
		return h.logger
	}
	BuildLogger("debug", "") // 默认初始化为 debug 级别
	return current.Load().logger
}

func (ll *Logger) currentLevel() zapcore.Level {
	if ll != nil && ll.atomicLevel != nil {
		return ll.atomicLevel.Level()
	}
	return zapcore.InfoLevel
}

// IsDebug 报告当前配置级别是否精确等于 Debug；保持旧行为兼容。
//
// Deprecated: 判断级别是否启用请使用 Enabled(zapcore.DebugLevel)。
func (ll *Logger) IsDebug() bool {
	return ll.currentLevel() == zapcore.DebugLevel
}

func IsDebug() bool {
	return Log().IsDebug()
}

// IsInfo 报告当前配置级别是否精确等于 Info；保持旧行为兼容。
//
// Deprecated: 判断级别是否启用请使用 Enabled(zapcore.InfoLevel)。
func (ll *Logger) IsInfo() bool {
	return ll.currentLevel() == zapcore.InfoLevel
}

func IsInfo() bool {
	return Log().IsInfo()
}

// IsWarn 报告当前配置级别是否精确等于 Warn；保持旧行为兼容。
//
// Deprecated: 判断级别是否启用请使用 Enabled(zapcore.WarnLevel)。
func (ll *Logger) IsWarn() bool {
	return ll.currentLevel() == zapcore.WarnLevel
}

func IsWarn() bool {
	return Log().IsWarn()
}

// IsError 报告当前配置级别是否精确等于 Error；保持旧行为兼容。
//
// Deprecated: 判断级别是否启用请使用 Enabled(zapcore.ErrorLevel)。
func (ll *Logger) IsError() bool {
	return ll.currentLevel() == zapcore.ErrorLevel
}

func IsError() bool {
	return Log().IsError()
}

// getWrapperLogger 获取用于包级别函数的 Logger
func getWrapperLogger() *Logger {
	if h := current.Load(); h != nil && h.packageLogger != nil {
		return h.packageLogger
	}
	Log() // 触发初始化
	return current.Load().packageLogger
}

// ZapLog 返回Zap日志对象
func ZapLog() *zap.Logger {
	return Log().zapLogger
}

// 简化的包级别日志函数，直接调用全局 logger 实例

// Infof 信息日志 - 简化调用方式
func Infof(format string, v ...interface{}) {
	getWrapperLogger().Info(format, v...)
}

// Errorf 错误日志 - 简化调用方式
func Errorf(format string, v ...interface{}) {
	getWrapperLogger().Error(format, v...)
}

// Warnf 警告日志 - 简化调用方式
func Warnf(format string, v ...interface{}) {
	getWrapperLogger().Warning(format, v...)
}

// Debugf 调试日志 - 简化调用方式
func Debugf(format string, v ...interface{}) {
	getWrapperLogger().Debug(format, v...)
}

// Panicf 恐慌日志 - 简化调用方式
func Panicf(format string, v ...interface{}) {
	getWrapperLogger().Panic(format, v...)
}

// Info 信息日志 - 简化调用方式（不带格式化）
func Info(msg string) {
	getWrapperLogger().Info("%s", msg)
}

// Error 错误日志 - 简化调用方式（不带格式化）
func Error(msg string) {
	getWrapperLogger().Error("%s", msg)
}

// Warn 警告日志 - 简化调用方式（不带格式化）
func Warn(msg string) {
	getWrapperLogger().Warning("%s", msg)
}

// Debug 调试日志 - 简化调用方式（不带格式化）
func Debug(msg string) {
	getWrapperLogger().Debug("%s", msg)
}

// Panic 恐慌日志 - 简化调用方式（不带格式化）
func Panic(msg string) {
	getWrapperLogger().Panic("%s", msg)
}

// Info 信息日志
func (ll *Logger) Info(format string, v ...interface{}) {
	// 检查是否是结构化字段
	if len(v) == 1 {
		// 如果是 []zap.Field 类型，直接展开
		if fields, ok := v[0].([]zap.Field); ok {
			ll.zapLogger.Info(format, fields...)
			return
		}
	}

	msg := fmt.Sprintf(format, v...)
	if ll.isJson {
		// 生产环境，结构化 JSON 输出
		ll.zapLogger.Info(msg, ll.fieldsFromArgs(v)...)
	} else {
		// 开发环境，简单的行日志输出
		ll.zapLogger.Info(msg)
	}
}

// Error 错误日志
func (ll *Logger) Error(format string, v ...interface{}) {
	// 检查是否是结构化字段
	if len(v) == 1 {
		// 如果是 []zap.Field 类型，直接展开
		if fields, ok := v[0].([]zap.Field); ok {
			ll.zapLogger.Error(format, fields...)
			return
		}
	}

	msg := fmt.Sprintf(format, v...)
	if ll.isJson {
		// 生产环境，结构化 JSON 输出
		ll.zapLogger.Error(msg, ll.fieldsFromArgs(v)...)
	} else {
		// 开发环境，简单的行日志输出
		ll.zapLogger.Error(msg)
	}
}

// Warning 警告日志
func (ll *Logger) Warning(format string, v ...interface{}) {
	// 检查是否是结构化字段
	if len(v) == 1 {
		// 如果是 []zap.Field 类型，直接展开
		if fields, ok := v[0].([]zap.Field); ok {
			ll.zapLogger.Warn(format, fields...)
			return
		}
	}

	msg := fmt.Sprintf(format, v...)
	if ll.isJson {
		// 生产环境，结构化 JSON 输出
		ll.zapLogger.Warn(msg, ll.fieldsFromArgs(v)...)
	} else {
		// 开发环境，简单的行日志输出
		ll.zapLogger.Warn(msg)
	}
}

// Debug 调试日志
func (ll *Logger) Debug(format string, v ...interface{}) {
	// 检查是否是结构化字段
	if len(v) == 1 {
		// 如果是 []zap.Field 类型，直接展开
		if fields, ok := v[0].([]zap.Field); ok {
			ll.zapLogger.Debug(format, fields...)
			return
		}
	}

	msg := fmt.Sprintf(format, v...)
	if ll.isJson {
		// 生产环境，结构化 JSON 输出
		ll.zapLogger.Debug(msg, ll.fieldsFromArgs(v)...)
	} else {
		// 开发环境，简单的行日志输出
		ll.zapLogger.Debug(msg)
	}
}

// Panic 极端错误日志
func (ll *Logger) Panic(format string, v ...interface{}) {
	// 检查是否是结构化字段
	if len(v) == 1 {
		// 如果是 []zap.Field 类型，直接展开
		if fields, ok := v[0].([]zap.Field); ok {
			ll.zapLogger.Panic(format, fields...)
			return
		}
	}

	msg := fmt.Sprintf(format, v...)
	if ll.isJson {
		// 生产环境，结构化 JSON 输出
		ll.zapLogger.Panic(msg, ll.fieldsFromArgs(v)...)
	} else {
		// 开发环境，简单的行日志输出
		ll.zapLogger.Panic(msg)
	}
}

// GetJson 获取待打印的 json 数据（含 With/WithEvent/WithAttributes 绑定字段）。
// 仅用于诊断/测试：内部使用零值 Entry，timestamp 为零值、level 为 info、message 为空；
// 不要直接作为生产日志输出，生产请使用 InfoMsg/ErrorMsg 等方法。
func (ll *Logger) GetJson(v ...interface{}) (string, error) {
	explicit := ll.fieldsFromArgs(v)
	// 检查是否是结构化字段
	if len(v) == 1 {
		switch fs := v[0].(type) {
		case []zap.Field:
			explicit = fs
		case zap.Field:
			explicit = []zap.Field{fs}
		}
	}
	if len(v) > 1 {
		typed := make([]zap.Field, 0, len(v))
		allFields := true
		for _, arg := range v {
			field, ok := arg.(zap.Field)
			if !ok {
				allFields = false
				break
			}
			typed = append(typed, field)
		}
		if allFields {
			explicit = typed
		}
	}
	fields := make([]zap.Field, 0, len(ll.boundFields)+len(explicit))
	fields = append(fields, ll.boundFields...)
	fields = append(fields, explicit...)

	// 创建一个缓冲区，用于存储编码结果
	//buf := &bytes.Buffer{}
	buf, err := ll.encoder.EncodeEntry(zapcore.Entry{}, fields)

	// 使用 encoder 编码字段
	if err != nil {
		return "", fmt.Errorf("Error encoding JSON: %w", err)
	}

	return buf.String(), nil
}

// fieldsFromArgs 将可变参数转换为结构化字段
func (ll *Logger) fieldsFromArgs(args []interface{}) []zap.Field {
	fields := make([]zap.Field, 0, len(args))
	for i, arg := range args {
		fieldKey := fmt.Sprintf("arg%d", i+1) // 自动生成字段名，如 arg1, arg2
		fields = append(fields, zap.Any(fieldKey, arg))
	}
	return fields
}
