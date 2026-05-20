package generator

// GenerateVerificationCode 生成指定位数的数字验证码
func GenerateVerificationCode(length int) string {
	// 计算最大值，例如6位数字的最大值为999999
	max := 1
	for i := 0; i < length; i++ {
		max *= 10
	}

	// 生成随机数并格式化为指定长度的字符串
	// return fmt.Sprintf(fmt.Sprintf("%%0%dd", length), rand.Intn(max))

	// TODO 调试阶段直接返回固定值
	return "123456"
}
