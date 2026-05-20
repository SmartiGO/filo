package filo

import (
	"fmt"
	"github.com/smarteam999/smart-media/filo/constants"
	"github.com/smarteam999/smart-media/filo/flog"

	"go.uber.org/zap"
)

// ErrorType 定义领域错误类型
type ErrorType string

const (
	ValidationErrorType ErrorType = "ValidationError" //验证错误
	DatabaseErrorType   ErrorType = "DatabaseError"   //数据库错误
	DataErrorType       ErrorType = "DataError"       //数据错误
	BizErrorType        ErrorType = "BizError"        //业务错误
	RuntimeErrorType    ErrorType = "RuntimeError"    //系统运行错误
)

// Error 业务领域异常
type Error struct {
	Type    ErrorType           // 错误类型
	Code    constants.ErrorCode // 业务错误码
	Message string              // 错误消息
	Module  string              // 发生错误的业务模块
	Context map[string]any      // 附加上下文信息
	Err     error               // 原始错误
}

// Error 实现 error 接口
func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("type: %s, code: %d, module: %s, message: %s, original error: %s, context: %+v",
			e.Type, e.Code, e.Module, e.Message, e.Err, e.Context)
	}
	return fmt.Sprintf("type: %s, code: %d, module: %s, message: %s, context: %+v",
		e.Type, e.Code, e.Module, e.Message, e.Context)
}

// Unwrap 提供对原始错误的访问
func (e *Error) Unwrap() error {
	return e.Err
}

// New 创建新的 Error 实例（基本方法）
func New(errorType ErrorType, code constants.ErrorCode, message string) *Error {
	return &Error{
		Type:    errorType,
		Code:    code,
		Message: message,
		Context: make(map[string]any), // 初始化 Context
	}
}

// NewWithParams 创建完整参数的 Error 实例
func NewWithParams(errorType ErrorType, code constants.ErrorCode, message, module string, context map[string]any, err error) *Error {
	return &Error{
		Type:    errorType,
		Code:    code,
		Message: message,
		Module:  module,
		Context: context,
		Err:     err,
	}
}

// Ctx 添加上下文信息（支持链式调用）
func (e *Error) Ctx(key string, value any) *Error {
	if e.Context == nil {
		e.Context = make(map[string]any)
	}
	e.Context[key] = value
	return e
}

// Mod 设置业务模块信息（支持链式调用）
func (e *Error) Mod(module string) *Error {
	e.Module = module
	return e
}

// E 包装原始错误（支持链式调用）
func (e *Error) E(err error) *Error {
	e.Err = err
	return e
}

// toLog 转换错误信息为 zap.Field 列表，用于结构化日志
func (e *Error) toLog() []zap.Field {
	fields := []zap.Field{
		zap.String("type", string(e.Type)), // 错误类型
		zap.Int("code", int(e.Code)),       // 错误码
		zap.String("module", e.Module),     // 业务模块
		zap.String("message", e.Message),   // 错误消息
		zap.Any("context", e.Context),      // 上下文信息
	}

	// 如果有原始错误，添加 original_error 字段
	if e.Err != nil {
		fields = append(fields, zap.String("original_error", e.Err.Error()))
	}

	return fields
}

// Print 打印结构化日志
func (e *Error) Print() {
	flog.Log().Error("Error Detail: %v", e.toLog())
}

// ValidationError 工厂方法
func ValidationError(code constants.ErrorCode, message string) *Error {
	return New(ValidationErrorType, code, message)
}

// DatabaseError 工厂方法
func DatabaseError(code constants.ErrorCode, message string) *Error {
	return New(DatabaseErrorType, code, message)
}

// DataError 工厂方法
func DataError(code constants.ErrorCode, message string) *Error {
	return New(DataErrorType, code, message)
}

// BizError 工厂方法
func BizError(code constants.ErrorCode, message string) *Error {
	return New(BizErrorType, code, message)
}

// RuntimeError 工厂方法
func RuntimeError(code constants.ErrorCode, message string) *Error {
	return New(RuntimeErrorType, code, message)
}
