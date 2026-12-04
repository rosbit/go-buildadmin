package router

import (
	"github.com/gofiber/fiber/v3"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/adminlog"
	"go-buildadmin/internal/controller/admin"
	apiController "go-buildadmin/internal/controller/api"
	"go-buildadmin/internal/controller/health"
	"go-buildadmin/internal/genreg"
	"go-buildadmin/internal/middleware"
	"go-buildadmin/internal/security"
)

// Register 把路由挂到 x-fiber 应用上。
// 后台路由对齐 PHP 多应用形态 /admin/<Module>.<Controller>/<action>（保留点号与大写首字母），
// 与原版 Vue 前端（web/src/api/backend/...）的 URL 一一对应。
// 写操作按项目约定同时注册 DELETE 与 POST（CDN 对 DELETE 兼容差）。
func Register(app *xf.XFiberApp) {
	app.GET("/health", health.Handler)

	// 公共接口（PHP api 应用 Common，extends Api 无鉴权）：不走 admin/user 中间件。
	app.GET("/api/common/captcha", apiController.Captcha)
	app.POST("/api/common/refreshToken", apiController.RefreshToken)
	app.GET("/api/common/clickCaptcha", apiController.ClickCaptcha)
	app.POST("/api/common/checkClickCaptcha", apiController.CheckClickCaptcha)

	// ── api 会员应用（复刻 PHP app/api/controller）──
	// 鉴权矩阵对照各控制器的 $noNeedLogin/$noNeedPermission。
	app.GET("/api/index/index", withUser(false, false, apiController.Index))
	app.GET("/api/user/checkIn", withUser(false, false, apiController.CheckIn))
	app.POST("/api/user/checkIn", withUser(false, false, apiController.CheckIn))
	app.POST("/api/user/logout", withUser(false, false, apiController.Logout))
	app.POST("/api/ems/send", withUser(false, false, apiController.EmsSend))
	app.GET("/api/ajax/area", admin.AjaxArea)

	app.POST("/api/ajax/area", admin.AjaxArea)
	app.GET("/api/ajax/buildSuffixSvg", admin.AjaxBuildSuffixSvg)
	app.POST("/api/ajax/upload", withUser(true, false, apiController.AjaxUpload))
	for _, action := range []string{"overview", "profile", "integral", "balance", "changePassword"} {
		h := withUser(true, true, apiController.AccountHandler(action))
		app.GET("/api/account/"+action, h)
		app.POST("/api/account/"+action, h)
	}
	for _, action := range []string{"verification", "changeBind"} {
		h := withUser(true, false, apiController.AccountHandler(action))
		app.GET("/api/account/"+action, h)
		app.POST("/api/account/"+action, h)
	}
	app.POST("/api/account/retrievePassword", withUser(false, false, apiController.RetrievePassword))

	// 鉴权 + 权限中间件：对所有 /admin/* 生效（白名单路径内部放行）。
	app.Use(middleware.AuthMiddleware)

	// 数据安全事件（PHP backendInit 的 app\common\event\Security）：
	// edit/del 动作在业务执行前留快照/敏感日志，admin_id 依赖鉴权已注入。
	app.Use(security.Middleware())

	// 后台写操作记账（PHP app/admin/middleware.php 的 AdminLog）：
	// 必须排在鉴权之后——记账在响应写出后执行，此时才拿得到当前管理员。
	app.Use(adminlog.Middleware())

	// ── Index：初始化 / 登录 / 登出 ──
	app.GET("/admin/Index/index", admin.Init)
	app.GET("/admin/Index/login", admin.LoginOptions)
	app.POST("/admin/Index/login", admin.Login)
	app.POST("/admin/Index/logout", admin.Logout)

	// ── Dashboard（remark + 真实统计；statistic 登录即可、免权限节点）──
	app.GET("/admin/Dashboard/index", admin.DashboardIndex)
	app.GET("/admin/Dashboard/statistic", admin.DashboardStatistic)
	app.POST("/admin/Dashboard/statistic", admin.DashboardStatistic)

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

	// ── routine.Attachment：附件管理（无 add——附件由各上传组件产生；edit 供行编辑弹窗）──
	app.GET("/admin/routine.Attachment/index", admin.AttachmentIndex)
	app.POST("/admin/routine.Attachment/index", admin.AttachmentIndex)
	app.GET("/admin/routine.Attachment/edit", admin.AttachmentEdit)
	app.POST("/admin/routine.Attachment/edit", admin.AttachmentEdit)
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

	// ── user：会员后台五件套 ──
	app.GET("/admin/user.User/index", admin.UserIndex)
	app.POST("/admin/user.User/index", admin.UserIndex)
	app.GET("/admin/user.User/select", admin.UserIndex)
	app.POST("/admin/user.User/select", admin.UserIndex)
	app.POST("/admin/user.User/add", admin.UserAdd)
	app.GET("/admin/user.User/edit", admin.UserEdit)
	app.POST("/admin/user.User/edit", admin.UserEdit)
	app.DELETE("/admin/user.User/del", admin.UserDel)
	app.POST("/admin/user.User/del", admin.UserDel)

	app.GET("/admin/user.Group/index", admin.UserGroupIndex)
	app.POST("/admin/user.Group/index", admin.UserGroupIndex)
	app.GET("/admin/user.Group/select", admin.UserGroupSelect)
	app.POST("/admin/user.Group/select", admin.UserGroupSelect)
	app.POST("/admin/user.Group/add", admin.UserGroupAdd)
	app.GET("/admin/user.Group/edit", admin.UserGroupEdit)
	app.POST("/admin/user.Group/edit", admin.UserGroupEdit)
	app.DELETE("/admin/user.Group/del", admin.UserGroupDel)
	app.POST("/admin/user.Group/del", admin.UserGroupDel)

	app.GET("/admin/user.Rule/index", admin.UserRuleIndex)
	app.POST("/admin/user.Rule/index", admin.UserRuleIndex)
	app.GET("/admin/user.Rule/select", admin.UserRuleSelect)
	app.POST("/admin/user.Rule/select", admin.UserRuleSelect)
	app.POST("/admin/user.Rule/add", admin.UserRuleAdd)
	app.GET("/admin/user.Rule/edit", admin.UserRuleEdit)
	app.POST("/admin/user.Rule/edit", admin.UserRuleEdit)
	app.DELETE("/admin/user.Rule/del", admin.UserRuleDel)
	app.POST("/admin/user.Rule/del", admin.UserRuleDel)
	app.POST("/admin/user.Rule/sortable", admin.UserRuleSortable)

	app.GET("/admin/user.MoneyLog/index", admin.UserMoneyLogIndex)
	app.POST("/admin/user.MoneyLog/index", admin.UserMoneyLogIndex)
	app.POST("/admin/user.MoneyLog/add", admin.UserMoneyLogAdd)
	app.DELETE("/admin/user.MoneyLog/del", admin.UserMoneyLogDel)
	app.POST("/admin/user.MoneyLog/del", admin.UserMoneyLogDel)

	app.GET("/admin/user.ScoreLog/index", admin.UserScoreLogIndex)
	app.POST("/admin/user.ScoreLog/index", admin.UserScoreLogIndex)
	app.POST("/admin/user.ScoreLog/add", admin.UserScoreLogAdd)
	app.DELETE("/admin/user.ScoreLog/del", admin.UserScoreLogDel)
	app.POST("/admin/user.ScoreLog/del", admin.UserScoreLogDel)

	// ── crud：可视化生成器（generate/delete 仅超管，其余登录即可）──
	app.POST("/admin/crud.Crud/generate", admin.CrudGenerate)
	app.POST("/admin/crud.Crud/delete", admin.CrudDelete)
	app.POST("/admin/crud.Crud/parseFieldData", admin.CrudParseFieldData)
	app.GET("/admin/crud.Crud/getFileData", admin.CrudGetFileData)
	app.GET("/admin/crud.Crud/checkCrudLog", admin.CrudCheckCrudLog)
	app.POST("/admin/crud.Crud/logStart", admin.CrudLogStart)
	app.POST("/admin/crud.Crud/generateCheck", admin.CrudGenerateCheck)
	// AI 辅助建表：PHP 里在 noNeedPermission 名单，但方法内手工校验 crud/crud/generate。
	app.GET("/admin/crud.Crud/aiConfig", admin.CrudAIConfig)
	app.POST("/admin/crud.Crud/aiStream", admin.CrudAIStream)
	app.GET("/admin/crud.Log/index", admin.CrudLogIndex)
	app.POST("/admin/crud.Log/index", admin.CrudLogIndex)

	// ── security：数据回收 / 敏感数据（规则 CRUD + 日志 + 还原/回滚）──
	app.GET("/admin/security.DataRecycle/index", admin.DataRecycleIndex)
	app.POST("/admin/security.DataRecycle/index", admin.DataRecycleIndex)
	app.GET("/admin/security.DataRecycle/add", admin.DataRecycleAddGET)
	app.POST("/admin/security.DataRecycle/add", admin.DataRecycleAdd)
	app.GET("/admin/security.DataRecycle/edit", admin.DataRecycleEdit)
	app.POST("/admin/security.DataRecycle/edit", admin.DataRecycleEdit)
	app.DELETE("/admin/security.DataRecycle/del", admin.DataRecycleDel)
	app.POST("/admin/security.DataRecycle/del", admin.DataRecycleDel)

	app.GET("/admin/security.DataRecycleLog/index", admin.DataRecycleLogIndex)
	app.POST("/admin/security.DataRecycleLog/index", admin.DataRecycleLogIndex)
	app.GET("/admin/security.DataRecycleLog/info", admin.DataRecycleLogInfo)
	app.POST("/admin/security.DataRecycleLog/restore", admin.DataRecycleLogRestore)
	app.DELETE("/admin/security.DataRecycleLog/del", admin.DataRecycleLogDel)
	app.POST("/admin/security.DataRecycleLog/del", admin.DataRecycleLogDel)

	app.GET("/admin/security.SensitiveData/index", admin.SensitiveDataIndex)
	app.POST("/admin/security.SensitiveData/index", admin.SensitiveDataIndex)
	app.GET("/admin/security.SensitiveData/add", admin.SensitiveDataAddGET)
	app.POST("/admin/security.SensitiveData/add", admin.SensitiveDataAdd)
	app.GET("/admin/security.SensitiveData/edit", admin.SensitiveDataEdit)
	app.POST("/admin/security.SensitiveData/edit", admin.SensitiveDataEdit)
	app.DELETE("/admin/security.SensitiveData/del", admin.SensitiveDataDel)
	app.POST("/admin/security.SensitiveData/del", admin.SensitiveDataDel)

	app.GET("/admin/security.SensitiveDataLog/index", admin.SensitiveDataLogIndex)
	app.POST("/admin/security.SensitiveDataLog/index", admin.SensitiveDataLogIndex)
	app.GET("/admin/security.SensitiveDataLog/info", admin.SensitiveDataLogInfo)
	app.POST("/admin/security.SensitiveDataLog/rollback", admin.SensitiveDataLogRollback)
	app.DELETE("/admin/security.SensitiveDataLog/del", admin.SensitiveDataLogDel)
	app.POST("/admin/security.SensitiveDataLog/del", admin.SensitiveDataLogDel)

	// ── Ajax：公共异步（noNeedPermission='*'，见 middleware 前缀放行）──
	app.POST("/admin/ajax/upload", admin.AjaxUpload)
	app.GET("/admin/ajax/area", admin.AjaxArea)
	app.GET("/admin/ajax/buildSuffixSvg", admin.AjaxBuildSuffixSvg)
	app.POST("/admin/ajax/clearCache", admin.AjaxClearCache)
	app.GET("/admin/ajax/getDatabaseConnectionList", admin.AjaxDatabaseConnectionList)
	app.GET("/admin/ajax/getTableList", admin.AjaxTableList)
	app.GET("/admin/ajax/getTableFieldList", admin.AjaxTableFieldList)
	app.GET("/admin/ajax/getTablePk", admin.AjaxTablePk)

	// ── 生成模块兜底派发：显式路由未命中的 /admin/* 按 crud 生成表动态处理 ──
	// 必须最后注册；fiber 精确路由优先命中，命中后不调 Next 就不会走到这里。
	app.Use("/admin/", asFiber(genreg.Dispatch))
}

// asFiber 把 xf 处理器适配为 fiber.Handler：app 用 x-fiber 的 CustomCtx，
// 运行时 fiber.Ctx 实际类型就是 *xf.Context，类型断言即可桥接。
func asFiber(h func(*xf.Context) error) fiber.Handler {
	return func(c fiber.Ctx) error {
		if xc, ok := c.(*xf.Context); ok {
			return h(xc)
		}
		return c.Next()
	}
}

// withUser 组合会员鉴权中间件与 xf 处理器：fiber v3 的自定义 ctx 签名不接受混排多处理器，
// 中间件写出响应（body 非空）即短路，不再进业务 handler。
func withUser(needLogin, needPermission bool, h func(*xf.Context) error) func(*xf.Context) error {
	return func(c *xf.Context) error {
		handled, err := middleware.UserGate(needLogin, needPermission, c.DefaultCtx)
		if handled || err != nil {
			return err
		}
		return h(c)
	}
}
