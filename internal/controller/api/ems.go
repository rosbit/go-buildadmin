package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/captcha"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/logiccaptcha"
	"go-buildadmin/internal/mail"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
)

// 允许发送邮件验证码的 event（PHP Ems::ALLOWED_EVENTS，防自定义 event 绕过频控）。
var emsAllowedEvents = map[string]bool{
	"user_register":     true,
	"user_change_email": true,
	"user_retrieve_pwd": true,
	"user_email_verify": true,
}

// EmsSend 发送邮箱验证码（POST /api/ems/send）。
// 复刻 PHP app/api/controller/Ems::send：点选验证码前置 → 60s 频控 →
// 事件相关邮箱存在性校验 → 生成 4 位码入库（key=email+event）→ SMTP 发送。
func EmsSend(c *xf.Context) error {
	var p struct {
		Email       string `json:"email"`
		Event       string `json:"event"`
		CaptchaID   string `json:"captchaId"`
		CaptchaInfo string `json:"captchaInfo"`
		Password    string `json:"password"`
	}
	if len(c.Body()) > 0 {
		if _, err := c.ReadJSON(&p); err != nil {
			return response.Fail(c, err.Error())
		}
	} else {
		p.Email = c.FormValue("email")
		p.Event = c.FormValue("event")
		p.CaptchaID = c.FormValue("captchaId")
		p.CaptchaInfo = c.FormValue("captchaInfo")
		p.Password = c.FormValue("password")
	}
	if strings.TrimSpace(p.Email) == "" || !auth.ValidEmail(p.Email) {
		return response.Fail(c, "email format error")
	}
	if p.Event == "" || !emsAllowedEvents[p.Event] {
		return response.Fail(c, "Parameter error")
	}
	if p.CaptchaID == "" || p.CaptchaInfo == "" {
		return response.Fail(c, "Captcha error")
	}

	mcfg, ok := mailConfig()
	if !ok {
		return response.Fail(c, "Mail sending service unavailable")
	}

	// 点选验证码前置校验（PHP：clickCaptcha->check）
	cap := captcha.Default()
	if cap == nil {
		return response.Fail(c, "Captcha error")
	}
	ok, err := cap.Check(p.CaptchaID, p.CaptchaInfo, true)
	if err != nil || !ok {
		return response.Fail(c, "Captcha error")
	}

	// 60 秒频控（同一 email+event 上次生成时间）
	if data := logiccaptcha.GetData(p.Email + p.Event); data != nil {
		if time.Now().Unix()-int64From(data["create_time"]) < 60 {
			return response.Fail(c, "Frequent email sending")
		}
	}

	existing := userEmailExists(p.Email)
	switch p.Event {
	case "user_register":
		if existing {
			return response.Fail(c, "Email has been registered, please log in directly")
		}
	case "user_change_email":
		if existing {
			return response.Fail(c, "The email has been occupied")
		}
	case "user_retrieve_pwd", "user_email_verify":
		if !existing {
			return response.Fail(c, "Email not registered")
		}
	}

	// 验证账户事件：必须已登录、邮箱为本人绑定邮箱、校验当前密码
	if p.Event == "user_email_verify" {
		user, ok := auth.CurrentUserFromCtx(c)
		if !ok {
			return response.FailCode(c, 303, "Please login first", map[string]interface{}{"type": "need login"})
		}
		if user.Email != p.Email {
			return response.Fail(c, "Please use the account registration email to send the verification code")
		}
		if !auth.CheckUserPassword(user, p.Password) {
			return response.Fail(c, "Password error")
		}
	}

	code, err := logiccaptcha.Create(p.Email+p.Event, "")
	if err != nil {
		return response.Fail(c, err.Error())
	}
	siteName := sysconfig.Get("site_name", "")
	subject := eventTitle(p.Event) + "-" + siteName
	body := "您的验证码是: " + code + "，" + logicExpireText() + "内有效，请勿泄露。"
	if err := mail.Send(mcfg, p.Email, subject, body); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Email sent successfully", nil)
}

// mailConfig 从 ba_config 的 mail 组组装 SMTP 配置；关键项缺失返回 ok=false。
// smtp_verification 存 SSL/TLS（PHP Email 扩展同款字段）。
func mailConfig() (mail.Config, bool) {
	get := sysconfig.Get
	port, _ := strconv.Atoi(strings.TrimSpace(get("smtp_port", "")))
	cfg := mail.Config{
		Host:       strings.TrimSpace(get("smtp_server", "")),
		Port:       port,
		User:       strings.TrimSpace(get("smtp_user", "")),
		Pass:       get("smtp_pass", ""),
		Encryption: strings.TrimSpace(get("smtp_verification", "")),
		From:       strings.TrimSpace(get("smtp_sender_mail", "")),
	}
	ok := cfg.Host != "" && cfg.Port != 0 && cfg.User != "" && cfg.Pass != "" && cfg.From != ""
	return cfg, ok
}

// eventTitle 事件名 → 邮件主题前缀（PHP __(__($event))，zh-cn 语言包口径）。
func eventTitle(event string) string {
	switch event {
	case "user_register":
		return "用户注册"
	case "user_change_email":
		return "修改邮箱"
	case "user_retrieve_pwd":
		return "找回密码"
	case "user_email_verify":
		return "验证邮箱"
	}
	return event
}

func logicExpireText() string { return "10分钟" }

// userEmailExists 会员表内该邮箱是否已被占用。
func userEmailExists(email string) bool {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("user")).Where(dbx.Eq("email", email)).Limit(1).List(&rows)
	return err == nil && len(rows) > 0
}

func int64From(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}
