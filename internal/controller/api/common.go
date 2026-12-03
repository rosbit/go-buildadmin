// Package api 实现 /api/* 下的公共接口（验证码、token 刷新等），不经 admin 鉴权中间件。
// 对应 PHP app/api/controller/Common.php（noNeedLogin='*'）。
package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/captcha"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// RefreshToken 刷新登录态（POST /api/common/refreshToken）。
//
// 复刻 PHP Common::refreshToken：
//   - 客户端提交 refreshToken（明文），库里存它的 hmac 哈希；
//   - 不存在或已过期 → code=0（前端排队重放失败后跳登录）；
//   - 类型必须是 admin-refresh（会员 user-refresh 分支 P2 补），
//     签发新 access token（类型 admin，有效期 admin_token_keep_time）；
//   - 返回 {type: 原 refresh 类型, token: 新 access token}。
//
// 原 refresh token 不删除（PHP 注释：由过期清理负责），可多次换取 access token。
func RefreshToken(c *xf.Context) error {
	var p struct {
		RefreshToken string `json:"refreshToken"`
	}
	if len(c.Body()) > 0 {
		if _, err := c.ReadJSON(&p); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	if p.RefreshToken == "" {
		p.RefreshToken = c.FormValue("refreshToken")
	}
	if p.RefreshToken == "" {
		return response.Fail(c, "Login expired, please login again.")
	}

	row, err := findToken(p.RefreshToken)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	if row == nil {
		return response.Fail(c, "Login expired, please login again.")
	}
	if exp := num(row["expire_time"]); exp != 0 && exp < time.Now().Unix() {
		return response.Fail(c, "Login expired, please login again.")
	}

	tokenType := asString(row["type"])
	newType := ""
	expire := 0
	switch tokenType {
	case config.C.Token.Type + "-refresh":
		newType = config.C.Token.Type
		expire = config.C.Token.Expire
	case auth.UserRefreshTokenType:
		newType = auth.UserTokenType
		expire = config.C.Member.TokenExpire
	default:
		// PHP 对未知类型直接返回 {type, token:null}；前端把 null token 当登录失效处理。
		return response.Success(c, map[string]interface{}{
			"type":  tokenType,
			"token": nil,
		})
	}

	newToken := auth.GenerateToken()
	now := time.Now().Unix()
	if err = dbx.XStmt(db.TokenTable()).Insert(map[string]interface{}{
		"token":       auth.TokenHash(newToken),
		"type":        newType,
		"user_id":     num(row["user_id"]),
		"create_time": now,
		"expire_time": now + int64(expire),
	}); err != nil {
		return response.Fail(c, "refresh token failed: "+err.Error())
	}

	return response.Success(c, map[string]interface{}{
		"type":  tokenType,
		"token": newToken,
	})
}

// ClickCaptcha 生成点选验证码（GET /api/common/clickCaptcha?id=<uuid>）。
// 返回 {id, text, base64, width, height}，前端 clickCaptcha 组件据此渲染点击顺序。
func ClickCaptcha(c *xf.Context) error {
	cap := captcha.Default()
	if cap == nil {
		return response.Fail(c, "captcha is not available")
	}
	id := c.QueryParam("id")
	if id == "" {
		return response.Fail(c, "captcha id required")
	}
	data, err := cap.Create(id)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, data)
}

// CheckClickCaptcha 校验点选验证码（POST /api/common/checkClickCaptcha，UX 反馈用）。
// unset=true 时校验后删除记录（防重放）。
func CheckClickCaptcha(c *xf.Context) error {
	cap := captcha.Default()
	if cap == nil {
		return response.Fail(c, "captcha is not available")
	}
	var p struct {
		ID    string `json:"id"`
		Info  string `json:"info"`
		Unset bool   `json:"unset"`
	}
	if len(c.Body()) > 0 {
		if _, err := c.ReadJSON(&p); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	if p.ID == "" {
		p.ID = c.FormValue("id")
	}
	if p.Info == "" {
		p.Info = c.FormValue("info")
	}
	if p.ID == "" || p.Info == "" {
		return response.Fail(c, "captcha id and info required")
	}
	ok, err := cap.Check(p.ID, p.Info, p.Unset)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	if !ok {
		return response.Fail(c, "captcha verify failed")
	}
	return response.Success(c, nil)
}

// findToken 按明文 token 的哈希查 token 表，未命中返回 (nil, nil)。
func findToken(token string) (map[string]interface{}, error) {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.TokenTable()).
		Where(dbx.Eq("token", auth.TokenHash(token))).
		Limit(1).List(&rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
	return row, nil
}

func asString(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

func num(v interface{}) int64 {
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
