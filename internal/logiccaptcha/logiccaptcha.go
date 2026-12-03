// Package logiccaptcha 复刻 PHP extend/ba/Captcha 的「逻辑验证码」：
// 4 位随机码入库 ba_captcha（key=md5 混淆串），供 Ems 邮件验证码、注册/找回流程校验。
// 图像渲染部分（entry 的 GD 绘图）另见 controller/api 的 Captcha 端点。
//
// 与 PHP 逐位对齐的点：
//   - authCode = substr(md5(seKey),5,8) + substr(md5(str),8,10) + id → md5 → 前 len 位；
//   - seKey 固定 'BuildAdmin'（PHP 默认配置，未暴露到后台）；
//   - check 时把用户输入大写后参与 authCode(…, 32) 比对；过期删除、验证成功删除（reset）。
package logiccaptcha

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
)

const (
	// 对齐 PHP 常量
	LogicLen   = 32 // 逻辑验证码 code 长度
	GraphicLen = 30 // 图形验证码 code 长度

	seKey = "BuildAdmin"

	expireSeconds = 600
)

// authCode 复刻 PHP Captcha::authCode()。
func authCode(str, id string, length int) string {
	key := substr(md5hex(seKey), 5, 8)
	strPart := substr(md5hex(str), 8, 10)
	full := md5hex(key + strPart + id)
	return substr(full, 0, length)
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func substr(s string, start, length int) string {
	if start >= len(s) {
		return ""
	}
	end := start + length
	if end > len(s) {
		end = len(s)
	}
	return s[start:end]
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Create 为标识 id 生成一个 length 位数字码（覆盖旧记录），返回明文码（供发邮件）。
func Create(id string, captcha string) (string, error) {
	if err := Delete(id); err != nil {
		return "", err
	}
	if captcha == "" {
		var err error
		captcha, err = RandomDigits(4)
		if err != nil {
			return "", err
		}
	}
	now := time.Now().Unix()
	err := dbx.XStmt(db.T("captcha")).Insert(map[string]interface{}{
		"key":         authCode(seKey, id, LogicLen),
		"code":        authCode(captcha, id, LogicLen),
		"captcha":     captcha,
		"create_time": now,
		"expire_time": now + expireSeconds,
	})
	if err != nil {
		return "", fmt.Errorf("save captcha: %w", err)
	}
	return captcha, nil
}

// CreateGraphic 为图形验证码创建 4 位字符码（codeSet 与 PHP api Common::captcha 配置一致：123456789），
// 校验走 Check 的图形长度分支（code 长度 30）。
func CreateGraphic(id string) (string, error) {
	if err := Delete(id); err != nil {
		return "", err
	}
	code, err := RandomGraphicCode()
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	if err := dbx.XStmt(db.T("captcha")).Insert(map[string]interface{}{
		"key":         authCode(seKey, id, LogicLen),
		"code":        authCode(code, id, GraphicLen),
		"captcha":     code,
		"create_time": now,
		"expire_time": now + expireSeconds,
	}); err != nil {
		return "", fmt.Errorf("save graphic captcha: %w", err)
	}
	return code, nil
}

// Check 校验 id 标识下的验证码（大小写不敏感，成功即删除，对齐 PHP reset=true）。
func Check(code, id string) bool {
	if code == "" || id == "" {
		return false
	}
	key := authCode(seKey, id, LogicLen)
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("captcha")).Where(dbx.Eq("key", key)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return false
	}
	row := rows[0]
	stored := str(row["code"]) // MySQL varchar 经 map 扫描是 []byte，直接类型断言会拿空串
	if len(stored) != LogicLen && len(stored) != GraphicLen {
		return false
	}
	if exp := toI64(row["expire_time"]); exp != 0 && exp < time.Now().Unix() {
		_ = deleteByKey(key)
		return false
	}
	// PHP 对图形码按 30、逻辑码按 32 计算比对值
	for _, ln := range []int{LogicLen, GraphicLen} {
		if ln == len(stored) && authCode(strings.ToUpper(code), id, ln) == stored {
			_ = deleteByKey(key)
			return true
		}
	}
	return false
}

// GetData 返回 id 下未过期的验证码数据（Ems 用于 60s 频控判断），无则 nil。
func GetData(id string) map[string]interface{} {
	key := authCode(seKey, id, LogicLen)
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("captcha")).Where(dbx.Eq("key", key)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return nil
	}
	row := rows[0]
	if exp := toI64(row["expire_time"]); exp != 0 && exp < time.Now().Unix() {
		return nil
	}
	return row
}

// Delete 删除 id 对应的验证码记录。
func Delete(id string) error {
	return deleteByKey(authCode(seKey, id, LogicLen))
}

func deleteByKey(key string) error {
	return dbx.XStmt(db.T("captcha")).Where(dbx.Eq("key", key)).Delete(&bean{})
}

// PurgeExpired 启动/调用时清理过期验证码（PHP 构造函数同款动作）。
func PurgeExpired() {
	if err := dbx.XStmt(db.T("captcha")).Where(dbx.Op("expire_time", "<", time.Now().Unix())).Delete(&bean{}); err != nil {
		log.Printf("WARN: purge expired captcha: %v", err)
	}
}

type bean struct{}

func toI64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		return parseInt(string(x))
	case string:
		return parseInt(x)
	}
	return 0
}

func parseInt(s string) int64 {
	var n int64
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// Init 挂载配置无关的进程级动作（当前仅清理过期记录）。
func Init() {
	if config.C == nil {
		return
	}
	PurgeExpired()
}

func str(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}
