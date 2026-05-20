package generator

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"github.com/smarteam999/smart-media/filo/flog"
)

// Token 是token生成器
type Token struct {
	size uint16
	//lock sync.Mutex
}

func NewToken(size uint16) *Token {
	return &Token{size: size}
}

// GenerateToken generates a cryptographically secure access token.
func (tm *Token) GenerateToken() string {
	// Generate a random byte slice of the specified length.
	tokenBytes := make([]byte, tm.size)
	_, err := rand.Read(tokenBytes)
	if err != nil {
		flog.Log().Error("failed to generate random bytes: %v", err)
		return ""
	}

	// Encode the bytes to a URL-safe base64 string.
	// base64.RawURLEncoding avoids padding characters.
	encodedToken := base64.RawURLEncoding.EncodeToString(tokenBytes)

	return encodedToken
}

// GenerateTokenHex generates a cryptographically secure access token and encodes it using hex.
func (tm *Token) GenerateTokenHex() string {
	tokenBytes := make([]byte, tm.size)
	_, err := rand.Read(tokenBytes)
	if err != nil {
		flog.Log().Error("failed to generate random bytes: %v", err)
		return ""
	}
	return hex.EncodeToString(tokenBytes)
}
