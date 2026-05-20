package validate

import (
	"unicode"

	"github.com/go-playground/validator/v10"
)

// IsSimplePassword 简单密码验证,需要包含字母和数字，长度6-20位
func IsSimplePassword(fl validator.FieldLevel) bool {
	password := fl.Field().String()
	if len(password) < 6 || len(password) > 20 {
		return false
	}

	hasUpper := false
	hasLower := false
	hasNumber := false

	for _, char := range password {
		switch {
		case unicode.IsUpper(char):
			hasUpper = true
		case unicode.IsLower(char):
			hasLower = true
		case unicode.IsDigit(char):
			hasNumber = true
		}
	}

	return (hasUpper || hasLower) && hasNumber
}

// IsStrongPassword 强密码验证,需要包含大小写字母、数字、特殊符号，长度8-20位
func IsStrongPassword(fl validator.FieldLevel) bool {
	password := fl.Field().String()
	if len(password) < 8 || len(password) > 20 {
		return false
	}

	hasUpper := false
	hasLower := false
	hasNumber := false
	hasSpecial := false

	for _, char := range password {
		switch {
		case unicode.IsUpper(char):
			hasUpper = true
		case unicode.IsLower(char):
			hasLower = true
		case unicode.IsDigit(char):
			hasNumber = true
		case unicode.IsPunct(char) || unicode.IsSymbol(char):
			hasSpecial = true
		}
	}

	return hasUpper && hasLower && hasNumber && hasSpecial
}

// RegisterPasswordValidators 注册密码相关验证器
func RegisterPasswordValidators(m *ValidatorManager) {
	m.RegisterValidator("simple_pwd", IsSimplePassword)
	m.RegisterTranslation("simple_pwd", "密码需要包含字母、数字，长度6-20位")

	m.RegisterValidator("strong_pwd", IsStrongPassword)
	m.RegisterTranslation("strong_pwd", "密码需要包含大小写字母、数字、特殊符号，长度8-20位")
}
