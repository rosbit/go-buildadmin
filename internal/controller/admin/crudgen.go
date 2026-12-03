package admin

import (
	"encoding/json"
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/crudgen"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// crudOptions 从全局配置取生成器参数。
func crudOptions() crudgen.Options {
	return crudgen.Options{WebDir: strings.TrimSpace(config.C.Crud.WebDir)}
}

// CrudGenerate POST /admin/crud.Crud/generate（仅超管，对齐 PHP isSuperAdmin）。
// 入参 {type, table, fields}；成功返回 {crudLog:{...}}。
func CrudGenerate(c *xf.Context) error {
	if !isSuperAdmin(c) {
		return response.FailCode(c, 401, "Only super administrators can operate", nil)
	}
	var d crudgen.Design
	if _, err := c.ReadJSON(&d); err != nil {
		return response.Fail(c, err.Error())
	}
	if d.Table.Name == "" || len(d.Fields) == 0 {
		return response.Fail(c, "Parameter error")
	}
	logID, err := crudgen.Generate(d, crudOptions())
	if err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Generated successfully", map[string]interface{}{
		"crudLog": map[string]interface{}{"id": logID},
	})
}

// CrudDelete POST /admin/crud.Crud/delete（仅超管）：反向删菜单/前端文件，crud_log→delete。
func CrudDelete(c *xf.Context) error {
	if !isSuperAdmin(c) {
		return response.FailCode(c, 401, "Only super administrators can operate", nil)
	}
	var p struct {
		ID int64 `json:"id"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if p.ID == 0 {
		return response.Fail(c, "Parameter error")
	}
	if err := crudgen.Delete(p.ID, crudOptions()); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, nil)
}

// CrudParseFieldData POST /admin/crud.Crud/parseFieldData：读已有表字段 → 设计器数据结构。
// 入参 {type, table}；type=db 时按 information_schema 反推。
func CrudParseFieldData(c *xf.Context) error {
	var p struct {
		Type  string `json:"type"`
		Table string `json:"table"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if p.Type != "db" || !crudgen.IsIdent(p.Table) {
		return response.Fail(c, "暂仅支持从数据库表导入")
	}
	td, err := crudgen.ShowTableData(db.T(p.Table))
	if err != nil {
		return response.Fail(c, err.Error())
	}
	columns := map[string]crudgen.FieldItem{}
	for _, col := range td.Columns {
		f := crudgen.ColumnToFieldItem(col)
		columns[f.Name] = f
	}
	empty := !tableHasRows(db.T(p.Table))
	return response.Success(c, map[string]interface{}{
		"columns": columns,
		"comment": td.Comment,
		"empty":   empty,
	})
}

func tableHasRows(prefixed string) bool {
	var rows []map[string]interface{}
	err := dbx.XStmt(prefixed).Limit(1).List(&rows)
	return err == nil && len(rows) > 0
}

// CrudGetFileData GET /admin/crud.Crud/getFileData?table=xxx&commonModel=0/1：
// 预计算默认生成路径（返回前端 design 所需的 modelFile/controllerFile/validateFile/webViewsDir）。
func CrudGetFileData(c *xf.Context) error {
	table := c.QueryParam("table")
	if table == "" {
		return response.Fail(c, "Parameter error")
	}
	pd, err := crudgen.ParseName(table)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	isCommon := c.QueryParam("commonModel") == "1"
	modelApp := "admin"
	if isCommon {
		modelApp = "common"
	}
	return response.Success(c, map[string]interface{}{
		"modelFile":      "app/" + modelApp + "/model/" + pd.PathJoined() + ".php",
		"controllerFile": pd.ControllerFile,
		"validateFile":   "app/admin/validate/" + pd.PathJoined() + ".php",
		"webViewsDir":    "web/src/views/backend/" + pd.Views,
	})
}

// CrudCheckCrudLog GET /admin/crud.Crud/checkCrudLog?table=xxx：该表最近一条 success 记录 id。
func CrudCheckCrudLog(c *xf.Context) error {
	table := c.QueryParam("table")
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("crud_log")).
		Where(dbx.Eq("table_name", table), dbx.Eq("status", "success")).
		Desc("id").Limit(1).List(&rows)
	id := 0
	if err == nil && len(rows) > 0 {
		id = int(toI64(rows[0]["id"]))
	}
	return response.Success(c, map[string]interface{}{"id": id})
}

// CrudLogStart POST /admin/crud.Crud/logStart {id}：从历史 crud_log 恢复设计数据（本地）。
func CrudLogStart(c *xf.Context) error {
	var p struct {
		ID int64 `json:"id"`
	}
	if _, err := c.ReadJSON(&p); err != nil || p.ID == 0 {
		return response.Fail(c, "Parameter error")
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("crud_log")).Where(dbx.Eq("id", p.ID)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return response.Fail(c, "Record not found")
	}
	row := rows[0]
	designJSON := asStr(row["table"])
	var d crudgen.Design
	if err := json.Unmarshal([]byte(designJSON), &d); err != nil {
		return response.Fail(c, "记录数据损坏")
	}
	// 附带目标表是否有数据（前端 rebuild 决策）。
	empty := true
	if crudgen.IsIdent(d.Table.Name) {
		empty = !tableHasRows(db.T(d.Table.Name))
	}
	return response.Success(c, map[string]interface{}{
		"table":  d.Table,
		"fields": d.Fields,
		"sync":   toI64(row["sync"]),
		"empty":  empty,
	})
}

// CrudGenerateCheck POST /admin/crud.Crud/generateCheck：冲突预检（表/控制器文件/菜单）。
// PHP 用 code=-1 承载冲突；此处返回 code=1 + {conflicts:{...}}，前端按布尔位提示。
func CrudGenerateCheck(c *xf.Context) error {
	var p struct {
		Table     string `json:"table"`
		FilePaths struct {
			Controller string `json:"controller"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(c.Body(), &p); err != nil || p.Table == "" {
		// 容错：直接接受 table + controllerFile 平铺
		var p2 struct {
			Table          string `json:"table"`
			ControllerFile string `json:"controllerFile"`
		}
		_ = json.Unmarshal(c.Body(), &p2)
		p.Table = p2.Table
		p.FilePaths.Controller = p2.ControllerFile
	}
	conflicts := map[string]interface{}{"menu": 0, "table": 0, "controller": false}
	if crudgen.IsIdent(p.Table) {
		if t := db.T(p.Table); db.TableExists(t) {
			conflicts["table"] = t
		}
		if pd, err := crudgen.ParseName(p.Table); err == nil {
			var r []map[string]interface{}
			if err := dbx.XStmt(db.T("admin_rule")).Where(dbx.Eq("name", pd.MenuName)).Limit(1).List(&r); err == nil && len(r) > 0 {
				conflicts["menu"] = toI64(r[0]["id"])
			}
		}
	}
	return response.Success(c, conflicts)
}

// CrudLogIndex GET /admin/crud.Log/index：CRUD 记录列表（通用 CRUD + lang 路径补充）。
func CrudLogIndex(c *xf.Context) error {
	page := atoiDef(c.QueryParam("page"), 1)
	limit := atoiDef(c.QueryParam("limit"), 10)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 10
	}
	stmt := dbx.XStmt(db.T("crud_log"))
	for _, cond := range crud.BuildSearchConds(crud.ParseSearch(c)) {
		stmt = stmt.Where(cond)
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
		if tn := asStr(r["table_name"]); tn != "" {
			if pd, perr := crudgen.ParseName(tn); perr == nil {
				r["lang_en"] = "web/src/lang/backend/en/" + pd.Lang + ".ts"
				r["lang_cn"] = "web/src/lang/backend/zh-cn/" + pd.Lang + ".ts"
			}
		}
	}
	return response.PageRemark(c, rows, total, auth.RouteRemark(auth.RouteNameFromPath(c.Path())))
}

// isSuperAdmin 当前管理员是否超管。
func isSuperAdmin(c *xf.Context) bool {
	a, ok := auth.CurrentAdminFromCtx(c)
	return ok && a.Super
}
