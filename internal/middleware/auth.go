// Package middleware 提供后台路由的鉴权 + 权限中间件。
//
// 链路复刻 PHP BuildAdmin app/common/controller/Backend::initialize：
//  1. 从 batoken 请求头取明文 token，校验（hmac 入库值比对）→ 加载管理员；
//  2. 按 ba_admin_group.rules 并集判定是否有当前路由节点的权限（'*' 为超管）；
//  3. 未登录返回 303 + {type:need login}（前端据此跳登录页）；
//     无权限返回 401；token 过期返回 409（前端据此用 refresh token 换新）。
package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
)

// publicPaths 不需要登录即可访问的后台路径（对应 PHP 各控制器的 $noNeedLogin）。
var publicPaths = map[string]bool{
	"/health":            true,
	"/admin/Index/login": true,
}

// noPermissionPaths 需要登录但跳过权限校验的路径（对应 PHP 的 $noNeedPermission）。
var noPermissionPaths = map[string]bool{
	"/admin/Index/index":  true,
	"/admin/Index/logout": true,
	// 工作台统计：数据非敏感、仅登录用户可见；dashboard 菜单原版只有
	// dashboard/index 一个查看节点，统计端点不再单独挂权限节点。
	"/admin/Dashboard/statistic": true,
	// AI 端点：PHP $noNeedPermission 含 aiConfig/aiStream，权限（crud/crud/generate）
	// 由 handler 内手工校验（对齐 PHP auth->check）。
	"/admin/crud.Crud/aiConfig": true,
	"/admin/crud.Crud/aiStream": true,
}

// noPermissionPrefixes 前缀级放行（控制器内所有方法都无需权限，
// 对应 PHP $noNeedPermission = ['*']，如 Ajax 公共异步接口）。
var noPermissionPrefixes = []string{
	"/admin/Ajax/",
	"/admin/ajax/", // 前端部分 api 定义用小写路径（MySQL name 不区分大小写，两形都放行）
}

// AuthMiddleware 校验 batoken、加载管理员并做 RBAC 权限判定。
// 只处理 /admin/ 前缀；/api、静态资源直接放行。
func AuthMiddleware(c fiber.Ctx) error {
	path := c.Path()
	// 兼容 PHP 的 index.php 前端控制器形态：/index.php/admin/... 归一为 /admin/...，
	// 避免该前缀不以 /admin/ 开头而整段绕过登录校验。
	path = strings.TrimPrefix(path, "/index.php")
	if !strings.HasPrefix(path, "/admin/") {
		return c.Next()
	}
	token := tokenFromRequest(c)

	if publicPaths[path] {
		// PHP Backend::initialize 无条件 init(token)：noNeedLogin 只免「必须登录」，
		// 不免解析 token。登录页 GET（已登录判断）与记账中间件都依赖这里注入的上下文。
		auth.SetRequestToken(c, token)
		if admin, err := auth.ValidateToken(token); err == nil {
			auth.SetCurrentAdmin(c, admin)
		}
		return c.Next()
	}

	admin, err := auth.ValidateToken(token)
	if err != nil {
		if strings.Contains(err.Error(), "expired") {
			return json(c, 409, "Token expiration", map[string]interface{}{"type": "need login"})
		}
		// type mismatch = 拿 refresh token 当 access 用，PHP Auth::init 同样视为
		// 「未登录」→ 303，走重新登录而非刷新。
		if strings.Contains(err.Error(), "invalid") ||
			strings.Contains(err.Error(), "type mismatch") || token == "" {
			return json(c, 303, "Please login first", map[string]interface{}{"type": "need login"})
		}
		return json(c, 0, err.Error(), nil)
	}
	auth.SetRequestToken(c, token)
	auth.SetCurrentAdmin(c, admin)

	if skipPermission(path) {
		return c.Next()
	}
	node := auth.NodeFromPath(path)
	if !auth.Can(admin.ID, node) {
		return json(c, 401, "You have no permission", nil)
	}
	return c.Next()
}

// tokenFromRequest 取请求携带的 token：优先 batoken 头（配置项），其次 query 的 ba-token/batoken。
// 对应 PHP get_auth_token 的 header/server/param 三级读取（UEditor 等把 token 拼在 URL 上）。
func tokenFromRequest(c fiber.Ctx) string {
	if token := c.Get(config.C.Token.Header); token != "" {
		return token
	}
	if token := c.Query("ba-token"); token != "" {
		return token
	}
	return c.Query("batoken")
}

func skipPermission(path string) bool {
	if noPermissionPaths[path] {
		return true
	}
	for _, p := range noPermissionPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func json(c fiber.Ctx, code int, msg string, data interface{}) error {
	// 与 internal/response 同骨架（这里只有 fiber.Ctx，不走 xf.Context helper）。
	return c.Status(200).JSON(map[string]interface{}{
		"code": code, "msg": msg, "time": time.Now().Unix(), "data": data,
	})
}
