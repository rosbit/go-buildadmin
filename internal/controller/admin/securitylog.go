package admin

import (
	"encoding/json"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// ── 规则表（通用 CRUD 实例，PHP 侧为 trait + 定制 add/edit 的 controller_as 派生）──

var dataRecycleCRUD = crud.New(crud.Config{
	Table:        "security_data_recycle",
	SearchFields: []string{"name", "controller"},
	OrderBy:      "id DESC",
	BeforeInsert: SecurityRuleBeforeSave,
	BeforeUpdate: SecurityRuleBeforeSave,
	ExtendGET:    DataRecycleExtendGET,
})

var sensitiveDataCRUD = crud.New(crud.Config{
	Table:        "security_sensitive_data",
	SearchFields: []string{"name", "controller"},
	OrderBy:      "id DESC",
	AfterQuery:   SensitiveDataAfterQuery,
	BeforeInsert: SecurityRuleBeforeSave,
	BeforeUpdate: SecurityRuleBeforeSave,
	ExtendGET:    SensitiveDataExtendGET,
})

func DataRecycleIndex(c *xf.Context) error    { return dataRecycleCRUD.Index(c) }
func DataRecycleAdd(c *xf.Context) error      { return dataRecycleCRUD.Add(c) }
func DataRecycleAddGET(c *xf.Context) error   { return dataRecycleCRUD.AddGET(c) }
func SensitiveDataAddGET(c *xf.Context) error { return sensitiveDataCRUD.AddGET(c) }
func DataRecycleEdit(c *xf.Context) error     { return dataRecycleCRUD.Edit(c) }
func DataRecycleDel(c *xf.Context) error      { return dataRecycleCRUD.Del(c) }
func SensitiveDataIndex(c *xf.Context) error  { return sensitiveDataCRUD.Index(c) }
func SensitiveDataAdd(c *xf.Context) error    { return sensitiveDataCRUD.Add(c) }
func SensitiveDataEdit(c *xf.Context) error   { return sensitiveDataCRUD.Edit(c) }
func SensitiveDataDel(c *xf.Context) error    { return sensitiveDataCRUD.Del(c) }

// ── 日志表 ──

var dataRecycleLogCRUD = crud.New(crud.Config{
	Table:        "security_data_recycle_log",
	SearchFields: []string{"ip"},
	OrderBy:      "id DESC",
	Relations: []crud.Relation{
		{Key: "recycle", Table: "security_data_recycle", FK: "recycle_id", Fields: []string{"name", "controller_as"}},
		{Key: "admin", Table: "admin", FK: "admin_id", Fields: []string{"nickname"}},
	},
})

var sensitiveDataLogCRUD = crud.New(crud.Config{
	Table:        "security_sensitive_data_log",
	SearchFields: []string{"ip", "data_field"},
	OrderBy:      "id DESC",
	Relations: []crud.Relation{
		{Key: "sensitive", Table: "security_sensitive_data", FK: "sensitive_id", Fields: []string{"name", "controller_as"}},
		{Key: "admin", Table: "admin", FK: "admin_id", Fields: []string{"nickname"}},
	},
})

func DataRecycleLogIndex(c *xf.Context) error   { return dataRecycleLogCRUD.Index(c) }
func DataRecycleLogDel(c *xf.Context) error     { return dataRecycleLogCRUD.Del(c) }
func SensitiveDataLogIndex(c *xf.Context) error { return sensitiveDataLogCRUD.Index(c) }
func SensitiveDataLogDel(c *xf.Context) error   { return sensitiveDataLogCRUD.Del(c) }

// ── 详情（info）──

// DataRecycleLogInfo 回收日志详情（GET /admin/security.DataRecycleLog/info?id=）。
// PHP info 用 withJoin 关联 recycle/admin 并把 data 的 JSON 递归解码后回 {row}。
func DataRecycleLogInfo(c *xf.Context) error {
	id := toI64(c.QueryParam("id"))
	if id == 0 {
		return response.Fail(c, "id required")
	}
	var rows []map[string]interface{}
	err := queryRows(&rows, "SELECT l.*, r.name AS _recycle_name, a.username AS _admin_username FROM "+
		db.T("security_data_recycle_log")+" l LEFT JOIN "+db.T("security_data_recycle")+
		" r ON l.recycle_id = r.id LEFT JOIN "+db.T("admin")+" a ON l.admin_id = a.id WHERE l.id = ?", id)
	if err != nil || len(rows) == 0 {
		return response.Fail(c, "Record not found")
	}
	row := rows[0]
	if ds, ok := row["data"].(string); ok {
		var d interface{}
		if err := json.Unmarshal([]byte(ds), &d); err == nil {
			row["data"] = d
		}
	}
	return response.Success(c, map[string]interface{}{"row": row})
}

// SensitiveDataLogInfo 敏感数据日志详情。
func SensitiveDataLogInfo(c *xf.Context) error {
	id := toI64(c.QueryParam("id"))
	if id == 0 {
		return response.Fail(c, "id required")
	}
	var rows []map[string]interface{}
	err := queryRows(&rows, "SELECT l.*, s.name AS _sensitive_name, a.username AS _admin_username FROM "+
		db.T("security_sensitive_data_log")+" l LEFT JOIN "+db.T("security_sensitive_data")+
		" s ON l.sensitive_id = s.id LEFT JOIN "+db.T("admin")+" a ON l.admin_id = a.id WHERE l.id = ?", id)
	if err != nil || len(rows) == 0 {
		return response.Fail(c, "Record not found")
	}
	return response.Success(c, map[string]interface{}{"row": rows[0]})
}

// ── 还原 / 回滚 ──

// DataRecycleLogRestore 还原回收数据（POST /admin/security.DataRecycleLog/restore）。
// 复刻 PHP：逐条把 data JSON 插回原表（含原主键，冲突即整体报错回滚本条链），
// 成功后删除日志行；count>0 → success。
func DataRecycleLogRestore(c *xf.Context) error {
	ids := crud.ParseIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "id required")
	}
	count := 0
	for _, rawID := range ids {
		id := toI64(rawID)
		var rows []map[string]interface{}
		if err := queryRows(&rows, "SELECT * FROM "+db.T("security_data_recycle_log")+" WHERE id = ?", id); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			continue
		}
		row := rows[0]
		tbl := asStrX(row["data_table"])
		if tbl == "" || !isIdentStr(tbl) {
			return response.Fail(c, "invalid data_table")
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(asStrX(row["data"])), &data); err != nil {
			return response.Fail(c, "corrupt recycle data: "+err.Error())
		}
		if len(data) == 0 {
			continue
		}
		// 快照列名来自本库表结构，过滤非法列名后整行插回（原主键保留）。
		clean := make(map[string]interface{}, len(data))
		for k, v := range data {
			if isIdentStr(k) {
				clean[k] = v
			}
		}
		if err := insertRow(db.T(tbl), clean); err != nil {
			return response.Fail(c, err.Error())
		}
		if err := dbx.XStmt(db.T("security_data_recycle_log")).Where(dbx.Eq("id", id)).Delete(&dashBean{}); err != nil {
			return response.Fail(c, err.Error())
		}
		count++
	}
	if count == 0 {
		return response.Fail(c, "No rows were restore")
	}
	return response.Success(c, nil)
}

// SensitiveDataLogRollback 回滚敏感字段（POST /admin/security.SensitiveDataLog/rollback）。
// 复刻 PHP：UPDATE 原表 set data_field = before WHERE primary_key = id_value，删日志行。
func SensitiveDataLogRollback(c *xf.Context) error {
	ids := crud.ParseIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "id required")
	}
	count := 0
	for _, rawID := range ids {
		id := toI64(rawID)
		var rows []map[string]interface{}
		if err := queryRows(&rows, "SELECT * FROM "+db.T("security_sensitive_data_log")+" WHERE id = ?", id); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			continue
		}
		row := rows[0]
		tbl := asStrX(row["data_table"])
		field := asStrX(row["data_field"])
		pk := asStrX(row["primary_key"])
		if !isIdentStr(tbl) || !isIdentStr(field) || !isIdentStr(pk) {
			return response.Fail(c, "invalid column")
		}
		var beforeArg interface{}
		if row["before"] != nil {
			beforeArg = asStrX(row["before"])
		}
		idArg := interface{}(asStrX(row["id_value"]))
		if n := toI64(row["id_value"]); n != 0 {
			idArg = n
		}
		affected, err := dbx.XStmt(db.T(tbl)).Where(dbx.Eq(pk, idArg)).
			Update(map[string]interface{}{field: beforeArg})
		if err != nil {
			return response.Fail(c, err.Error())
		}
		// PHP `if (Db::...->update(...))`：0 行受影响（目标行已不存在）为假，不删日志、不计数。
		if affected == 0 {
			continue
		}
		if err := dbx.XStmt(db.T("security_sensitive_data_log")).Where(dbx.Eq("id", id)).Delete(&dashBean{}); err != nil {
			return response.Fail(c, err.Error())
		}
		count++
	}
	if count == 0 {
		return response.Fail(c, "No rows were rollback")
	}
	return response.Success(c, nil)
}

func asStrX(v interface{}) string {
	s, _ := normalizeStr(v).(string)
	return s
}

func normalizeStr(v interface{}) interface{} {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

// insertRow 通用插回（恢复路径列名未知，不能复用 crud.Add 的白名单）。
func insertRow(table string, data map[string]interface{}) error {
	return dbx.XStmt(table).Insert(data)
}
