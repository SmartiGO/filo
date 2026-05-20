package validate

import (
	"regexp"

	"github.com/go-playground/validator/v10"
)

// IsValidCNPhoneNumber 自定义中国手机号验证规则
func IsValidCNPhoneNumber(fl validator.FieldLevel) bool {
	phone := fl.Field().String()

	// 国内手机号正则：以 1 开头，第二位 3-9，后面是 9 位数字
	phoneRegex := regexp.MustCompile(`^1[3-9][0-9]{9}$`)

	// 中国大陆手机号正则：以 1 开头，第二位 3-9，后面是 9 位数字
	ok := len(phone) == 11 && phoneRegex.MatchString(phone)
	return ok
}

// IsValidE164PhoneNumber 自定义 E.164 国际化手机号格式验证规则
func IsValidE164PhoneNumber(fl validator.FieldLevel) bool {
	phone := fl.Field().String()

	// 国际化手机号正则：E.164 格式：必须以 "+" 开头，后面是 1-15 位数字
	internationalRegex := regexp.MustCompile(`^\+[1-9]\d{1,14}$`)

	return internationalRegex.MatchString(phone)
}

// IsValidPhoneNumber 支持国内和国际化手机号验证
func IsValidPhoneNumber(fl validator.FieldLevel) bool {
	ok := IsValidCNPhoneNumber(fl) || IsValidE164PhoneNumber(fl)
	return ok
}

// RegisterPhoneValidators 注册手机号相关验证器
func RegisterPhoneValidators(m *ValidatorManager) {
	m.RegisterValidator("phone", IsValidCNPhoneNumber)
	m.RegisterTranslation("phone", "{0}必须是有效的中国手机号格式")

	m.RegisterValidator("phone_mix", IsValidPhoneNumber)
	m.RegisterTranslation("phone_mix", "{0}必须是有效的手机号格式")

	m.RegisterValidator("phone_e164", IsValidE164PhoneNumber)
	m.RegisterTranslation("phone_e164", "{0}必须符合E164格式")
}
