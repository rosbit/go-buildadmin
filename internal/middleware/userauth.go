package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v3"

	"go-buildadmin/internal/auth"
)

// UserGate 前台会员鉴权，复刻 PHP app/common/controller/Frontend::initialize。
//
// needLogin/needPermission 按控制器方法配置（PHP 的 $noNeedLogin/$noNeedPermission 数组）：
//   - token 恒定尝试解析（PHP 无论是否 noNeedLogin 都会 init(token)）；
//   - 过期 409（前端拿 refresh token 换新）、未登录 303、无权限 401，HTTP 均 200。
//
// 返回 handled=true 表示已写出拦截响应，调用方不得再执行业务 handler。
// （不做成 fiber.Handler：路由层是「闭包组合」而非 app.Use 链，
// 手工调用 fiber 中间件会让内部 c.Next() 穿透到路由链尾部的 404。）
func UserGate(needLogin, needPermission bool, c fiber.Ctx) (handled bool, err error) {
	token := userTokenFromRequest(c)
	user, verr := auth.ValidateUserToken(token)
	if verr == nil {
		auth.SetRequestToken(c, token)
		auth.SetCurrentUser(c, user)
	}
	if needLogin && verr != nil {
		switch {
		case strings.Contains(verr.Error(), "expired"):
			return true, json(c, 409, "Token expiration", map[string]interface{}{"type": "need login"})
		case strings.Contains(verr.Error(), "invalid") ||
			strings.Contains(verr.Error(), "type mismatch") || token == "":
			return true, json(c, 303, "Please login first", map[string]interface{}{"type": "need login"})
		default:
			return true, json(c, 0, verr.Error(), nil)
		}
	}
	if needLogin && needPermission && user != nil {
		node := userNodeFromPath(c.Path())
		if node != "" && !auth.UserCan(user.ID, node) {
			return true, json(c, 401, "You have no permission", nil)
		}
	}
	return false, nil
}

// userTokenFromRequest 对应 PHP get_auth_token(['ba','user','token'])：
// 依次尝试请求头/查询参数 ba-user-token、ba_user_token。
func userTokenFromRequest(c fiber.Ctx) string {
	for _, k := range []string{"ba-user-token", "ba_user_token"} {
		if t := c.Get(k); t != "" {
			return t
		}
		if t := c.Query(k); t != "" {
			return t
		}
	}
	return ""
}

// userNodeFromPath 把 /api/Account/overview 归一化为权限节点 account/overview，
// 与 ba_user_rule.name 命名一致（小写）。
func userNodeFromPath(path string) string {
	p := strings.TrimPrefix(path, "/index.php")
	p = strings.TrimPrefix(p, "/api.php")
	p = strings.TrimPrefix(p, "/api/")
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	seg := strings.SplitN(p, "/", 3)
	node := strings.ToLower(seg[0])
	if len(seg) > 1 {
		node += "/" + strings.ToLower(seg[1])
	}
	return node
}
