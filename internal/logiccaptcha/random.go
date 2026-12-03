package logiccaptcha

import (
	"crypto/rand"
	"math/big"
)

// RandomDigits 生成 n 位数字码（Ems 邮件验证码，PHP 侧同形态）。
func RandomDigits(n int) (string, error) {
	const digits = "0123456789"
	return randomFrom(digits, n)
}

// RandomGraphicCode 生成 4 位图形码，字符集合对齐 PHP api Common::captcha 配置 '123456789'。
func RandomGraphicCode() (string, error) {
	const codeSet = "123456789"
	return randomFrom(codeSet, 4)
}

func randomFrom(charset string, n int) (string, error) {
	out := make([]byte, n)
	max := big.NewInt(int64(len(charset)))
	for i := range out {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = charset[idx.Int64()]
	}
	return string(out), nil
}
