// Package auth 实现后台管理员的 token 鉴权核心逻辑，复刻 PHP BuildAdmin 的
// Token 驱动（hmac 入库）与 Auth::init/login。
//
// 关键约定（来自 PHP 源码）：
//   - 客户端在 batoken 请求头携带「明文 token」；
//   - 入库前用 hmac_<algo>(token, key) 哈希，ba_token.token 仅存哈希值；
//   - 校验时对收到的 token 重新哈希再查表，避免明文 token 落库；
//   - token 类型 access=admin、refresh=admin-refresh；expire_time=0 表示永不过期；
//   - super 管理员 = 其所在分组中任一分组 rules 含 '*'。
package auth

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/rosbit/dbx"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ripemd160"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
)

// CurrentAdmin 是已认证管理员的精简视图，存入请求上下文供后续 handler 使用。
// 不含 password / salt 等敏感字段。
type CurrentAdmin struct {
	ID            int64  `json:"id"`
	Username      string `json:"username"`
	Nickname      string `json:"nickname"`
	Avatar        string `json:"avatar"`
	Email         string `json:"email"`
	Mobile        string `json:"mobile"`
	Motto         string `json:"motto"`
	Status        string `json:"status"`
	Super         bool   `json:"super"`
	LastLoginTime int64  `json:"last_login_time"`
	CreateTime    int64  `json:"create_time"`
}

const currentAdminKey = "current_admin"

// TokenHash 复刻 PHP Token Driver::getEncryptedToken：hmac_<algo>(token, key)。
// 库里只存该哈希，校验时再用同样的算法对收到的明文 token 计算后比对。
func TokenHash(token string) string {
	mac := hmac.New(ripemd160.New, []byte(config.C.Token.Key))
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}

// GenerateToken 生成 UUID v4（对齐 PHP Random::uuid）。
func GenerateToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// hashPassword 复刻 PHP encrypt_password()：md5(md5(password) . salt)，旧版存储格式。
func hashPassword(password, salt string) string {
	h1 := md5.Sum([]byte(password))
	m1 := hex.EncodeToString(h1[:])
	h2 := md5.Sum([]byte(m1 + salt))
	return hex.EncodeToString(h2[:])
}

// HashPassword 复刻 PHP hash_password()：password_hash(PASSWORD_DEFAULT)=bcrypt。
// Go 端产出 $2a$ 前缀，PHP password_verify 同样接受。
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("bcrypt hash: %w", err)
	}
	return string(b), nil
}

// verifyPassword 复刻 PHP verify_password()：$ 前缀走 bcrypt（兼容 PHP 的 $2y$ 标识），
// 否则按旧版 md5(md5(pwd).salt)+salt 比对。
func verifyPassword(password, stored, salt string) bool {
	if strings.HasPrefix(stored, "$") {
		hash := stored
		if strings.HasPrefix(hash, "$2y$") {
			// x/crypto/bcrypt 不接受 $2y 前缀，$2y 与 $2a 算法一致，仅标识差异。
			hash = "$2a$" + hash[4:]
		}
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	}
	return hashPassword(password, salt) == stored
}

func toInt64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

// normalizeRow 把 map 行内的 []byte 统一转成 string（xorm map 扫描行为）。
func normalizeRow(row map[string]interface{}) {
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
}

// ValidateToken 校验前端传入的明文 access token，返回管理员或错误。
// 逻辑复刻 PHP Auth::init()：查 ba_token(hmac) → 过期检查 → 加载 admin → 状态校验。
func ValidateToken(token string) (*CurrentAdmin, error) {
	if token == "" {
		return nil, fmt.Errorf("token required")
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", TokenHash(token))).
		List(&rows); err != nil {
		return nil, fmt.Errorf("token query: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("token invalid")
	}
	row := rows[0]
	normalizeRow(row)

	// 过期检查：expire_time=0 表示永不过期。
	expireTime := toInt64(row["expire_time"])
	if expireTime != 0 && expireTime <= time.Now().Unix() {
		return nil, fmt.Errorf("token expired")
	}
	if tokenType, _ := row["type"].(string); tokenType != config.C.Token.Type {
		return nil, fmt.Errorf("token type mismatch")
	}

	admin, err := LoadAdmin(toInt64(row["user_id"]))
	if err != nil {
		return nil, err
	}
	if admin.Status != "enable" {
		return nil, fmt.Errorf("account disabled")
	}
	return admin, nil
}

// LoadAdmin 按 id 加载管理员（剔除密码等敏感字段）。
func LoadAdmin(id int64) (*CurrentAdmin, error) {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", id)).List(&rows); err != nil {
		return nil, fmt.Errorf("load admin: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("account not exist")
	}
	row := rows[0]
	normalizeRow(row)
	a := &CurrentAdmin{
		ID:            toInt64(row["id"]),
		Username:      asString(row["username"]),
		Nickname:      asString(row["nickname"]),
		Avatar:        asString(row["avatar"]),
		Email:         asString(row["email"]),
		Mobile:        asString(row["mobile"]),
		Motto:         asString(row["motto"]),
		Status:        asString(row["status"]),
		LastLoginTime: toInt64(row["last_login_time"]),
		CreateTime:    toInt64(row["create_time"]),
	}
	a.Super = IsSuperAdmin(a.ID)
	return a, nil
}

func asString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// IsSuperAdmin 的实现见 rbac.go（按分组 rules 判定 '*'）。

// Login 复刻 PHP Auth::login + loginSuccessful。
// 校验用户名/密码（md5(md5(pwd).salt)），成功后签发 access/refresh token 并写入 ba_token，
// 更新 last_login_time / last_login_ip / 清零 login_failure。返回管理员、access token、refresh token。
func Login(username, password, clientIP string, keep bool) (*CurrentAdmin, string, string, error) {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("username", username)).List(&rows); err != nil {
		return nil, "", "", fmt.Errorf("query admin: %w", err)
	}
	if len(rows) == 0 {
		return nil, "", "", fmt.Errorf("username is incorrect")
	}
	row := rows[0]
	normalizeRow(row)
	adminID := toInt64(row["id"])
	now := time.Now().Unix()

	if asString(row["status"]) != "enable" {
		return nil, "", "", fmt.Errorf("account disabled")
	}
	// 失败次数闸门（PHP Auth::login 的 admin_login_retry 检查）：
	// 只在「配了上限」且「有过登录记录」时生效；距上次登录失败超过 24h 先清零重计。
	retry := config.C.Admin.LoginRetry
	gateReset, gateBlocked := adminLoginGate(retry, toInt64(row["login_failure"]), toInt64(row["last_login_time"]), now)
	if gateReset {
		if _, err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", adminID)).
			Update(map[string]interface{}{"login_failure": 0}); err != nil {
			return nil, "", "", fmt.Errorf("reset login_failure: %w", err)
		}
	}
	if gateBlocked {
		return nil, "", "", fmt.Errorf("Please try again after 1 day")
	}

	storedPwd, _ := row["password"].(string)
	salt, _ := row["salt"].(string)
	if !verifyPassword(password, storedPwd, salt) {
		// PHP loginFailed：失败次数 +1 并刷新 last_login_time/last_login_ip，
		// 下一次请求就会走进上面的闸门（Go 之前只在成功时清零，等于可以无限爆破）。
		adminLoginFailed(adminID, clientIP, now)
		return nil, "", "", fmt.Errorf("password is incorrect")
	}

	admin, err := LoadAdmin(adminID)
	if err != nil {
		return nil, "", "", err
	}

	// 单处登录它处失效（复刻 PHP buildadmin.admin_sso）：清除该管理员全部旧 token。
	if config.C.Token.SSO {
		if err := dbx.XStmt(db.TokenTable()).
			Where(dbx.Eq("user_id", admin.ID), dbx.In("type", config.C.Token.Type, config.C.Token.Type+"-refresh")).
			Delete(&dummyBean{}); err != nil {
			return nil, "", "", fmt.Errorf("sso clear tokens: %w", err)
		}
	}

	access := GenerateToken()
	if err := dbx.XStmt(db.TokenTable()).Insert(map[string]interface{}{
		"token":       TokenHash(access),
		"type":        config.C.Token.Type,
		"user_id":     admin.ID,
		"create_time": now,
		"expire_time": now + int64(config.C.Token.Expire),
	}); err != nil {
		return nil, "", "", fmt.Errorf("save token: %w", err)
	}

	refresh := ""
	if keep {
		refresh = GenerateToken()
		if err := dbx.XStmt(db.TokenTable()).Insert(map[string]interface{}{
			"token":       TokenHash(refresh),
			"type":        config.C.Token.Type + "-refresh",
			"user_id":     admin.ID,
			"create_time": now,
			"expire_time": now + int64(config.C.Token.RefreshExpire),
		}); err != nil {
			return nil, "", "", fmt.Errorf("save refresh token: %w", err)
		}
	}

	// 更新登录信息（复刻 loginSuccessful：last_login_time/last_login_ip/清零失败次数）。
	if _, err := dbx.XStmt(db.T("admin")).
		Where(dbx.Eq("id", admin.ID)).
		Update(map[string]interface{}{
			"last_login_time": now,
			"last_login_ip":   clientIP,
			"login_failure":   0,
		}); err != nil {
		return nil, "", "", fmt.Errorf("update login info: %w", err)
	}
	return admin, access, refresh, nil
}

// adminLoginGate 是 PHP Auth::login 里 admin_login_retry 那段判定的纯函数形式。
// retry<=0（不限制）或该账号从未登录过时闸门不生效；
// 返回 reset=失败计数已满 24h 应清零重计、blocked=清零后仍达上限（本轮不再接受密码校验）。
func adminLoginGate(retry int, failure, lastLoginTime, now int64) (reset, blocked bool) {
	if retry <= 0 || lastLoginTime <= 0 {
		return false, false
	}
	if failure > 0 && now-lastLoginTime >= 86400 {
		return true, false
	}
	return false, failure >= int64(retry)
}

// adminLoginFailed 复刻 PHP Auth::loginFailed：失败次数 +1，并刷新 last_login_time/last_login_ip。
// 与 userLoginFailed（会员侧，PHP 同一段逻辑）一致，重新读一次当前值再写，避免并发下把计数写少。
func adminLoginFailed(adminID int64, clientIP string, now int64) {
	if adminID == 0 {
		return
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", adminID)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return
	}
	normalizeRow(rows[0])
	_, _ = dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", adminID)).Update(map[string]interface{}{
		"login_failure":   toInt64(rows[0]["login_failure"]) + 1,
		"last_login_time": now,
		"last_login_ip":   clientIP,
	})
}

// Logout 退出登录：删除该管理员的全部 token（用于禁用/删除管理员等强制下线场景；
// 普通登出走 DeleteToken + DeleteRefreshToken，对齐 PHP reset() 只删当前 token）。
func Logout(admin *CurrentAdmin) error {
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("user_id", admin.ID)).
		Delete(&dummyBean{}); err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	return nil
}

// DeleteToken 按明文 token 删除单条登录态（PHP Token::delete）。
func DeleteToken(token string) error {
	if token == "" {
		return nil
	}
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", TokenHash(token))).
		Delete(&dummyBean{}); err != nil {
		return fmt.Errorf("delete token: %w", err)
	}
	return nil
}

// DeleteRefreshToken 复刻 PHP Logout 里对显式 refreshToken 的删除：
// 仅当该 token 归属当前管理员且类型为 <type>-refresh 时删除，否则忽略。
func DeleteRefreshToken(adminID int64, refreshToken string) {
	if refreshToken == "" {
		return
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", TokenHash(refreshToken))).
		Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return
	}
	normalizeRow(rows[0])
	if toInt64(rows[0]["user_id"]) != adminID {
		return
	}
	if asString(rows[0]["type"]) != config.C.Token.Type+"-refresh" {
		return
	}
	_ = dbx.XStmt(db.TokenTable()).Where(dbx.Eq("token", TokenHash(refreshToken))).Delete(&dummyBean{})
}

// dummyBean 仅用于满足 dbx.Delete 的 bean 参数；表名已由 XStmt 显式指定。
type dummyBean struct{}

// DeleteTokensOf 删除若干管理员的全部 token（删除管理员时清理，避免留下可用的孤儿 token）。
func DeleteTokensOf(adminIDs []interface{}) error {
	if len(adminIDs) == 0 {
		return nil
	}
	return dbx.XStmt(db.TokenTable()).Where(dbx.In("user_id", adminIDs...)).Delete(&dummyBean{})
}

// ---- 请求上下文（fiber.Locals）----

// SetCurrentAdmin 把已认证管理员存入请求上下文。
func SetCurrentAdmin(c fiber.Ctx, a *CurrentAdmin) {
	c.Locals(currentAdminKey, a)
}

// 请求携带的原始 token 也入 ctx：登出时要按 PHP 语义只删「本次请求用的那条」。
const requestTokenKey = "request_token"

// SetRequestToken 记录本次请求携带的明文 access token。
func SetRequestToken(c fiber.Ctx, token string) {
	c.Locals(requestTokenKey, token)
}

// RequestTokenFromCtx 取出本次请求携带的明文 access token。
func RequestTokenFromCtx(c fiber.Ctx) string {
	s, _ := c.Locals(requestTokenKey).(string)
	return s
}

// CurrentAdminFromCtx 从请求上下文取出已认证管理员。
func CurrentAdminFromCtx(c fiber.Ctx) (*CurrentAdmin, bool) {
	if v := c.Locals(currentAdminKey); v != nil {
		if a, ok := v.(*CurrentAdmin); ok {
			return a, true
		}
	}
	return nil, false
}

// ClientIP 从请求中提取客户端 IP（优先 X-Forwarded-For，对齐 PHP request()->ip()）。
func ClientIP(c fiber.Ctx) string {
	if addr := c.Get("X-Forwarded-For"); addr != "" {
		if idx := strings.IndexByte(addr, ','); idx >= 0 {
			return strings.TrimSpace(addr[:idx])
		}
		return strings.TrimSpace(addr)
	}
	// fiber.IP() 返回 RemoteAddr，可能是 "ip:port"，去掉端口。
	ip := c.IP()
	if host, _, err := net.SplitHostPort(ip); err == nil {
		return host
	}
	return ip
}
