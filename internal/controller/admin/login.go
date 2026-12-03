// Package admin 后台管理应用控制器（对齐 PHP app/admin/controller 的 URL 形态）。
package admin

import (
	"strings"

	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/adminlog"
	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/captcha"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/response"
)

// PHP app/admin/library/Auth.php 常量：已登录再访问登录接口时的响应形态
// （success(msg, ['type'=>LOGGED_IN], LOGIN_RESPONSE_CODE=303)）。
const (
	loggedInMsg = "You have already logged in. There is no need to log in again~"
	loggedIn    = "logged in"
)

// checkPasswordRule 复刻 PHP 验证器规则 ^(?!.*[&<>"'\n\r]).{6,32}$：
// 长度 6-32（字节），且不含 &<>"' 与换行（RE2 不支持先行断言，改为显式检查）。
func checkPasswordRule(p string) bool {
	if len(p) < 6 || len(p) > 32 {
		return false
	}
	return !strings.ContainsAny(p, "&<>\"'\n\r")
}

// LoginOptions 登录页初始化（GET /admin/Index/login）：返回是否需要点选验证码。
// 已登录时与 PHP 一致返回 303 + type=logged in（前端清 token 重新走登录）。
func LoginOptions(c *xf.Context) error {
	if _, ok := auth.CurrentAdminFromCtx(c); ok {
		return response.FailCode(c, 303, loggedInMsg, map[string]interface{}{"type": loggedIn})
	}
	return response.Success(c, map[string]interface{}{"captcha": config.C.Captcha.Enable})
}

// Login 后台登录（POST /admin/Index/login）。
// 请求体：{"username": "...", "password": "...", "keep": true,
//
//	"captchaId": "<uuid>", "captchaInfo": "x1,y1-x2,y2;w;h"}。
//
// 返回 {code:1, msg:'Login succeeded!', data:{userInfo:{...token, refresh_token}}}，
// 字段与 PHP Auth::getInfo()（allowFields + token + refresh_token）对齐。
func Login(c *xf.Context) error {
	// PHP Backend::initialize 里 noNeedLogin 也先 init(token)：已登录直接答复登录态。
	if _, ok := auth.CurrentAdminFromCtx(c); ok {
		return response.FailCode(c, 303, loggedInMsg, map[string]interface{}{"type": loggedIn})
	}

	var p struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		Keep        bool   `json:"keep"`
		CaptchaID   string `json:"captchaId"`
		CaptchaInfo string `json:"captchaInfo"`
	}
	if len(c.Body()) > 0 {
		if _, err := c.ReadJSON(&p); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	if p.Username == "" {
		p.Username = c.FormValue("username")
	}
	if p.Password == "" {
		p.Password = c.FormValue("password")
	}

	// 参数校验顺序与 PHP 一致：先格式，再验证码，验证码通过后才 setTitle。
	if len(p.Username) < 3 || len(p.Username) > 30 {
		return response.Fail(c, "The username field must be between 3 and 30 characters in length")
	}
	if p.Password == "" || !checkPasswordRule(p.Password) {
		return response.Fail(c, "The password field must be between 6 and 32 characters in length")
	}
	if config.C.Captcha.Enable {
		cap := captcha.Default()
		if cap == nil {
			return response.Fail(c, "captcha is not available, login disabled")
		}
		if p.CaptchaID == "" || p.CaptchaInfo == "" {
			return response.Fail(c, "The captcha field is required")
		}
		ok, err := cap.Check(p.CaptchaID, p.CaptchaInfo, true)
		if err != nil {
			return response.Fail(c, err.Error())
		}
		if !ok {
			return response.Fail(c, "Captcha error")
		}
	}

	adminlog.SetTitle(c, adminlog.TitleLogin)
	admin, access, refresh, err := auth.Login(p.Username, p.Password, auth.ClientIP(c), p.Keep)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	// PHP 的 Auth 单例在 loginSuccessful() 里置 loginEd=true，记账发生在响应写出之后，
	// 因此登录成功的日志带真实 admin_id；ctx 同样要在成功后写入。
	auth.SetCurrentAdmin(c, admin)

	userInfo := map[string]interface{}{
		"id":              admin.ID,
		"username":        admin.Username,
		"nickname":        admin.Nickname,
		"avatar":          defaultAvatar(admin.Avatar),
		"last_login_time": admin.LastLoginTime,
		"token":           access,
		"refresh_token":   refresh,
	}
	return response.SuccessMsg(c, "Login succeeded!", map[string]interface{}{"userInfo": userInfo})
}

// Logout 退出登录（POST /admin/Index/logout）：删除 refreshToken（若归属本人）与当前管理员全部 token。
func Logout(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.FailCode(c, 303, "Please login first", map[string]interface{}{"type": "need login"})
	}
	// PHP：显式提交的 refreshToken 只有归属当前管理员且类型正确才删除。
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
		auth.DeleteRefreshToken(admin.ID, rt)
	}
	// PHP Auth::reset() 只删本次请求携带的 access token（其他端登录态不受影响）。
	if err := auth.DeleteToken(auth.RequestTokenFromCtx(c)); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, nil)
}

// defaultAvatarPath 与 PHP config('buildadmin.default_avatar') 同一路径，
// 由 admin_web 静态托管（前端 fullUrl 自行拼接站点域名/CDN）。
const defaultAvatarPath = "/static/images/avatar.png"

// defaultAvatar 复刻 PHP Admin::getAvatarAttr：库里为空（或 NULL）时返回默认头像路径。
func defaultAvatar(v interface{}) string {
	s, _ := v.(string)
	if strings.TrimSpace(s) == "" {
		return defaultAvatarPath
	}
	return s
}

// clearDefaultAvatar 复刻 PHP Admin::setAvatarAttr：表单把默认头像原样提交回来时不入库。
func clearDefaultAvatar(v interface{}) interface{} {
	s, ok := v.(string)
	if !ok {
		return v
	}
	if strings.TrimSpace(s) == defaultAvatarPath {
		return ""
	}
	return s
}
