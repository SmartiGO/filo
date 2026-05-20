package generator

import (
	"crypto/rand"
	"encoding/hex"
	"log"
)

// GenerateFileID 生成文件ID
func GenerateFileID() string {
	bytes := make([]byte, 16)
	_, err := rand.Read(bytes)
	if err != nil {
		log.Fatalf("生成文件ID失败: %v", err)
	}
	return hex.EncodeToString(bytes)
}
