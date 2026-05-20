package token

import (
	"context"
	"errors"
	"github.com/smarteam999/smart-media/filo/cache"
	"github.com/smarteam999/smart-media/filo/context/device"
	"github.com/smarteam999/smart-media/filo/flog"
	"github.com/smarteam999/smart-media/filo/util/generator"
	"fmt"
	"time"
)

var tokenGenerator = generator.NewToken(32)

// TokenData 存储 Token 信息
type TokenData struct {
	ID             uint64    `json:"id"`
	DeviceInfo     string    `json:"device_info"` // 设备类型标识，用于支持多端登录 @file/context/device
	AccessToken    string    `json:"access_token"`
	RefreshToken   string    `json:"refresh_token"`
	AccessExpires  time.Time `json:"access_expires"`
	RefreshExpires time.Time `json:"refresh_expires"`
}

type TokenManager struct {
	storage         cache.Storage[TokenData] // 存储实现（本地或 Redis）
	accessTokenTTL  time.Duration            // Access Token 有效期
	refreshTokenTTL time.Duration            // Refresh Token 有效期
	tokenGenerator  *generator.Token         //token长度，建议32位以上
}

// NewTokenManager 创建 TokenManager
func NewTokenManager(storage cache.Storage[TokenData], accessTTL, refreshTTL time.Duration, tokenSize uint16) *TokenManager {
	return &TokenManager{
		storage:         storage,
		accessTokenTTL:  accessTTL,
		refreshTokenTTL: refreshTTL,
		tokenGenerator:  generator.NewToken(tokenSize),
	}
}

func (tm *TokenManager) getDeviceInfoKey(deviceInfo *device.DeviceInfo) (string, error) {
	deviceInfoKey := ""
	//deviceKey可以用于限制同时登录的端

	// browser 走 cookie，不生成 token
	if deviceInfo.IsBrowser() {
		// return "", errors.New("browser not supported with token")
		deviceInfoKey = "browser"
	}

	//unknown,只允许你一个 unknown 设备登录，一般用于调试场景
	if deviceInfo.IsUnknown() {
		deviceInfoKey = "unknown"
	}

	////ware，原生穿戴设备
	//if deviceInfo.IsNativeWear() {
	//	deviceInfoKey = fmt.Sprintf("%s/%s", deviceInfo.DeviceType, deviceInfo.OS)
	//}
	// native 按端+os
	if deviceInfo.IsNative() {
		deviceInfoKey = fmt.Sprintf("%s/%s", deviceInfo.DeviceType, deviceInfo.OS)
	}

	// miniapp 按子类限制
	if deviceInfo.IsMiniapp() {
		deviceInfoKey = fmt.Sprintf("%s/%s", deviceInfo.Carrier, deviceInfo.SubCarrier)
	}

	return deviceInfoKey, nil
}

// GenerateTokens 生成 Access Token 和 Refresh Token
func (tm *TokenManager) GenerateTokens(ctx context.Context, ID uint64, deviceInfo device.DeviceInfo) (*TokenData, error) {
	accountKey := fmt.Sprintf("account:%d", ID)

	deviceInfoKey, err1 := tm.getDeviceInfoKey(&deviceInfo)
	if err1 != nil {
		return nil, err1
	}

	deviceKey := fmt.Sprintf("device:%s-%s", deviceInfoKey, accountKey)

	// 检查该设备是否已登录
	oldTokenData, _ := tm.storage.Get(ctx, deviceKey)
	if oldTokenData != nil {
		// 如果已登录，清除旧 Token
		_ = tm.invalidateTokens(ctx, oldTokenData.AccessToken, oldTokenData.RefreshToken)
	}

	// 生成新 Token
	accessToken := tm.tokenGenerator.GenerateToken()
	refreshToken := tm.tokenGenerator.GenerateToken()
	tokenData := &TokenData{
		ID:           ID,
		DeviceInfo:   deviceInfo.String(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}

	// 存储设备的 Token
	if err := tm.storage.Set(ctx, deviceKey, tokenData, tm.refreshTokenTTL); err != nil {
		return nil, err
	}

	// 存储新的token
	if err := tm.saveTokens(ctx, tokenData); err != nil {
		return nil, err
	}

	flog.Log().Info("User[%d] login successed from client[%v]!", ID, deviceInfo.String())

	return tokenData, nil
}

// CleanTokens 按设备清除数据
func (tm *TokenManager) CleanTokens(ctx context.Context, ID uint64, deviceInfo device.DeviceInfo) error {
	accountKey := fmt.Sprintf("account:%d", ID)
	deviceInfoKey, err1 := tm.getDeviceInfoKey(&deviceInfo)
	if err1 != nil {
		return err1
	}

	deviceKey := fmt.Sprintf("device:%s-%s", deviceInfoKey, accountKey)

	//清除token数据
	oldTokenData, _ := tm.storage.Get(ctx, deviceKey)
	if oldTokenData != nil {
		// 如果已登录，清除旧 Token
		_ = tm.invalidateTokens(ctx, oldTokenData.AccessToken, oldTokenData.RefreshToken)
	}

	//清除设备数据
	if err := tm.storage.Delete(ctx, deviceKey); err != nil {
		return err
	}

	return nil
}

// ValidateAccessToken 验证 Access Token
func (tm *TokenManager) ValidateAccessToken(ctx context.Context, accessToken string) (*TokenData, error) {
	tokenData, err := tm.storage.Get(ctx, "access:"+accessToken)
	if err != nil || tokenData == nil {
		return nil, errors.New("invalid access token")
	}

	// 检查 Access Token 是否过期
	if time.Now().After(tokenData.AccessExpires) {
		return nil, errors.New("access token expired")
	}

	return tokenData, nil
}

// ValidateRefreshToken 验证 RefreshToken
func (tm *TokenManager) ValidateRefreshToken(ctx context.Context, refreshToken string) (*TokenData, error) {
	tokenData, err := tm.storage.Get(ctx, "refresh:"+refreshToken)
	if err != nil {
		return nil, err
	}

	if tokenData == nil {
		return nil, errors.New("invalid refresh token")
	}

	// 检查 Refresh Token 是否过期
	if time.Now().After(tokenData.RefreshExpires) {
		return nil, errors.New("refresh token expired")
	}

	return tokenData, nil
}

// RefreshTokens 使用 Refresh Token 刷新 Access Token，同时基于滑动窗口和 token 旋转滑动刷新新的 refreshToken（避免重放攻击）
func (tm *TokenManager) RefreshTokens(ctx context.Context, refreshToken string) (*TokenData, error) {
	// 1. 验证旧的 Refresh Token 是否有效（在有效期内）
	tokenData, err := tm.ValidateRefreshToken(ctx, refreshToken)
	if err != nil {
		// 如果无效，可能是过期或被撤销，返回错误，用户需要重新登录
		return nil, err
	}

	// 2.将旧 token 失效
	if err0 := tm.invalidateTokens(ctx, tokenData.AccessToken, tokenData.RefreshToken); err0 != nil {
		return nil, err0
	}

	// 3. 检查滑动窗口是否需要更新 Refresh Token 的有效期
	// 假设滑动窗口逻辑是在剩余时间少于某个阈值 x 时，更新 Refresh Token
	remainingTime := time.Until(tokenData.RefreshExpires)
	const threshold = 12 * time.Hour // 当剩余时间少于 12 小时，需要“滑动刷新”更新 Refresh Token
	newRefreshToken := refreshToken  // 默认复用旧的 Refresh Token
	if remainingTime < threshold {
		// 签发新的 Refresh Token，有效期延长，比如再延长 24 小时
		newRefreshToken = tm.tokenGenerator.GenerateToken()
	}
	tokenData.RefreshToken = newRefreshToken

	// 4.生成新的 Access Token
	newAccessToken := tm.tokenGenerator.GenerateToken()
	tokenData.AccessToken = newAccessToken

	// 更新存储
	// 存储新的token
	if err1 := tm.saveTokens(ctx, tokenData); err1 != nil {
		return nil, err1
	}

	return tokenData, nil
}

// invalidateTokens 使 Token 失效
func (tm *TokenManager) invalidateTokens(ctx context.Context, accessToken, refreshToken string) error {
	if err := tm.storage.Delete(ctx, "access:"+accessToken); err != nil {
		return err
	}
	if err := tm.storage.Delete(ctx, "refresh:"+refreshToken); err != nil {
		return err
	}
	return nil
}

// saveTokens 使 Token 生效
func (tm *TokenManager) saveTokens(ctx context.Context, tokenData *TokenData) error {
	tokenData.AccessExpires = time.Now().Add(tm.accessTokenTTL)
	tokenData.RefreshExpires = time.Now().Add(tm.refreshTokenTTL)

	// 存储 Token 数据
	if err := tm.storage.Set(ctx, "access:"+tokenData.AccessToken, tokenData, tm.accessTokenTTL); err != nil {
		return err
	}

	if err := tm.storage.Set(ctx, "refresh:"+tokenData.RefreshToken, tokenData, tm.refreshTokenTTL); err != nil {
		return err
	}
	return nil
}
