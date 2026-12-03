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

	// ── Dashboard（仅回 remark，内容前端渲染）──
	app.GET("/admin/Dashboard/index", admin.DashboardIndex)

	// ── auth.Admin：管理员（含分组绑定、数据权限）──
	app.GET("/admin/auth.Admin/index", admin.AdminIndex)
	app.POST("/admin/auth.Admin/index", admin.AdminIndex)
	app.GET("/admin/auth.Admin/edit", admin.AdminEdit)
	app.POST("/admin/auth.Admin/edit", admin.AdminEdit)
	app.POST("/admin/auth.Admin/add", admin.AdminAdd)
	app.DELETE("/admin/auth.Admin/del", admin.AdminDel)
	app.POST("/admin/auth.Admin/del", admin.AdminDel)

	// ── auth.Group：角色分组（树形 index + 远程 select）──
	app.GET("/admin/auth.Group/index", admin.GroupIndex)
	app.POST("/admin/auth.Group/index", admin.GroupIndex)
	app.GET("/admin/auth.Group/select", admin.GroupSelect)
	app.POST("/admin/auth.Group/select", admin.GroupSelect)
	app.POST("/admin/auth.Group/add", admin.GroupAdd)
	app.GET("/admin/auth.Group/edit", admin.GroupEdit)
	app.POST("/admin/auth.Group/edit", admin.GroupEdit)
	app.DELETE("/admin/auth.Group/del", admin.GroupDel)
	app.POST("/admin/auth.Group/del", admin.GroupDel)

	// ── auth.Rule：菜单/权限规则（树形 + 拖拽排序 + 远程 select）──
	app.GET("/admin/auth.Rule/index", admin.RuleIndex)
	app.POST("/admin/auth.Rule/index", admin.RuleIndex)
	app.GET("/admin/auth.Rule/select", admin.RuleSelect)
	app.POST("/admin/auth.Rule/select", admin.RuleSelect)
	app.POST("/admin/auth.Rule/add", admin.RuleAdd)
	app.GET("/admin/auth.Rule/edit", admin.RuleEdit)
	app.POST("/admin/auth.Rule/edit", admin.RuleEdit)
	app.DELETE("/admin/auth.Rule/del", admin.RuleDel)
	app.POST("/admin/auth.Rule/del", admin.RuleDel)
	app.POST("/admin/auth.Rule/sortable", admin.RuleSortable)

	// ── auth.AdminLog：操作日志（数据范围 + 详情 diff 前端做）──
	app.GET("/admin/auth.AdminLog/index", admin.LogIndex)
	app.POST("/admin/auth.AdminLog/index", admin.LogIndex)
	app.DELETE("/admin/auth.AdminLog/del", admin.LogDel)
	app.POST("/admin/auth.AdminLog/del", admin.LogDel)

	// ── routine.AdminInfo：个人资料 ──
	app.GET("/admin/routine.AdminInfo/index", admin.MyInfo)
	app.POST("/admin/routine.AdminInfo/index", admin.MyInfo)
	app.GET("/admin/routine.AdminInfo/edit", admin.MyInfo)
	app.POST("/admin/routine.AdminInfo/edit", admin.MyInfoEdit)

	// ── routine.Attachment：附件管理 ──
	app.GET("/admin/routine.Attachment/index", admin.AttachmentIndex)
	app.POST("/admin/routine.Attachment/index", admin.AttachmentIndex)
	app.DELETE("/admin/routine.Attachment/del", admin.AttachmentDel)
	app.POST("/admin/routine.Attachment/del", admin.AttachmentDel)

	// ── routine.Config：站点配置 ──
	app.GET("/admin/routine.Config/index", admin.ConfigIndex)
	app.POST("/admin/routine.Config/index", admin.ConfigIndex)
	app.POST("/admin/routine.Config/add", admin.ConfigAdd)
	app.POST("/admin/routine.Config/edit", admin.ConfigEdit)
	app.DELETE("/admin/routine.Config/del", admin.ConfigDel)
	app.POST("/admin/routine.Config/del", admin.ConfigDel)
	app.POST("/admin/routine.Config/sendTestMail", admin.ConfigSendTestMail)

	// ── Ajax：公共异步（noNeedPermission='*'，见 middleware 前缀放行）──
	app.POST("/admin/ajax/upload", admin.AjaxUpload)
	app.GET("/admin/ajax/area", admin.AjaxArea)
	app.GET("/admin/ajax/buildSuffixSvg", admin.AjaxBuildSuffixSvg)
	app.POST("/admin/ajax/clearCache", admin.AjaxClearCache)
	app.GET("/admin/ajax/getDatabaseConnectionList", admin.AjaxDatabaseConnectionList)
	app.GET("/admin/ajax/getTableList", admin.AjaxTableList)
	app.GET("/admin/ajax/getTableFieldList", admin.AjaxTableFieldList)
	app.GET("/admin/ajax/getTablePk", admin.AjaxTablePk)
}
