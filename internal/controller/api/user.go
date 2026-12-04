// api 应用（前台会员中心接口），复刻 PHP app/api/controller。
// 会员鉴权按路由注册（见 internal/router），本包不做鉴权判断。
package api

import (
	"strings"

	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/captcha"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/logiccaptcha"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
)

// CheckIn 会员签入（GET/POST /api/user/checkIn）。
// tab=login|register 合一：GET 返回开关配置；POST 按场景校验并登录/注册。
// 复刻 PHP app/api/controller/User::checkIn。
func CheckIn(c *xf.Context) error {
	if !config.C.Member.Open {
		return response.Fail(c, "Member center disabled")
	}
	// PHP：已登录再访问 → 303 {type:logged in}
	if _, ok := auth.CurrentUserFromCtx(c); ok {
		return response.FailCode(c, 303, "You have already logged in. There is no need to log in again~",
			map[string]interface{}{"type": "logged in"})
	}

	if !strings.EqualFold(c.Method(), "POST") {
		return response.Success(c, map[string]interface{}{
			"userLoginCaptchaSwitch":  config.C.Member.LoginCaptcha,
			"accountVerificationType": accountVerificationType(),
		})
	}

	var p struct {
		checkInParams
		Tab string `json:"tab"`
	}
	if len(c.Body()) > 0 {
		if _, err := c.ReadJSON(&p); err != nil {
			return response.Fail(c, err.Error())
		}
	} else {
		p.Tab = c.FormValue("tab")
		p.Email = c.FormValue("email")
		p.Mobile = c.FormValue("mobile")
		p.Username = c.FormValue("username")
		p.Password = c.FormValue("password")
		p.Captcha = c.FormValue("captcha")
		p.CaptchaID = c.FormValue("captchaId")
		p.CaptchaInfo = c.FormValue("captchaInfo")
		p.RegisterTyp = c.FormValue("registerType")
		p.Keep = isTrue(c.FormValue("keep"))
	}

	switch p.Tab {
	case "login":
		return memberLogin(c, p.Username, p.Password, p.Keep, p.CaptchaID, p.CaptchaInfo)
	case "register":
		return memberRegister(c, p.checkInParams)
	default:
		return response.Fail(c, "Unknown operation")
	}
}

type checkInParams struct {
	Email, Mobile, Username, Password, Captcha, RegisterTyp string
	CaptchaID, CaptchaInfo                                  string
	Keep                                                    bool
}

func memberLogin(c *xf.Context, account, password string, keep bool, captchaID, captchaInfo string) error {
	if config.C.Member.LoginCaptcha {
		cap := captcha.Default()
		if cap == nil {
			return response.Fail(c, "Captcha error")
		}
		ok, err := cap.Check(captchaID, captchaInfo, true)
		if err != nil || !ok {
			return response.Fail(c, "Captcha error")
		}
	}
	if account == "" || password == "" {
		return response.Fail(c, "Please input correct username")
	}
	user, access, refresh, err := auth.UserLogin(account, password, auth.ClientIP(c), keep)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	auth.SetCurrentUser(c, user)
	return response.SuccessMsg(c, "Login succeeded!", map[string]interface{}{
		"userInfo":  memberUserInfo(user, access, refresh),
		"routePath": "/user",
	})
}

func memberRegister(c *xf.Context, p checkInParams) error {
	if !auth.ValidUsername(p.Username) {
		return response.Fail(c, "Please input correct username")
	}
	if !auth.ValidUserPassword(p.Password) {
		return response.Fail(c, "Please input correct password")
	}
	registerType := p.RegisterTyp
	if registerType != "email" && registerType != "mobile" {
		registerType = "email"
	}
	account := p.Email
	if registerType == "mobile" {
		account = p.Mobile
	}
	// 邮箱/手机场景验证码（key = 账号 + 'user_register'，由 /api/Ems/send 生成）
	if account == "" {
		return response.Fail(c, "email format error")
	}
	if !logiccaptcha.Check(p.Captcha, account+"user_register") {
		return response.Fail(c, "Please enter the correct verification code")
	}
	user, token, err := auth.UserRegister(p.Username, p.Password, p.Mobile, p.Email, auth.ClientIP(c))
	if err != nil {
		return response.Fail(c, err.Error())
	}
	auth.SetCurrentUser(c, user)
	return response.SuccessMsg(c, "Login succeeded!", map[string]interface{}{
		"userInfo":  memberUserInfo(user, token, ""),
		"routePath": "/user",
	})
}

// memberUserInfo 复刻 PHP Auth::getUserInfo：allowFields + token + refresh_token。
// defaultAvatarPath 对齐 PHP config('buildadmin.default_avatar')；
// User 模型 getAvatarAttr 读出时空头像兜底为该相对路径（前端 fullUrl 再拼域名）。
const defaultAvatarPath = "/static/images/avatar.png"

func memberAvatar(v string) string {
	if strings.TrimSpace(v) == "" {
		return defaultAvatarPath
	}
	return v
}

func memberUserInfo(u *auth.CurrentUser, access, refresh string) map[string]interface{} {
	return map[string]interface{}{
		"id":              u.ID,
		"username":        u.Username,
		"nickname":        u.Nickname,
		"email":           u.Email,
		"mobile":          u.Mobile,
		"avatar":          memberAvatar(u.Avatar),
		"gender":          u.Gender,
		"birthday":        u.Birthday,
		"money":           u.Money,
		"score":           u.Score,
		"join_time":       u.JoinTime,
		"motto":           u.Motto,
		"last_login_time": u.LastLoginTime,
		"last_login_ip":   u.LastLoginIP,
		"token":           access,
		"refresh_token":   refresh,
	}
}

// Logout 会员退出（POST /api/user/logout）。
// 先删客户端回传的 refresh token（需归属与类型正确，PHP User::logout），再删当前 access token。
func Logout(c *xf.Context) error {
	user, ok := auth.CurrentUserFromCtx(c)
	if !ok {
		return response.Success(c, nil)
	}
	rt := c.FormValue("refreshToken")
	if rt == "" {
		var p struct {
			RefreshToken string `json:"refreshToken"`
		}
		if len(c.Body()) > 0 {
			_, _ = c.ReadJSON(&p)
		}
		rt = p.RefreshToken
	}
	if rt != "" {
		auth.DeleteUserRefreshToken(user.ID, rt)
	}
	_ = auth.DeleteToken(auth.RequestTokenFromCtx(c))
	return response.Success(c, nil)
}

// accountVerificationType 复刻 PHP get_account_verification_type()：
// mail 组配置全部齐备才返回 ["email"]；短信模块不适用 Go 版，恒缺 mobile。
func accountVerificationType() []string {
	types := []string{}
	for _, name := range []string{"smtp_server", "smtp_port", "smtp_user", "smtp_pass", "smtp_sender_mail", "smtp_verification"} {
		if strings.TrimSpace(sysconfig.Get(name, "")) == "" {
			return types
		}
	}
	return append(types, "email")
}

// isTrue 表单参数真值（"1"/"true"）。
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "0", "false":
		return false
	}
	return true
}
