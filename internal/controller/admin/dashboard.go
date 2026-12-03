package admin

import (
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/response"
)

// DashboardIndex 控制台首页数据（GET /admin/Dashboard/index）。
// 复刻 PHP app/admin/controller/Dashboard::index：只回路由 remark，
// 卡片内容由前端 dashboard.vue 自行渲染（静态 + echarts）。
func DashboardIndex(c *xf.Context) error {
	return response.Success(c, map[string]interface{}{
		"remark": auth.RouteRemark(auth.RouteNameFromPath(c.Path())),
	})
}
