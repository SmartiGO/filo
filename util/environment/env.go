package environment

import (
	"fmt"
	"log"
	"strings"
)

// EnvType represents the environment type.
type EnvType string

const (
	Dev      EnvType = "dev"      //开发
	Prod     EnvType = "prod"     //生产
	Test     EnvType = "test"     //集成测试
	Stage    EnvType = "stage"    //预发布
	Demo     EnvType = "demo"     //演示
	Training EnvType = "training" //培训
	Recovery EnvType = "recovery" //灾备
	Unknown  EnvType = "unknown"
)

// NormalizeEnv 标准化环境变量值
func NormalizeEnv(env string) EnvType {
	env = strings.ToLower(strings.TrimSpace(env))

	switch env {
	case "dev", "development":
		return Dev
	case "prod", "production", "release":
		return Prod
	case "test", "testing", "qa": //可以添加 "qa"
		return Test
	case "stage", "staging", "pre-prod", "preprod", "beta": //可以添加 "pre-prod", "preprod"
		return Stage
	case "demo", "demonstration":
		return Demo
	case "training":
		return Training
	case "recovery", "dr": //可以添加 "dr"
		return Recovery
	default:
		log.Printf("unknown environment: %s, using default environment: %s", env, Dev)
		return Dev // 或者返回一个错误: return "", fmt.Errorf("unknown environment: %s", env)
		// 如果返回错误，调用方需要处理错误
	}
}

// IsProduction reports whether the environment is production.
func (e EnvType) IsProduction() bool {
	return e == Prod
}

// IsDevelopment reports whether the environment is development.
func (e EnvType) IsDevelopment() bool {
	return e == Dev
}

// IsTesting reports whether the environment is test.
func (e EnvType) IsTesting() bool {
	return e == Test
}

// IsStaging reports whether the environment is staging.
func (e EnvType) IsStaging() bool {
	return e == Stage
}

// String 实现 Stringer 接口
func (e EnvType) String() string {
	return string(e)
}

// MustNormalizeEnv normalize env or panic
func MustNormalizeEnv(env string) EnvType {
	normEnv := NormalizeEnv(env)
	if normEnv == Unknown {
		panic(fmt.Sprintf("Unknown env: %s", env))
	}
	return normEnv
}
