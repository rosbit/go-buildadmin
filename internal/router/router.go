package router

import (
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/adminlog"
	"go-buildadmin/internal/controller/admin"
	apiController "go-buildadmin/internal/controller/api"
	"go-buildadmin/internal/controller/health"
	"go-buildadmin/internal/middleware"
)

// Register 把路由挂到 x-fiber 应用上。
// 后台路由对齐 PHP 多应用形态 /admin/<Module>.<Controller>/<action>（保留点号与大写首字母），
// 与原版 Vue 前端（web/src/api/backend/...）的 URL 一一对应。
// 写操作按项目约定同时注册 DELETE 与 POST（CDN 对 DELETE 兼容差）。
func Register(app *xf.XFiberApp) {
	app.GET("/health", health.Handler)

	// 公共接口（PHP api 应用 Common，noNeedLogin='*'）：不走 admin 鉴权。
	app.POST("/api/common/refreshToken", apiController.RefreshToken)
	app.GET("/api/common/clickCaptcha", apiController.ClickCaptcha)
	app.POST("/api/common/checkClickCaptcha", apiController.CheckClickCaptcha)

	// 鉴权 + 权限中间件：对所有 /admin/* 生效（白名单路径内部放行）。
	app.Use(middleware.AuthMiddleware)

	// 后台写操作记账（PHP app/admin/middleware.php 的 AdminLog）：
	// 必须排在鉴权之后——记账在响应写出后执行，此时才拿得到当前管理员。
	app.Use(adminlog.Middleware())

	// ── Index：初始化 / 登录 / 登出 ──
	app.GET("/admin/Index/index", admin.Init)
	app.GET("/admin/Index/login", admin.LoginOptions)
	app.POST("/admin/Index/login", admin.Login)
	app.POST("/admin/Index/logout", admin.Logout)
}
