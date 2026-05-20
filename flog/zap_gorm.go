package flog

import (
	"context"
	"errors"
	"fmt"
	"go.uber.org/zap/zapcore"
	glogger "gorm.io/gorm/logger"
	"gorm.io/gorm/utils"
	"time"
)

// ErrRecordNotFound record not found error
var ErrRecordNotFound = errors.New("record not found")

// GormZapLogger 是自定义的 GORM Logger
type GormZapLogger struct {
	*Logger
	logLevel                            glogger.LogLevel
	ignoreRecordNotFoundError           bool
	slowThreshold                       time.Duration
	infoStr, warnStr, errStr            string
	traceStr, traceErrStr, traceWarnStr string
}

// Config logger config
//type Config struct {
//	SlowThreshold             time.Duration
//	Colorful                  bool
//	IgnoreRecordNotFoundError bool
//	ParameterizedQueries      bool
//	LogLevel                  LogLevel
//}

// NewGormZapLogger 创建一个新的 GormZapLogger
func NewGormZapLogger(logger *Logger, colorful bool, silent bool) *GormZapLogger {
	var (
		infoStr      = "%s\n[info] "
		warnStr      = "%s\n[warn] "
		errStr       = "%s\n[error] "
		traceStr     = "%s\n[%.3fms] [rows:%v] %s"
		traceWarnStr = "%s %s\n[%.3fms] [rows:%v] %s"
		traceErrStr  = "%s %s\n[%.3fms] [rows:%v] %s"
	)

	if colorful {
		infoStr = glogger.Green + "%s\n" + glogger.Reset + glogger.Green + "[info] " + glogger.Reset
		warnStr = glogger.BlueBold + "%s\n" + glogger.Reset + glogger.Magenta + "[warn] " + glogger.Reset
		errStr = glogger.Magenta + "%s\n" + glogger.Reset + glogger.Red + "[error] " + glogger.Reset
		traceStr = glogger.Green + "%s\n" + glogger.Reset + glogger.Yellow + "[%.3fms] " + glogger.BlueBold + "[rows:%v]" + glogger.Reset + " %s"
		traceWarnStr = glogger.Green + "%s " + glogger.Yellow + "%s\n" + glogger.Reset + glogger.RedBold + "[%.3fms] " + glogger.Yellow + "[rows:%v]" + glogger.Magenta + " %s" + glogger.Reset
		traceErrStr = glogger.RedBold + "%s " + glogger.MagentaBold + "%s\n" + glogger.Reset + glogger.Yellow + "[%.3fms] " + glogger.BlueBold + "[rows:%v]" + glogger.Reset + " %s"
	}

	//日志级别转换
	var level glogger.LogLevel
	if silent {
		//如果指定日志静默，则直接静默
		level = glogger.Silent
	} else {
		switch logger.zapLevel {
		case zapcore.ErrorLevel:
			level = glogger.Error
		case zapcore.WarnLevel:
			level = glogger.Warn
		case zapcore.InfoLevel:
			level = glogger.Info
		case zapcore.DebugLevel:
			level = glogger.Info
		default:
			level = glogger.Silent
		}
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
		ignoreRecordNotFoundError: false,
		slowThreshold:             200 * time.Millisecond,
	}
}

// LogMode 设置日志级别
func (z *GormZapLogger) LogMode(logLevel glogger.LogLevel) glogger.Interface {
	z.logLevel = logLevel
	return z
}

// Info 打印 Info 日志
func (z *GormZapLogger) Info(ctx context.Context, msg string, data ...interface{}) {
	if z.logLevel < glogger.Info {
		return
	}

	z.Logger.Info(z.infoStr+msg, append([]interface{}{utils.FileWithLineNum()}, data...)...)
}

// Warn 打印 Warn 日志
func (z *GormZapLogger) Warn(ctx context.Context, msg string, data ...interface{}) {
	if z.logLevel < glogger.Warn {
		return
	}

	z.Logger.Warning(z.warnStr+msg, append([]interface{}{utils.FileWithLineNum()}, data...)...)
}

// Error 打印 Error 日志
func (z *GormZapLogger) Error(ctx context.Context, msg string, data ...interface{}) {
	if z.logLevel < glogger.Error {
		return
	}
	z.Logger.Error(z.errStr+msg, append([]interface{}{utils.FileWithLineNum()}, data...)...)
}

// Trace 打印 Trace 日志
func (z *GormZapLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if z.logLevel <= glogger.Silent {
		return
	}

	elapsed := time.Since(begin)
	switch {
	case err != nil && z.logLevel >= glogger.Error && (!errors.Is(err, ErrRecordNotFound) || !z.ignoreRecordNotFoundError):
		sql, rows := fc()
		if rows == -1 {
			z.Logger.Error(z.traceErrStr, utils.FileWithLineNum(), err, float64(elapsed.Nanoseconds())/1e6, "-", sql)
		} else {
			z.Logger.Error(z.traceErrStr, utils.FileWithLineNum(), err, float64(elapsed.Nanoseconds())/1e6, rows, sql)
		}
	case elapsed > z.slowThreshold && z.slowThreshold != 0 && z.logLevel >= glogger.Warn:
		sql, rows := fc()
		slowLog := fmt.Sprintf("SLOW SQL >= %v", z.slowThreshold)
		if rows == -1 {
			z.Logger.Warning(z.traceWarnStr, utils.FileWithLineNum(), slowLog, float64(elapsed.Nanoseconds())/1e6, "-", sql)
		} else {
			z.Logger.Warning(z.traceWarnStr, utils.FileWithLineNum(), slowLog, float64(elapsed.Nanoseconds())/1e6, rows, sql)
		}
	case z.logLevel == glogger.Info:
		sql, rows := fc()
		if rows == -1 {
			z.Logger.Info(z.traceStr, utils.FileWithLineNum(), float64(elapsed.Nanoseconds())/1e6, "-", sql)
		} else {
			z.Logger.Info(z.traceStr, utils.FileWithLineNum(), float64(elapsed.Nanoseconds())/1e6, rows, sql)
		}
	}
}
