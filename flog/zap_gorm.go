package flog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap/zapcore"
	glogger "gorm.io/gorm/logger"
	"gorm.io/gorm/utils"
)

// ErrRecordNotFound record not found error
var ErrRecordNotFound = errors.New("record not found")

// GormZapLogger 是自定义的 GORM Logger
type GormZapLogger struct {
	*Logger
	mu                                  sync.RWMutex
	logLevel                            glogger.LogLevel
	logLevelSet                         bool
	ignoreRecordNotFoundError           bool
	slowThreshold                       time.Duration
	infoStr, warnStr, errStr            string
	traceStr, traceErrStr, traceWarnStr string
	structured                          bool
	dbSystem                            string
	errorCode                           string
	errorKind                           string
	suppressErrorLog                    bool
	traceOnly                           bool
}

// GormLoggerConfig 是 GormZapLogger 的创建配置。
//
// Structured 模式不输出原始 SQL；error_code/error_kind 由调用方配置（为空则不输出）。
// error_message 来自 err.Error()，脱敏由上层保证（可配合 Spec=true 与 FieldTransform）。
type GormLoggerConfig struct {
	Colorful   bool
	Silent     bool
	Structured bool
	DBSystem   string
	ErrorCode  string
	ErrorKind  string
	// SlowThreshold 是慢查询阈值；<=0 时使用默认 200ms。
	SlowThreshold time.Duration
	// LogLevel 显式指定 GORM 日志级别；非 0 时优先于 Silent，0 表示沿用旧行为。
	LogLevel glogger.LogLevel
	// SuppressErrorLog 为 true 时 Trace 不记录查询错误（由上层业务边界统一记录）。
	SuppressErrorLog bool
	// TraceOnly 为 true 时静默 Info/Warn/Error 方法，仅由 Trace 输出结构化查询日志。
	TraceOnly bool
}

// Config logger config
//type Config struct {
//	SlowThreshold             time.Duration
//	Colorful                  bool
//	IgnoreRecordNotFoundError bool
//	ParameterizedQueries      bool
//	LogLevel                  LogLevel
//}

// NewGormZapLogger 创建一个新的 GormZapLogger（兼容旧行为）。
func NewGormZapLogger(logger *Logger, colorful bool, silent bool) *GormZapLogger {
	return NewGormZapLoggerWithConfig(logger, GormLoggerConfig{Colorful: colorful, Silent: silent})
}

// NewGormZapLoggerWithConfig 按配置创建 GormZapLogger；Structured=true 时输出 db.* 结构化字段。
func NewGormZapLoggerWithConfig(logger *Logger, cfg GormLoggerConfig) *GormZapLogger {
	var (
		infoStr      = "%s\n[info] "
		warnStr      = "%s\n[warn] "
		errStr       = "%s\n[error] "
		traceStr     = "%s\n[%.3fms] [rows:%v] %s"
		traceWarnStr = "%s %s\n[%.3fms] [rows:%v] %s"
		traceErrStr  = "%s %s\n[%.3fms] [rows:%v] %s"
	)

	if cfg.Colorful {
		infoStr = glogger.Green + "%s\n" + glogger.Reset + glogger.Green + "[info] " + glogger.Reset
		warnStr = glogger.BlueBold + "%s\n" + glogger.Reset + glogger.Magenta + "[warn] " + glogger.Reset
		errStr = glogger.Magenta + "%s\n" + glogger.Reset + glogger.Red + "[error] " + glogger.Reset
		traceStr = glogger.Green + "%s\n" + glogger.Reset + glogger.Yellow + "[%.3fms] " + glogger.BlueBold + "[rows:%v]" + glogger.Reset + " %s"
		traceWarnStr = glogger.Green + "%s " + glogger.Yellow + "%s\n" + glogger.Reset + glogger.RedBold + "[%.3fms] " + glogger.Yellow + "[rows:%v]" + glogger.Magenta + " %s" + glogger.Reset
		traceErrStr = glogger.RedBold + "%s " + glogger.MagentaBold + "%s\n" + glogger.Reset + glogger.Yellow + "[%.3fms] " + glogger.BlueBold + "[rows:%v]" + glogger.Reset + " %s"
	}

	level := glogger.Silent
	logLevelSet := cfg.Silent
	if cfg.Silent {
		level = glogger.Silent
	}
	if cfg.LogLevel != 0 {
		level = cfg.LogLevel
		logLevelSet = true
	}
	slowThreshold := cfg.SlowThreshold
	if slowThreshold <= 0 {
		slowThreshold = 200 * time.Millisecond
	}

	dbSystem := strings.TrimSpace(cfg.DBSystem)
	if cfg.Structured && dbSystem == "" {
		dbSystem = "unknown"
	}
	return &GormZapLogger{
		Logger:                    logger,
		infoStr:                   infoStr,
		warnStr:                   warnStr,
		errStr:                    errStr,
		traceStr:                  traceStr,
		traceErrStr:               traceErrStr,
		traceWarnStr:              traceWarnStr,
		logLevel:                  level,
		logLevelSet:               logLevelSet,
		ignoreRecordNotFoundError: false,
		slowThreshold:             slowThreshold,
		structured:                cfg.Structured,
		dbSystem:                  dbSystem,
		errorCode:                 strings.TrimSpace(cfg.ErrorCode),
		errorKind:                 strings.TrimSpace(cfg.ErrorKind),
		suppressErrorLog:          cfg.SuppressErrorLog,
		traceOnly:                 cfg.TraceOnly,
	}
}

// LogMode 设置日志级别
func (z *GormZapLogger) LogMode(logLevel glogger.LogLevel) glogger.Interface {
	z.mu.Lock()
	z.logLevel = logLevel
	z.logLevelSet = true
	z.mu.Unlock()
	return z
}

func (z *GormZapLogger) effectiveLogLevel() glogger.LogLevel {
	z.mu.RLock()
	if z.logLevelSet {
		level := z.logLevel
		z.mu.RUnlock()
		return level
	}
	z.mu.RUnlock()
	switch z.currentLevel() {
	case zapcore.ErrorLevel:
		return glogger.Error
	case zapcore.WarnLevel:
		return glogger.Warn
	case zapcore.InfoLevel, zapcore.DebugLevel:
		return glogger.Info
	default:
		return glogger.Silent
	}
}

// Info 打印 Info 日志
func (z *GormZapLogger) Info(ctx context.Context, msg string, data ...interface{}) {
	if z.traceOnly {
		return
	}
	level := z.effectiveLogLevel()
	if level < glogger.Info {
		return
	}
	if z.structured {
		z.Logger.WithContext(ctx).Log(zapcore.InfoLevel, fmt.Sprintf(msg, data...), z.dbSystemFields()...)
		return
	}

	z.Logger.Info(z.infoStr+msg, append([]interface{}{utils.FileWithLineNum()}, data...)...)
}

// Warn 打印 Warn 日志
func (z *GormZapLogger) Warn(ctx context.Context, msg string, data ...interface{}) {
	if z.traceOnly {
		return
	}
	level := z.effectiveLogLevel()
	if level < glogger.Warn {
		return
	}
	if z.structured {
		z.Logger.WithContext(ctx).Log(zapcore.WarnLevel, fmt.Sprintf(msg, data...), z.dbSystemFields()...)
		return
	}

	z.Warning(z.warnStr+msg, append([]interface{}{utils.FileWithLineNum()}, data...)...)
}

// Error 打印 Error 日志
func (z *GormZapLogger) Error(ctx context.Context, msg string, data ...interface{}) {
	if z.traceOnly {
		return
	}
	level := z.effectiveLogLevel()
	if level < glogger.Error {
		return
	}
	if z.structured {
		z.Logger.WithContext(ctx).Log(zapcore.ErrorLevel, fmt.Sprintf(msg, data...), z.dbSystemFields()...)
		return
	}
	z.Logger.Error(z.errStr+msg, append([]interface{}{utils.FileWithLineNum()}, data...)...)
}

// Trace 打印 Trace 日志
func (z *GormZapLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	level := z.effectiveLogLevel()
	if level <= glogger.Silent {
		return
	}

	elapsed := time.Since(begin)
	switch {
	case err != nil && !z.suppressErrorLog && level >= glogger.Error && (!errors.Is(err, ErrRecordNotFound) || !z.ignoreRecordNotFoundError):
		sql, rows := fc()
		if z.structured {
			z.structuredTrace(ctx, zapcore.ErrorLevel, "database query failed", sql, rows, elapsed, err)
			return
		}
		if rows == -1 {
			z.Logger.Error(z.traceErrStr, utils.FileWithLineNum(), err, float64(elapsed.Nanoseconds())/1e6, "-", sql)
		} else {
			z.Logger.Error(z.traceErrStr, utils.FileWithLineNum(), err, float64(elapsed.Nanoseconds())/1e6, rows, sql)
		}
	case elapsed > z.slowThreshold && z.slowThreshold != 0 && level >= glogger.Warn:
		sql, rows := fc()
		if z.structured {
			z.structuredTrace(ctx, zapcore.WarnLevel, "database slow query", sql, rows, elapsed, nil)
			return
		}
		slowLog := fmt.Sprintf("SLOW SQL >= %v", z.slowThreshold)
		if rows == -1 {
			z.Warning(z.traceWarnStr, utils.FileWithLineNum(), slowLog, float64(elapsed.Nanoseconds())/1e6, "-", sql)
		} else {
			z.Warning(z.traceWarnStr, utils.FileWithLineNum(), slowLog, float64(elapsed.Nanoseconds())/1e6, rows, sql)
		}
	case level == glogger.Info:
		sql, rows := fc()
		if z.structured {
			z.structuredTrace(ctx, zapcore.InfoLevel, "database query", sql, rows, elapsed, nil)
			return
		}
		if rows == -1 {
			z.Logger.Info(z.traceStr, utils.FileWithLineNum(), float64(elapsed.Nanoseconds())/1e6, "-", sql)
		} else {
			z.Logger.Info(z.traceStr, utils.FileWithLineNum(), float64(elapsed.Nanoseconds())/1e6, rows, sql)
		}
	}
}

func (z *GormZapLogger) dbSystemFields() []Field {
	if z.dbSystem == "" {
		return nil
	}
	return []Field{String("db.system", z.dbSystem)}
}

func (z *GormZapLogger) structuredTrace(ctx context.Context, level zapcore.Level, msg, sqlText string, rows int64, elapsed time.Duration, err error) {
	fields := z.dbSystemFields()
	fields = append(fields,
		String("db.operation", gormSQLOperation(sqlText)),
		String("db.query_fingerprint", "sha256:"+gormSQLFingerprint(sqlText)),
		Int64("db.latency_ms", elapsed.Milliseconds()),
	)
	if rows >= 0 {
		fields = append(fields, Int64("db.rows_affected", rows))
	}
	if err != nil {
		if z.errorCode != "" {
			fields = append(fields, String("error_code", z.errorCode))
		}
		if z.errorKind != "" {
			fields = append(fields, String("error_kind", z.errorKind))
		}
		fields = append(fields, String("error_message", err.Error()))
	}
	z.Logger.WithContext(ctx).Log(level, msg, fields...)
}

func gormSQLOperation(sqlText string) string {
	for _, word := range topLevelSQLWords(sqlText) {
		switch word {
		case "select", "insert", "update", "delete":
			return word
		}
	}
	return "other"
}

type sqlTokenKind uint8

const (
	sqlTokenWord sqlTokenKind = iota
	sqlTokenNumber
	sqlTokenString
	sqlTokenSymbol
)

type sqlToken struct {
	kind         sqlTokenKind
	text         string
	depth        int
	leadingSpace bool
}

func scanSQLTokens(sqlText string) []sqlToken {
	var tokens []sqlToken
	depth := 0
	pendingSpace := false
	appendToken := func(kind sqlTokenKind, text string) {
		tokens = append(tokens, sqlToken{kind: kind, text: text, depth: depth, leadingSpace: pendingSpace})
		pendingSpace = false
	}
	for i := 0; i < len(sqlText); {
		c := sqlText[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			pendingSpace = true
			i++
		case c == '-' && i+1 < len(sqlText) && sqlText[i+1] == '-':
			i += 2
			for i < len(sqlText) && sqlText[i] != '\n' {
				i++
			}
			pendingSpace = true
		case c == '/' && i+1 < len(sqlText) && sqlText[i+1] == '*':
			i += 2
			for i+1 < len(sqlText) && (sqlText[i] != '*' || sqlText[i+1] != '/') {
				i++
			}
			if i+1 < len(sqlText) {
				i += 2
			} else {
				i = len(sqlText)
			}
			pendingSpace = true
		case c == '\'':
			i++
			for i < len(sqlText) {
				if sqlText[i] == '\\' && i+1 < len(sqlText) {
					i += 2
					continue
				}
				if sqlText[i] == '\'' {
					if i+1 < len(sqlText) && sqlText[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			appendToken(sqlTokenString, "?")
		case c == '"' || c == '`':
			quote := c
			start := i
			i++
			for i < len(sqlText) {
				if sqlText[i] == quote {
					if i+1 < len(sqlText) && sqlText[i+1] == quote {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			appendToken(sqlTokenSymbol, sqlText[start:i])
		case isASCIIDigit(c) || (c == '.' && i+1 < len(sqlText) && isASCIIDigit(sqlText[i+1])) || ((c == '-' || c == '+') && isSignedNumberStart(sqlText, i)):
			i = skipSQLNumber(sqlText, i)
			appendToken(sqlTokenNumber, "?")
		case isSQLIdentChar(c):
			start := i
			for i < len(sqlText) && isSQLIdentChar(sqlText[i]) {
				i++
			}
			appendToken(sqlTokenWord, strings.ToLower(sqlText[start:i]))
		default:
			appendToken(sqlTokenSymbol, string(c))
			if c == '(' {
				depth++
			} else if c == ')' && depth > 0 {
				depth--
			}
			i++
		}
	}
	return tokens
}

func topLevelSQLWords(sqlText string) []string {
	var words []string
	for _, token := range scanSQLTokens(sqlText) {
		if token.kind == sqlTokenWord && token.depth == 0 {
			words = append(words, token.text)
		}
	}
	return words
}

func gormSQLFingerprint(sqlText string) string {
	normalized := normalizeSQLForFingerprint(sqlText)
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func normalizeSQLForFingerprint(sqlText string) string {
	var b strings.Builder
	for _, token := range scanSQLTokens(sqlText) {
		if token.leadingSpace && b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(token.text)
	}
	return strings.TrimSpace(b.String())
}

func isSignedNumberStart(sqlText string, i int) bool {
	if i+1 >= len(sqlText) || !isASCIIDigit(sqlText[i+1]) {
		return false
	}
	if i == 0 {
		return true
	}
	prev := sqlText[i-1]
	return !isSQLIdentChar(prev) && prev != ')' && prev != ']'
}

func skipSQLNumber(sqlText string, i int) int {
	if i < len(sqlText) && (sqlText[i] == '-' || sqlText[i] == '+') {
		i++
	}
	for i < len(sqlText) {
		c := sqlText[i]
		switch {
		case isASCIIDigit(c) || c == '.':
			i++
		case c == 'e' || c == 'E':
			next := i + 1
			if next < len(sqlText) && (sqlText[next] == '+' || sqlText[next] == '-') {
				next++
			}
			if next < len(sqlText) && isASCIIDigit(sqlText[next]) {
				i = next
				continue
			}
			return i
		case (c == 'x' || c == 'X') && i+1 < len(sqlText) && isHexDigit(sqlText[i+1]):
			i++
			for i < len(sqlText) && isHexDigit(sqlText[i]) {
				i++
			}
		default:
			return i
		}
	}
	return i
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isHexDigit(c byte) bool {
	return isASCIIDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isSQLIdentChar(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || isASCIIDigit(c)
}
