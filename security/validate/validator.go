package validate

import (
	ut "github.com/go-playground/universal-translator"
	"github.com/go-playground/validator/v10"
	"github.com/smarteam999/smart-media/filo/flog"
)

// ValidatorManager 验证器管理器
type ValidatorManager struct {
	validator  *validator.Validate
	translator ut.Translator
}

func NewValidatorManager(v *validator.Validate, trans ut.Translator) *ValidatorManager {
	return &ValidatorManager{
		validator:  v,
		translator: trans,
	}
}

func (m *ValidatorManager) RegisterValidator(tag string, fn validator.Func) {
	if err := m.validator.RegisterValidation(tag, fn); err != nil {
		flog.Log().Error("Failed to register validator %s: %v", tag, err)
		panic(err)
	}
}

func (m *ValidatorManager) RegisterTranslation(tag string, message string) {
	if err := m.validator.RegisterTranslation(tag, m.translator,
		func(ut ut.Translator) error {
			return ut.Add(tag, message, true)
		},
		func(ut ut.Translator, fe validator.FieldError) string {
			t, _ := ut.T(tag, fe.Field())
			return t
		},
	); err != nil {
		flog.Log().Error("Failed to register translation for %s: %v", tag, err)
		panic(err)
	}
}