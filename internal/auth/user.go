package auth

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/rosbit/dbx"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
)

// 会员 token 类型（复刻 PHP app\common\library\Auth::TOKEN_TYPE）。
const (
	UserTokenType        = "user"
	UserRefreshTokenType = "user-refresh"
)

// CurrentUser 是已登录会员的精简视图，字段集合对齐 PHP Auth::$allowFields。
// 不含 password / salt / update_time 等敏感或内部字段。
type CurrentUser struct {
	ID            int64  `json:"id"`
	GroupID       int64  `json:"group_id"`
	Username      string `json:"username"`
	Nickname      string `json:"nickname"`
	Email         string `json:"email"`
	Mobile        string `json:"mobile"`
	Avatar        string `json:"avatar"`
	Gender        int64  `json:"gender"`
	Birthday      string `json:"birthday"`
	Money         string `json:"money"` // 元（库里以「分」存储）
	Score         int64  `json:"score"`
	Motto         string `json:"motto"`
	Status        string `json:"status"`
	JoinTime      int64  `json:"join_time"`
	LastLoginTime int64  `json:"last_login_time"`
	LastLoginIP   string `json:"last_login_ip"`

	// 下面两项不输出到 JSON，只供内部逻辑使用。
	MoneyCents    int64  `json:"-"`
	JoinIP        string `json:"-"`
	GroupName     string `json:"-"`
	MemberGcode   string `json:"-"`
	MemberGname   string `json:"-"`
	LoginFailure  int64  `json:"-"`
	PasswordHash  string `json:"-"`
	PasswordSalt  string `json:"-"`
	CreateTimeRaw int64  `json:"-"`
}

const currentUserKey = "current_user"

// ── 校验规则（对齐 PHP app/api/validate/User.php） ──

var (
	userUsernameRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{2,15}$`)
	userMobileRE   = regexp.MustCompile(`^1[3-9]\d{9}$`)
	userEmailRE    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	userPhoneInTxt = regexp.MustCompile(`1[3-9]\d{9}`)
)

// ValidUsername 判断是否符合会员用户名规则：字母开头，3~16 位字母数字下划线。
func ValidUsername(s string) bool { return userUsernameRE.MatchString(s) }

// ValidMobile 判断是否为大陆手机号。
func ValidMobile(s string) bool { return userMobileRE.MatchString(s) }

// ValidEmail 判断邮箱格式。
func ValidEmail(s string) bool { return userEmailRE.MatchString(s) }

// ValidUserPassword 复刻 PHP 规则 `^(?!.*[&<>"'\n\r]).{6,32}$`。
// Go 的 regexp 不支持负向前瞻，这里手写等价判断（按字符数计，和 PHP 的 .{6,32} 一致）。
func ValidUserPassword(s string) bool {
	n := len([]rune(s))
	if n < 6 || n > 32 {
		return false
	}
	return !strings.ContainsAny(s, "&<>\"'\n\r")
}

// CentsToYuan 把「分」格式化成两位小数的「元」字符串（复刻 bcdiv(v,100,2)，截断不进位）。
func CentsToYuan(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// YuanToCents 把「元」（字符串或数字）转成「分」。
// 字符串走精确的十进制解析（避免浮点误差），数字按四舍五入到分。
func YuanToCents(v interface{}) int64 {
	s := strings.TrimSpace(asString(v))
	if s == "" {
		switch x := v.(type) {
		case float64:
			return int64(math.Round(x * 100))
		case int64:
			return x * 100
		case int:
			return int64(x) * 100
		}
		return 0
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	parts := strings.SplitN(s, ".", 2)
	yuan, _ := strconv.ParseInt(parts[0], 10, 64)
	var cents int64
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) > 2 {
			frac = frac[:2]
		}
		for len(frac) < 2 {
			frac += "0"
		}
		cents, _ = strconv.ParseInt(frac, 10, 64)
	}
	total := yuan*100 + cents
	if neg {
		total = -total
	}
	return total
}

// LoadUser 按 id 加载会员（含 group / member_group 的名称）。
func LoadUser(id int64) (*CurrentUser, error) {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("user")).
		Where(dbx.Eq("id", id)).
		Limit(1).List(&rows)
	if err != nil {
		return nil, fmt.Errorf("load user: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("account not exist")
	}
	row := rows[0]
	normalizeRow(row)

	u := &CurrentUser{
		ID:            toInt64(row["id"]),
		GroupID:       toInt64(row["group_id"]),
		Username:      asString(row["username"]),
		Nickname:      asString(row["nickname"]),
		Email:         asString(row["email"]),
		Mobile:        asString(row["mobile"]),
		Avatar:        asString(row["avatar"]),
		Gender:        toInt64(row["gender"]),
		Birthday:      asString(row["birthday"]),
		MoneyCents:    toInt64(row["money"]),
		Score:         toInt64(row["score"]),
		Motto:         asString(row["motto"]),
		Status:        asString(row["status"]),
		JoinTime:      toInt64(row["join_time"]),
		JoinIP:        asString(row["join_ip"]),
		LastLoginTime: toInt64(row["last_login_time"]),
		LastLoginIP:   asString(row["last_login_ip"]),
		LoginFailure:  toInt64(row["login_failure"]),
		PasswordHash:  asString(row["password"]),
		PasswordSalt:  asString(row["salt"]),
		CreateTimeRaw: toInt64(row["create_time"]),
	}
	u.Money = CentsToYuan(u.MoneyCents)
	u.fillRelations()
	return u, nil
}

// fillRelations 补 group.name（对应 PHP 的 with(['group'])）。
// BuildAdmin 的 user 表没有 level 列，yeast 官网的 member_group 关联段已随业务移除。
func (u *CurrentUser) fillRelations() {
	if u.GroupID > 0 {
		var rows []map[string]interface{}
		if err := dbx.XStmt(db.T("user_group")).Where(dbx.Eq("id", u.GroupID)).Limit(1).List(&rows); err == nil && len(rows) > 0 {
			normalizeRow(rows[0])
			u.GroupName = asString(rows[0]["name"])
		}
	}
}

// ValidateUserToken 校验会员 access token（type=user）。
// 复刻 PHP Auth::init()：查 ba_token(hmac) → 过期检查 → 加载 ba_user → status 校验。
func ValidateUserToken(token string) (*CurrentUser, error) {
	if token == "" {
		return nil, fmt.Errorf("token required")
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", TokenHash(token))).
		Limit(1).List(&rows); err != nil {
		return nil, fmt.Errorf("token query: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("token invalid")
	}
	row := rows[0]
	normalizeRow(row)

	if exp := toInt64(row["expire_time"]); exp != 0 && exp <= time.Now().Unix() {
		return nil, fmt.Errorf("token expired")
	}
	if t := asString(row["type"]); t != UserTokenType {
		return nil, fmt.Errorf("token type mismatch")
	}
	u, err := LoadUser(toInt64(row["user_id"]))
	if err != nil {
		return nil, err
	}
	if u.Status != "enable" {
		return nil, fmt.Errorf("account disabled")
	}
	return u, nil
}

// findUserByAccount 按「手机号 → 邮箱 → 用户名」的顺序定位会员，复刻 PHP Auth::login 的账户类型判断。
func findUserByAccount(account string) (map[string]interface{}, error) {
	field := ""
	switch {
	case ValidMobile(account):
		field = "mobile"
	case ValidEmail(account):
		field = "email"
	case ValidUsername(account):
		field = "username"
	default:
		return nil, fmt.Errorf("Account not exist")
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("user")).
		Where(dbx.Eq(field, account)).
		Limit(1).List(&rows); err != nil {
		return nil, fmt.Errorf("query user: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("Account not exist")
	}
	normalizeRow(rows[0])
	return rows[0], nil
}

// UserLogin 复刻 PHP Auth::login。
// 返回会员、access token、refresh token（keep=false 时为空串）。
func UserLogin(account, password, clientIP string, keep bool) (*CurrentUser, string, string, error) {
	row, err := findUserByAccount(account)
	if err != nil {
		return nil, "", "", err
	}
	uid := toInt64(row["id"])
	if asString(row["status"]) == "disable" {
		return nil, "", "", fmt.Errorf("Account disabled")
	}

	now := time.Now().Unix()
	retry := config.C.Member.LoginRetry
	lastLogin := toInt64(row["last_login_time"])
	failure := toInt64(row["login_failure"])
	if retry > 0 && lastLogin > 0 {
		// 距上次失败超过 1 天则清零重计（PHP: time() - last_login_time >= 86400）
		if failure > 0 && now-lastLogin >= 86400 {
			_, _ = dbx.XStmt(db.T("user")).Where(dbx.Eq("id", uid)).
				Update(map[string]interface{}{"login_failure": 0})
			failure = 0
		}
		if failure >= int64(retry) {
			return nil, "", "", fmt.Errorf("Please try again after 1 day")
		}
	}

	if !verifyPassword(password, asString(row["password"]), asString(row["salt"])) {
		userLoginFailed(uid, clientIP, now)
		return nil, "", "", fmt.Errorf("Password is incorrect")
	}

	// 单处登录：清掉该会员已有的 access / refresh token。
	if config.C.Member.SSO {
		clearUserTokens(uid)
	}

	access := GenerateToken()
	if err := insertToken(access, UserTokenType, uid, now, config.C.Member.TokenExpire); err != nil {
		return nil, "", "", err
	}

	refresh := ""
	if keep {
		refresh = GenerateToken()
		if err := insertToken(refresh, UserRefreshTokenType, uid, now, config.C.Member.RefreshExpire); err != nil {
			return nil, "", "", err
		}
	}

	// loginSuccessful：清零失败次数、更新登录时间/IP。
	if _, err := dbx.XStmt(db.T("user")).Where(dbx.Eq("id", uid)).Update(map[string]interface{}{
		"login_failure":   0,
		"last_login_time": now,
		"last_login_ip":   clientIP,
	}); err != nil {
		return nil, "", "", fmt.Errorf("update login info: %w", err)
	}

	u, err := LoadUser(uid)
	if err != nil {
		return nil, "", "", err
	}
	return u, access, refresh, nil
}

// UserRegister 复刻 PHP Auth::register（不含验证码校验，验证码由 controller 负责）。
func UserRegister(username, password, mobile, email, clientIP string) (*CurrentUser, string, error) {
	if !ValidUsername(username) {
		return nil, "", fmt.Errorf("Please input correct username")
	}
	if password == "" {
		password = randomAlnum(16)
	}
	if !ValidUserPassword(password) {
		return nil, "", fmt.Errorf("Please input correct password")
	}
	if email != "" && !ValidEmail(email) {
		return nil, "", fmt.Errorf("email format error")
	}
	if mobile != "" && !ValidMobile(mobile) {
		return nil, "", fmt.Errorf("mobile format error")
	}
	if userFieldExists("username", username, 0) {
		return nil, "", fmt.Errorf("username already exists")
	}
	if email != "" && userFieldExists("email", email, 0) {
		return nil, "", fmt.Errorf("email already exists")
	}
	if mobile != "" && userFieldExists("mobile", mobile, 0) {
		return nil, "", fmt.Errorf("mobile already exists")
	}

	now := time.Now().Unix()
	hash, err := HashUserPassword(password)
	if err != nil {
		return nil, "", err
	}
	data := map[string]interface{}{
		"group_id":        1,
		"username":        username,
		"nickname":        maskMobileInText(username),
		"email":           email,
		"mobile":          mobile,
		"password":        hash,
		"join_ip":         clientIP,
		"join_time":       now,
		"last_login_ip":   clientIP,
		"last_login_time": now,
		"login_failure":   0,
		"status":          "enable",
		"create_time":     now,
		"update_time":     now,
	}
	if _, err := dbx.DB.Exec(
		"INSERT INTO "+db.T("user")+" (group_id,username,nickname,email,mobile,password,join_ip,join_time,last_login_ip,last_login_time,login_failure,status,create_time,update_time) "+
			"VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		data["group_id"], username, data["nickname"], email, mobile, hash,
		clientIP, now, clientIP, now, 0, "enable", now, now,
	); err != nil {
		return nil, "", fmt.Errorf("create user: %w", err)
	}

	row, err := findUserByAccount(username)
	if err != nil {
		return nil, "", err
	}
	uid := toInt64(row["id"])
	token := GenerateToken()
	if err := insertToken(token, UserTokenType, uid, now, config.C.Member.TokenExpire); err != nil {
		return nil, "", err
	}
	u, err := LoadUser(uid)
	if err != nil {
		return nil, "", err
	}
	return u, token, nil
}

// UserLogout 退出登录：删除当前 access token 与客户端回传的 refresh token。
// 对齐 PHP User::logout（先 Token::delete(refreshToken)，再 auth->logout() 删当前 token）。
func UserLogout(userID int64, accessToken, refreshToken string) error {
	if refreshToken != "" {
		_ = deleteToken(refreshToken)
	}
	if accessToken != "" {
		_ = deleteToken(accessToken)
		return nil
	}
	// 没带 access token 时兜底清掉该会员的 access token，避免留下可用凭证。
	return dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("user_id", userID)).
		Where(dbx.Eq("type", UserTokenType)).
		Delete(&dummyBean{})
}

// ResetUserPassword 重置密码（复刻 User::resetPassword：重新生成盐）。
func ResetUserPassword(uid int64, newPassword string) error {
	hash, err := HashUserPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = dbx.XStmt(db.T("user")).Where(dbx.Eq("id", uid)).Update(map[string]interface{}{
		"password":    hash,
		"update_time": time.Now().Unix(),
	})
	return err
}

// CheckUserPassword 校验会员当前密码（复刻 Auth::checkPassword）。
func CheckUserPassword(u *CurrentUser, password string) bool {
	return u != nil && verifyPassword(password, u.PasswordHash, u.PasswordSalt)
}

// ChangeUserPassword 校验旧密码并重置为新密码。
func ChangeUserPassword(u *CurrentUser, oldPassword, newPassword string) error {
	if !CheckUserPassword(u, oldPassword) {
		return fmt.Errorf("Old password error")
	}
	if !ValidUserPassword(newPassword) {
		return fmt.Errorf("Please input correct password")
	}
	return ResetUserPassword(u.ID, newPassword)
}

// ── 内部工具 ──

// HashUserPassword 供后台新增/重置会员密码时复用（PHP hash_password → bcrypt，v2.2.2 起 salt 废弃）。
func HashUserPassword(password string) (string, error) {
	return HashPassword(password)
}

// RandomAlnum 生成 n 位字母数字随机串（会员密码盐、随机密码）。
func RandomAlnum(n int) string { return randomAlnum(n) }

func userLoginFailed(uid int64, clientIP string, now int64) {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("user")).Where(dbx.Eq("id", uid)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return
	}
	normalizeRow(rows[0])
	failure := toInt64(rows[0]["login_failure"]) + 1
	_, _ = dbx.XStmt(db.T("user")).Where(dbx.Eq("id", uid)).Update(map[string]interface{}{
		"login_failure":   failure,
		"last_login_time": now,
		"last_login_ip":   clientIP,
	})
}

func insertToken(token, tokenType string, uid, now int64, expire int) error {
	expireTime := int64(0)
	if expire > 0 {
		expireTime = now + int64(expire)
	}
	return dbx.XStmt(db.TokenTable()).Insert(map[string]interface{}{
		"token":       TokenHash(token),
		"type":        tokenType,
		"user_id":     uid,
		"create_time": now,
		"expire_time": expireTime,
	})
}

func deleteToken(token string) error {
	return dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", TokenHash(token))).
		Delete(&dummyBean{})
}

func clearUserTokens(uid int64) {
	_ = dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("user_id", uid)).
		Where(dbx.In("type", UserTokenType, UserRefreshTokenType)).
		Delete(&dummyBean{})
}

// userFieldExists 判断某个唯一字段是否已被占用（selfID>0 时排除自己）。
func userFieldExists(field, value string, selfID int64) bool {
	if value == "" {
		return false
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("user")).Where(dbx.Eq(field, value)).Limit(1).List(&rows); err != nil {
		return false
	}
	if len(rows) == 0 {
		return false
	}
	return selfID == 0 || toInt64(rows[0]["id"]) != selfID
}

// maskMobileInText 把文本中出现的手机号中间四位替换为 *（PHP register 的 nickname 处理）。
func maskMobileInText(s string) string {
	return userPhoneInTxt.ReplaceAllStringFunc(s, func(m string) string {
		return m[:3] + "****" + m[7:]
	})
}

const alnumChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func randomAlnum(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(alnumChars)))
	for i := range b {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			b[i] = alnumChars[i%len(alnumChars)]
			continue
		}
		b[i] = alnumChars[idx.Int64()]
	}
	return string(b)
}

// ── 请求上下文 ──

// SetCurrentUser 把已登录会员存入请求上下文。
func SetCurrentUser(c fiber.Ctx, u *CurrentUser) {
	c.Locals(currentUserKey, u)
}

// CurrentUserFromCtx 从请求上下文取出已登录会员。
func CurrentUserFromCtx(c fiber.Ctx) (*CurrentUser, bool) {
	if v := c.Locals(currentUserKey); v != nil {
		if u, ok := v.(*CurrentUser); ok {
			return u, true
		}
	}
	return nil, false
}

// DeleteUserRefreshToken 删除会员的 refresh token（归属与类型校验同 admin 侧）。
func DeleteUserRefreshToken(uid int64, refreshToken string) {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", TokenHash(refreshToken))).
		Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return
	}
	normalizeRow(rows[0])
	if toInt64(rows[0]["user_id"]) != uid || asString(rows[0]["type"]) != UserRefreshTokenType {
		return
	}
	_ = deleteToken(refreshToken)
}

// DeleteUserTokens 删除若干会员的全部「会员」token（后台删除会员时清理）。
// 与 DeleteTokensOf（管理员）的区别：token 表管理员/会员共用，必须限定
// type in (user, user-refresh)，否则会误删同 id 管理员的登录 token。
func DeleteUserTokens(userIDs []interface{}) error {
	if len(userIDs) == 0 {
		return nil
	}
	return dbx.XStmt(db.TokenTable()).
		Where(dbx.In("user_id", userIDs...)).
		Where(dbx.In("type", UserTokenType, UserRefreshTokenType)).
		Delete(&dummyBean{})
}
