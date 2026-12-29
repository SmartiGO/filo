package flog

import (
	"errors"
	"fmt"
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
	zapLogger *zap.Logger
	isJson    bool
	encoder   zapcore.Encoder
	zapLevel  zapcore.Level
}

// WithSkip 返回一个新的 Logger 实例，该实例会跳过指定数量的调用栈帧
func (l *Logger) WithSkip(skip int) *Logger {
	newLogger := *l
	newLogger.zapLogger = l.zapLogger.WithOptions(zap.AddCallerSkip(skip))
	return &newLogger
}

// LoggerConfig 是 BuildLoggerWithConfig 的日志器配置。
//
// Spec=true 时启用团队日志规范输出：JSON 使用 timestamp/message/level/service_name/event_name/attributes，
// 终端使用 timestamp LEVEL [caller] message key=value；Spec=false 时保持旧 BuildLogger 行为。
//
// 注意：Spec 模式下位置参数（如 Info("x %s", v) 中的 v）只用于格式化 message，
// 不会像旧 JSON 模式那样展开为 arg1/arg2 属性；结构化字段请使用 WithAttributes。
type LoggerConfig struct {
	Level       string // 日志级别：error / warn / warning / info / debug（大小写不敏感）
	Format      string // 输出格式：console（默认）/ json
	ServiceName string // 规范字段 service_name；Spec 模式下为空时回退 unknown
	Environment string // 规范字段 environment；为空时回退 unknown（规范输出恒存在）
	Spec        bool   // 是否启用团队日志规范输出布局
}

// parseLogLevel 将级别词表归一为 zapcore.Level（大小写不敏感，warn/warning 兼容）。
func parseLogLevel(level string) zapcore.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error":
		return zapcore.ErrorLevel
	case "warn", "warning":
		return zapcore.WarnLevel
	case "debug":
		return zapcore.DebugLevel
	case "info":
		return zapcore.InfoLevel
	default:
		return zapcore.InfoLevel
	}
}

// BuildLogger 构建 logger，支持根据环境切换日志格式（保持旧行为，规范输出请用 BuildLoggerWithConfig）。
func BuildLogger(level string, logFormat string) {
	BuildLoggerWithConfig(LoggerConfig{Level: level, Format: logFormat})
}

// BuildLoggerWithConfig 按配置构建全局 logger。
func BuildLoggerWithConfig(cfg LoggerConfig) {
	zapLevel := parseLogLevel(cfg.Level)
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
			isJSON:      useJSON,
			serviceName: serviceName,
			environment: strings.TrimSpace(cfg.Environment),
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
	core := zapcore.NewCore(
		encoder,                        // 根据环境选择的日志编码器
		zapcore.AddSync(os.Stdout),     // 输出到标准输出
		zap.NewAtomicLevelAt(zapLevel), // 动态日志级别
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
	zapLogger := zap.New(core, zap.AddCaller(), zap.AddCallerSkip(1)) //调整了统一跳过的栈深
	//zapLogger := zap.New(core, zap.AddCaller())

	// 保存到自定义 Logger
	l := &Logger{
		zapLogger: zapLogger,
		isJson:    isJSON,
		encoder:   encoder.Clone(),
		zapLevel:  zapLevel,
	}

	// packageLogger = WithSkip(1)（包级函数额外跳过一层调用栈）；与 logger 一起原子发布，
	// 否则读方可能拿到 WithSkip 尚未写完 zapLogger 字段的半构造实例。
	current.Store(&loggerHolder{logger: l, packageLogger: l.WithSkip(1)})

	// 打印当前日志配置
	l.Info("Logger initialized: level=%s, format=%s\n", zapLevel.String(), format)
}

// WithEvent 返回绑定 event_name 的日志器副本（规范模式下写入顶层 event_name）。
func (ll *Logger) WithEvent(eventName string) *Logger {
	if ll == nil {
		return nil
	}
	clone := *ll
	clone.zapLogger = ll.zapLogger.With(zap.String("event_name", strings.TrimSpace(eventName)))
	return &clone
}

// WithAttributes 返回绑定一组扁平 attributes 的日志器副本，按 key 排序保证输出稳定。
func (ll *Logger) WithAttributes(attrs map[string]any) *Logger {
	if ll == nil || len(attrs) == 0 {
		return ll
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fields := make([]zap.Field, 0, len(keys))
	for _, k := range keys {
		fields = append(fields, zap.Any(k, attrs[k]))
	}
	clone := *ll
	clone.zapLogger = ll.zapLogger.With(fields...)
	return &clone
}

// WithEvent 绑定 event_name 的包级便捷函数。
func WithEvent(eventName string) *Logger {
	return getWrapperLogger().WithEvent(eventName)
}

// WithAttributes 绑定扁平 attributes 的包级便捷函数。
func WithAttributes(attrs map[string]any) *Logger {
	return getWrapperLogger().WithAttributes(attrs)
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

func (ll *Logger) IsDebug() bool {
	return ll.zapLevel == zapcore.DebugLevel
}

func IsDebug() bool {
	return Log().IsDebug()
}

func (ll *Logger) IsInfo() bool {
	return ll.zapLevel == zapcore.InfoLevel
}

func IsInfo() bool {
	return Log().IsInfo()
}

func (ll *Logger) IsWarn() bool {
	return ll.zapLevel == zapcore.WarnLevel
}

func IsWarn() bool {
	return Log().IsWarn()
}

func (ll *Logger) IsError() bool {
	return ll.zapLevel == zapcore.ErrorLevel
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

// withCallerSkip 返回调整了调用栈深度的日志器
func (ll *Logger) withCallerSkip(skip int) *zap.Logger {
	return ll.zapLogger.WithOptions(zap.AddCallerSkip(skip))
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

// GetJson 获取待打印的json数据
func (ll *Logger) GetJson(v ...interface{}) (string, error) {
	fields := ll.fieldsFromArgs(v)
	// 检查是否是结构化字段
	if len(v) == 1 {
		// 如果是 []zap.Field 类型，直接展开
		if fs, ok := v[0].([]zap.Field); ok {
			fields = fs
		}
	}

	// 创建一个缓冲区，用于存储编码结果
	//buf := &bytes.Buffer{}
	buf, err := ll.encoder.EncodeEntry(zapcore.Entry{}, fields)

	// 使用 encoder 编码字段
	if err != nil {
		return "", errors.New(fmt.Sprintf("Error encoding JSON: %v", err))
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
