package admin

import (
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// logCRUD admin_log 的通用面（del 直接复用）；index 有数据范围要单独走 LogIndex。
var logCRUD = crud.New(crud.Config{
	Table:        "admin_log",
	SearchFields: []string{"title", "url", "username"},
	OrderBy:      "id DESC",
})

// LogIndex 管理员日志列表（GET /admin/auth.AdminLog/index）。
// 复刻 PHP auth\AdminLog::index：非超管只看得到自己的记录。
func LogIndex(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	page := atoiDef(c.QueryParam("page"), 1)
	limit := atoiDef(c.QueryParam("limit"), 10)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 10
	}

	stmt := dbx.XStmt(db.T("admin_log"))
	if keyword := strings.TrimSpace(c.QueryParam("quickSearch")); keyword != "" {
		ors := []dbx.AndElem{
			dbx.Op("title", "LIKE", "%"+likeEsc(keyword)+"%"),
			dbx.Op("url", "LIKE", "%"+likeEsc(keyword)+"%"),
			dbx.Op("username", "LIKE", "%"+likeEsc(keyword)+"%"),
		}
		stmt = stmt.Where(dbx.Or(ors...))
	}
	for _, cond := range crud.BuildSearchConds(crud.ParseSearch(c)) {
		stmt = stmt.Where(cond)
	}
	if !admin.Super {
		stmt = stmt.Where(dbx.Eq("admin_id", admin.ID))
	}

	var total int64
	var err error
	if total, err = stmt.Count(&dashBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	var rows []map[string]interface{}
	if err = stmt.Desc("id").Limit(limit, (page-1)*limit).List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		crud.NormalizeRow(r)
	}
	return response.PageRemark(c, rows, total, auth.RouteRemark(auth.RouteNameFromPath(c.Path())))
}

// LogDel 删除日志（POST/DELETE /admin/auth.AdminLog/del）。
func LogDel(c *xf.Context) error { return logCRUD.Del(c) }

// dashBean 供 dbx.Count 的 bean 形参（表名已由 XStmt 指定）。
type dashBean struct{}
