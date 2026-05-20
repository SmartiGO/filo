package constants

// ErrorCode 定义业务错误码类型
type ErrorCode int

const (
	// 通用错误码
	Success           ErrorCode = 0     // 成功
	InternalError     ErrorCode = 10001 // 内部错误
	InvalidParameter  ErrorCode = 10002 // 参数错误
	Unauthorized      ErrorCode = 10003 // 未授权
	Forbidden         ErrorCode = 10004 // 禁止访问
	NotFound          ErrorCode = 10005 // 资源不存在
	
	// 验证错误码
	ValidationFailed  ErrorCode = 20001 // 验证失败
	
	// 数据库错误码
	DatabaseError     ErrorCode = 30001 // 数据库错误
	RecordNotFound    ErrorCode = 30002 // 记录不存在
	DuplicateRecord   ErrorCode = 30003 // 记录重复
	
	// 业务错误码
	BusinessError     ErrorCode = 40001 // 业务错误
)

// String 返回错误码的字符串表示
func (e ErrorCode) String() string {
	switch e {
	case Success:
		return "Success"
	case InternalError:
		return "InternalError"
	case InvalidParameter:
		return "InvalidParameter"
	case Unauthorized:
		return "Unauthorized"
	case Forbidden:
		return "Forbidden"
	case NotFound:
		return "NotFound"
	case ValidationFailed:
		return "ValidationFailed"
	case DatabaseError:
		return "DatabaseError"
	case RecordNotFound:
		return "RecordNotFound"
	case DuplicateRecord:
		return "DuplicateRecord"
	case BusinessError:
		return "BusinessError"
	default:
		return "Unknown"
	}
}