package generator

import (
	"crypto/rand"
	"math/big"
	"regexp"
	"strings"
)

// UsernameGenerator 用于生成用户名的结构体
type UsernameGenerator struct {
}

// NewUsernameGenerator 创建一个新的用户名生成器
func NewUsernameGenerator() *UsernameGenerator {
	return &UsernameGenerator{}
}

// Generate 根据 phone 或 email 生成用户名
func (ug *UsernameGenerator) Generate(phone, email string) string {
	var username string

	// 如果提供了手机号，使用手机号生成用户名
	if phone != "" {
		username = ug.sanitizePhone(phone)
	}

	// 如果提供了邮箱，使用邮箱生成用户名
	if username == "" && email != "" {
		username = ug.sanitizeEmail(email)
	}

	// 如果仍然没有用户名，随机生成一个
	if username == "" {
		username = ug.RandomUsername()
	}

	return username
}

// sanitizePhone 格式化手机号为用户名
func (ug *UsernameGenerator) sanitizePhone(phone string) string {
	// 去掉非数字字符，只保留最后 6 位（如 138***455678 -> user_345678）
	re := regexp.MustCompile(`\D`)
	normalized := re.ReplaceAllString(phone, "")
	if len(normalized) >= 6 {
		return ug.RandomUsername(4) + normalized[len(normalized)-6:]
	}
	return ""
}

// sanitizeEmail 格式化邮箱为用户名
func (ug *UsernameGenerator) sanitizeEmail(email string) string {
	// 使用邮箱的本地部分（@ 前的部分）
	parts := strings.Split(email, "@")
	if len(parts) > 1 {
		localPart := parts[0]
		// 移除特殊字符
		re := regexp.MustCompile(`[^a-zA-Z0-9]`)
		localPart = re.ReplaceAllString(localPart, "")
		return localPart
	}
	return ""
}

// RandomUsername 随机生成用户名
func (ug *UsernameGenerator) RandomUsername(opts ...int) string {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	length := 12
	// 如果提供了长度参数，使用提供的长度
	if len(opts) > 0 && opts[0] > 0 {
		length = opts[0]
	}

	b := make([]byte, length)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			panic(err) // 随机数生成失败
		}
		b[i] = charset[n.Int64()]
	}
	return string(b)
}

//func main() {
//	// 创建一个带有前缀的用户名生成器
//	generator := NewUsernameGenerator("user")
//
//	// 示例 1：通过手机号生成
//	fmt.Println(generator.Generate("13812345678", "")) // 输出: user5678
//
//	// 示例 2：通过邮箱生成
//	fmt.Println(generator.Generate("", "john.doe@example.com")) // 输出: johndoe
//
//	// 示例 3：随机生成
//	fmt.Println(generator.Generate("", "")) // 输出: user随机字符串
//}
