package api

import (
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/logiccaptcha"
	"go-buildadmin/internal/response"
)

// Overview 账户概览（GET /api/account/overview）：近 7 天积分/余额变动序列（前端 echarts）。
func Overview(c *xf.Context) error {
	user, _ := auth.CurrentUserFromCtx(c)
	sevenDays := dayStart(time.Now().AddDate(0, 0, -6))
	score := make([]int64, 7)
	money := make([]string, 7)
	days := make([]string, 7)
	for i := 0; i < 7; i++ {
		start := sevenDays + int64(i)*86400
		end := start + 86399
		days[i] = time.Unix(start, 0).Format("2006-01-02")
		score[i] = sumLog(user.ID, db.T("user_score_log"), "score", start, end)
		money[i] = auth.CentsToYuan(sumLog(user.ID, db.T("user_money_log"), "money", start, end))
	}
	return response.Success(c, map[string]interface{}{
		"days":  days,
		"score": score,
		"money": money,
	})
}

// dayStart 本地时区当天零点（PHP strtotime("today")）。
func dayStart(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location()).Unix()
}

func sumLog(uid int64, table, col string, start, end int64) int64 {
	var rows []map[string]interface{}
	err := dbx.XStmt(table).
		Where(dbx.Eq("user_id", uid), dbx.Op("create_time", ">=", start), dbx.Op("create_time", "<=", end)).
		List(&rows)
	if err != nil {
		return 0
	}
	var sum int64
	for _, r := range rows {
		sum += int64From(r[col])
	}
	return sum
}

// Profile 会员资料（GET/POST /api/account/profile）。GET 返回可用验证方式；
// POST 更新 avatar/username/nickname/gender/birthday/motto。
func Profile(c *xf.Context) error {
	user, _ := auth.CurrentUserFromCtx(c)
	if !strings.EqualFold(c.Method(), "POST") {
		return response.Success(c, map[string]interface{}{
			"accountVerificationType": accountVerificationType(),
		})
	}
	var p map[string]interface{}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	item := map[string]interface{}{}
	for _, k := range []string{"avatar", "nickname", "gender", "birthday", "motto"} {
		if v, ok := p[k]; ok {
			item[k] = v
		}
	}
	// username 允许改（PHP validate scene edit 含 regex+unique），但不允许改空
	if u, ok := p["username"].(string); ok && u != "" {
		if !auth.ValidUsername(u) {
			return response.Fail(c, "Please input correct username")
		}
		if u != user.Username && userFieldTaken("username", u, user.ID) {
			return response.Fail(c, "username already exists")
		}
		item["username"] = u
	}
	if u, ok := p["username"].(string); ok && u == "" {
		return response.Fail(c, "Please input correct username")
	}
	if av, ok := item["avatar"].(string); ok {
		item["avatar"] = strings.TrimSpace(av)
	}
	if bd, ok := item["birthday"].(string); ok && strings.TrimSpace(bd) == "" {
		item["birthday"] = nil
	}
	if len(item) == 0 {
		return response.Fail(c, "Parameter error")
	}
	item["update_time"] = time.Now().Unix()
	if _, err := dbx.XStmt(db.T("user")).Where(dbx.Eq("id", user.ID)).Update(item); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Data updated successfully~", nil)
}

func userFieldTaken(field, value string, selfID int64) bool {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("user")).Where(dbx.Eq(field, value)).Limit(1).List(&rows)
	if err != nil || len(rows) == 0 {
		return false
	}
	return int64From(rows[0]["id"]) != selfID
}

// Verification 通过邮箱验证码换取 accountVerificationToken（POST /api/account/verification）。
// 复刻 PHP：校验 email-pass 场景的 4 位码（key=当前邮箱+"user_email_verify"），
// 成功后写一条 type=<email|mobile>-pass 的 token（600s）。
func Verification(c *xf.Context) error {
	user, _ := auth.CurrentUserFromCtx(c)
	var p struct {
		Type    string `json:"type"`
		Captcha string `json:"captcha"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if p.Type != "email" {
		// 短信模块不适用 Go 版（PHP 开放版同样只有 email）
		return response.Fail(c, "Parameter error")
	}
	if !logiccaptcha.Check(p.Captcha, user.Email+"user_email_verify") {
		return response.Fail(c, "Please enter the correct verification code")
	}
	uuid := auth.GenerateToken()
	now := time.Now().Unix()
	if err := dbx.XStmt(db.TokenTable()).Insert(map[string]interface{}{
		"token":       auth.TokenHash(uuid),
		"type":        p.Type + "-pass",
		"user_id":     user.ID,
		"create_time": now,
		"expire_time": now + 600,
	}); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, map[string]interface{}{
		"type":                     p.Type,
		"accountVerificationToken": uuid,
	})
}

// ChangeBind 修改绑定邮箱（POST /api/account/changeBind）。
// 已绑定 → 需 accountVerificationToken；未绑定 → 需当前密码。
// 新账号的验证码 key = 新邮箱 + "user_change_email"。
func ChangeBind(c *xf.Context) error {
	user, _ := auth.CurrentUserFromCtx(c)
	var p struct {
		Type                     string `json:"type"`
		Captcha                  string `json:"captcha"`
		Email                    string `json:"email"`
		Mobile                   string `json:"mobile"`
		AccountVerificationToken string `json:"accountVerificationToken"`
		Password                 string `json:"password"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if p.Type != "email" {
		return response.Fail(c, "Parameter error")
	}
	bound := strings.TrimSpace(user.Email) != ""
	if bound {
		if !tokenBelongsTo(p.AccountVerificationToken, "email-pass", user.ID) {
			return response.Fail(c, "You need to verify your account before modifying the binding information")
		}
	} else if !auth.CheckUserPassword(user, p.Password) {
		return response.Fail(c, "Password error")
	}
	if !logiccaptcha.Check(p.Captcha, p.Email+"user_change_email") {
		return response.Fail(c, "Please enter the correct verification code")
	}
	if !auth.ValidEmail(p.Email) {
		return response.Fail(c, "email format error")
	}
	if userFieldTaken("email", p.Email, user.ID) {
		return response.Fail(c, "email is occupied")
	}
	_, err := dbx.XStmt(db.T("user")).Where(dbx.Eq("id", user.ID)).Update(map[string]interface{}{
		"email":       p.Email,
		"update_time": time.Now().Unix(),
	})
	if err != nil {
		return response.Fail(c, err.Error())
	}
	_ = auth.DeleteToken(p.AccountVerificationToken)
	return response.Success(c, nil)
}

// tokenBelongsTo 校验 pass token 存在、归属本人、类型匹配且未过期。
func tokenBelongsTo(token, tokenType string, uid int64) bool {
	if token == "" {
		return false
	}
	var rows []map[string]interface{}
	err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", auth.TokenHash(token)), dbx.Eq("type", tokenType), dbx.Eq("user_id", uid)).
		Limit(1).List(&rows)
	if err != nil || len(rows) == 0 {
		return false
	}
	exp := int64From(rows[0]["expire_time"])
	return exp == 0 || exp > time.Now().Unix()
}

// ChangePassword 修改密码（POST /api/account/changePassword）。
// 成功后强制登出（PHP 行为）。
func ChangePassword(c *xf.Context) error {
	user, _ := auth.CurrentUserFromCtx(c)
	var p struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if !auth.CheckUserPassword(user, p.OldPassword) {
		return response.Fail(c, "Old password error")
	}
	if !auth.ValidUserPassword(p.NewPassword) {
		return response.Fail(c, "Please input correct password")
	}
	if err := auth.ChangeUserPassword(user, p.OldPassword, p.NewPassword); err != nil {
		return response.Fail(c, err.Error())
	}
	_ = auth.DeleteToken(auth.RequestTokenFromCtx(c))
	return response.SuccessMsg(c, "Password has been changed, please login again~", nil)
}

// Integral 积分流水分页（GET /api/account/integral）。
func Integral(c *xf.Context) error { return userLogPage(c, "user_score_log", "score") }

// Balance 余额流水分页（GET /api/account/balance）。
func Balance(c *xf.Context) error { return userLogPage(c, "user_money_log", "money") }

func userLogPage(c *xf.Context, table, col string) error {
	user, _ := auth.CurrentUserFromCtx(c)
	page := atoiParam(c.QueryParam("page"), 1)
	limit := atoiParam(c.QueryParam("limit"), 10)
	stmt := dbx.XStmt(db.T(table)).Where(dbx.Eq("user_id", user.ID))
	var total int64
	var err error
	if total, err = stmt.Count(&countBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	var rows []map[string]interface{}
	if err = stmt.Desc("create_time").Desc("id").Limit(limit, (page-1)*limit).List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		crudNormalize(r)
		if col == "money" {
			r[col] = auth.CentsToYuan(int64From(r[col]))
			r["before"] = auth.CentsToYuan(int64From(r["before"]))
			r["after"] = auth.CentsToYuan(int64From(r["after"]))
		}
	}
	return response.Success(c, map[string]interface{}{"list": rows, "total": total})
}

type countBean struct{}

// AccountHandler 按 action 名分发 Account 端点（供 router 循环注册）。
func AccountHandler(action string) func(*xf.Context) error {
	switch action {
	case "overview":
		return Overview
	case "profile":
		return Profile
	case "integral":
		return Integral
	case "balance":
		return Balance
	case "changePassword":
		return ChangePassword
	case "verification":
		return Verification
	case "changeBind":
		return ChangeBind
	}
	return func(c *xf.Context) error { return response.Fail(c, "unknown action") }
}

// RetrievePassword 找回密码（POST /api/account/retrievePassword，免登录）。
// 验证码 key = account + "user_retrieve_pwd"。
func RetrievePassword(c *xf.Context) error {
	var p struct {
		Type     string `json:"type"`
		Account  string `json:"account"`
		Captcha  string `json:"captcha"`
		Password string `json:"password"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if p.Type != "email" || p.Account == "" || p.Password == "" {
		return response.Fail(c, "Parameter error")
	}
	if !auth.ValidUserPassword(p.Password) {
		return response.Fail(c, "Please input correct password")
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("user")).Where(dbx.Eq("email", p.Account)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return response.Fail(c, "Account does not exist~")
	}
	if !logiccaptcha.Check(p.Captcha, p.Account+"user_retrieve_pwd") {
		return response.Fail(c, "Please enter the correct verification code")
	}
	uid := int64From(rows[0]["id"])
	if err := auth.ResetUserPassword(uid, p.Password); err != nil {
		return response.Fail(c, "Failed to modify password, please try again later~")
	}
	// 重置成功后清掉该会员全部登录态（含改密用的 token 记录）
	_ = dbx.XStmt(db.TokenTable()).Where(dbx.Eq("user_id", uid)).Delete(&countBean{})
	return response.SuccessMsg(c, "Password has been changed~", nil)
}

func crudNormalize(row map[string]interface{}) {
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
}
