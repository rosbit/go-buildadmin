package admin

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"go-buildadmin/internal/auth"
)

// hashPassword 复刻 PHP encrypt_password()：md5(md5(password) . salt)。
func hashPassword(password, salt string) string {
	h1 := md5.Sum([]byte(password))
	m1 := hex.EncodeToString(h1[:])
	h2 := md5.Sum([]byte(m1 + salt))
	return hex.EncodeToString(h2[:])
}

// randomSalt 生成指定长度的字母数字盐值（对齐 PHP Random::build('alnum', n)）。
func randomSalt(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand 失败概率极低；失败时退化为固定串，不影响主流程。
		return "0000000000000000"
	}
	out := make([]byte, n)
	for i, b := range buf {
		out[i] = chars[int(b)%len(chars)]
	}
	return string(out)
}

// BeforeInsertAdmin 新增管理员前：校验用户名必填，密码走 PHP hash_password()（bcrypt）。
// salt 列已在 v2.2.2 标记废弃，不再写入。
func BeforeInsertAdmin(item map[string]interface{}) error {
	username, _ := item["username"].(string)
	if username == "" {
		return fmt.Errorf("username required")
	}
	if pwd, _ := item["password"].(string); pwd != "" {
		hash, err := auth.HashPassword(pwd)
		if err != nil {
			return err
		}
		item["password"] = hash
		delete(item, "salt")
	}
	return nil
}

// BeforeUpdateAdmin 编辑管理员前：仅当传入新密码时重新 bcrypt 哈希。
func BeforeUpdateAdmin(item map[string]interface{}) error {
	pwd, _ := item["password"].(string)
	if pwd == "" {
		delete(item, "password")
		delete(item, "salt")
		return nil
	}
	hash, err := auth.HashPassword(pwd)
	if err != nil {
		return err
	}
	item["password"] = hash
	delete(item, "salt")
	return nil
}
