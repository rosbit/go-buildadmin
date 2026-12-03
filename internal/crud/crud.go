// Package crud 提供一个通用的「列表/新增/编辑/删除」基础库，
// 基于 dbx(map 扫描) 实现，无需为每个表编写独立的模型结构体，
// 让 admin 下绝大多数纯 CRUD 模块可以「一键接入」。
//
// 接口契约对齐现有 Vue 前端（web/src/utils/baTable.ts + web/src/api/common.ts）：
//   - GET  index?page&limit&quickSearch&order&search  → {code:1, data:{list,total,remark}}
//   - GET  edit?id=x                                  → {code:1, data:{row}}
//   - POST add / POST edit                             → {code:1}
//   - DELETE del?ids[]=1&ids[]=2                       → {code:1}
//   - POST sortable {move,target,direction}            → {code:1}
//
// 设计要点：
//   - 行与表单都以 map[string]interface{} 表示，列名即 JSON key（与 PHP 属性名一致，前端可直接用）。
//   - SearchFields：quickSearch 模糊搜索覆盖的列（OR 组合），为空则忽略。
//   - HiddenFields：从响应与写入中剔除的敏感列（如 password / salt）。
//   - OrderBy：列表默认排序，支持逗号分隔的多段，如 "weigh DESC,id DESC"。
//   - BeforeInsert / BeforeUpdate：钩子，用于校验或改写（如管理员密码哈希）。
package crud

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// Config 描述一个通用 CRUD 模块的表与字段行为。
type Config struct {
	Table        string
	SearchFields []string // quickSearch 模糊搜索覆盖的列（OR 组合）
	HiddenFields []string // 从响应/写入中剔除的敏感列
	// Relations 复刻 PHP 控制器的 withJoinTable：列表行按外键并上关联表的列，
	// 同时让「按关联列搜索」生效。只在列表带，PHP 的 edit 回显没有这些键。
	Relations    []Relation
	OrderBy      string // 列表默认排序，如 "id DESC" 或 "weigh DESC,id DESC"
	PrimaryKey   string // 主键列名，默认 "id"
	BeforeInsert func(item map[string]interface{}) error
	BeforeUpdate func(item map[string]interface{}) error
	// AfterQuery 在列表/编辑回显完成 normalize+hide 之后，对每行附加计算字段
	//（如附件的 suffix/full_url）。返回错误会以 Fail 响应。
	AfterQuery func(c *xf.Context, rows []map[string]interface{}) error
	// ExtendGET 提供 GET add 的响应体，并把同样的数据并进 GET edit 的响应。
	// PHP 把下拉数据源写在 add/edit 的 GET 分支里返回，省得再挂一个权限节点
	//（安全管理两个规则页的「控制器」清单就是这么给的）。声明了它的模块才会注册 GET add。
	ExtendGET func(c *xf.Context) map[string]interface{}
}

// CRUD 是某个具体表的通用增删改查实例。
type CRUD struct {
	cfg Config
}

// dummyBean 仅用于满足 dbx.Count/Delete 的 bean 参数；dbx 已通过 XStmt 显式指定表名，
// 实际 SQL 落在该表上，bean 自身的表映射被忽略。
type dummyBean struct{}

// New 构造一个 CRUD 实例，补齐默认排序与主键。
func New(cfg Config) *CRUD {
	if cfg.PrimaryKey == "" {
		cfg.PrimaryKey = "id"
	}
	if cfg.OrderBy == "" {
		cfg.OrderBy = cfg.PrimaryKey + " DESC"
	}
	return &CRUD{cfg: cfg}
}

// table 解析全表名。Config.Table 一律存不带前缀的短名（包级 var 初始化早于
// config.Load，禁止在此求值 db.T），运行时才拼 database.prefix。
func (crud *CRUD) table() string {
	return db.T(crud.cfg.Table)
}

// extendGET 取模块的 GET 附加数据；未声明时返回空 map（edit 响应就只有 row）。
func (crud *CRUD) extendGET(c *xf.Context) map[string]interface{} {
	if crud.cfg.ExtendGET == nil {
		return map[string]interface{}{}
	}
	if data := crud.cfg.ExtendGET(c); data != nil {
		return data
	}
	return map[string]interface{}{}
}

// AddGET 服务 GET <module>/add：只回下拉数据源，与 PHP 控制器 add() 的 GET 分支一致。
func (crud *CRUD) AddGET(c *xf.Context) error {
	return response.Success(c, crud.extendGET(c))
}

// Index 列表：quickSearch 模糊搜索（SearchFields 列 OR）+ 通用搜索 + 分页 + 排序。
func (crud *CRUD) Index(c *xf.Context) error {
	page := atoi(c.QueryParam("page"))
	limit := atoi(c.QueryParam("limit"))
	keyword := c.QueryParam("quickSearch")
	if keyword == "" {
		keyword = c.QueryParam("keyword")
	}
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 10
	}

	stmt := dbx.XStmt(crud.table())
	if keyword != "" && len(crud.cfg.SearchFields) > 0 {
		ors := make([]dbx.AndElem, 0, len(crud.cfg.SearchFields))
		for _, f := range crud.cfg.SearchFields {
			ors = append(ors, dbx.Op(f, "LIKE", "%"+escapeLike(keyword)+"%"))
		}
		stmt = stmt.Where(dbx.Or(ors...))
	}
	conds, noMatch, err := crud.searchConds(parseSearch(c))
	if err != nil {
		return response.Fail(c, err.Error())
	}
	if noMatch {
		// 关联表里没有匹配行：PHP 的 withJoin 走 INNER 侧 WHERE，同样一行都筛不出。
		return response.PageRemark(c, []map[string]interface{}{}, 0, auth.RouteRemark(auth.RouteNameFromPath(c.Path())))
	}
	for _, cond := range conds {
		stmt = stmt.Where(cond)
	}

	var total int64
	if total, err = stmt.Count(&dummyBean{}); err != nil {
		return response.Fail(c, err.Error())
	}

	var rows []map[string]interface{}
	if err = crud.applyOrder(stmt, c.QueryParam("order")).Limit(limit, (page-1)*limit).List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	// xorm 在 map 扫描时会把 CHAR/VARCHAR 等以 []byte 返回，Go 的 json 会将其 base64 编码，
	// 导致前端拿到的是 base64 串。这里统一转成 string 再返回。
	for _, row := range rows {
		normalizeRow(row)
	}
	crud.hide(rows)
	if err := crud.attachRelations(rows); err != nil {
		return response.Fail(c, err.Error())
	}
	if crud.cfg.AfterQuery != nil {
		if err := crud.cfg.AfterQuery(c, rows); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	// PHP 在通用列表 trait 里统一带 remark（traits/Backend.php:55），这里同样按请求路径取。
	return response.PageRemark(c, rows, total, auth.RouteRemark(auth.RouteNameFromPath(c.Path())))
}

// Add 新增：绑定 JSON(map)，执行 BeforeInsert 钩子后插入。
func (crud *CRUD) Add(c *xf.Context) error {
	item, err := readBodyMap(c)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	crud.clean(item)
	if crud.cfg.BeforeInsert != nil {
		if err := crud.cfg.BeforeInsert(item); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	crud.fillAudit(c, item, true)
	if err := dbx.XStmt(crud.table()).Insert(item); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, nil)
}

// Edit 同时承担两种语义（对齐前端 baTableApi.edit / postData）：
//   - GET  edit?id=x → 返回单行 {row}（编辑回显）
//   - POST edit      → 按主键更新
func (crud *CRUD) Edit(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		id := c.QueryParam(crud.cfg.PrimaryKey)
		if id == "" {
			id = c.QueryParam("id")
		}
		if id == "" {
			return response.Fail(c, "id required")
		}
		var rows []map[string]interface{}
		if err := dbx.XStmt(crud.table()).Where(dbx.Eq(crud.cfg.PrimaryKey, id)).Limit(1).List(&rows); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			return response.Fail(c, "record not found")
		}
		row := rows[0]
		normalizeRow(row)
		crud.hide([]map[string]interface{}{row})
		if crud.cfg.AfterQuery != nil {
			if err := crud.cfg.AfterQuery(c, []map[string]interface{}{row}); err != nil {
				return response.Fail(c, err.Error())
			}
		}
		data := crud.extendGET(c)
		data["row"] = row
		return response.Success(c, data)
	}

	item, err := readBodyMap(c)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	pkVal, ok := item[crud.cfg.PrimaryKey]
	if !ok || isZero(pkVal) {
		return response.Fail(c, crud.cfg.PrimaryKey+" required")
	}
	crud.clean(item)
	delete(item, crud.cfg.PrimaryKey) // 主键通过 WHERE 定位，不写入 SET
	if crud.cfg.BeforeUpdate != nil {
		if err := crud.cfg.BeforeUpdate(item); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	crud.fillAudit(c, item, false)
	affected, err := dbx.XStmt(crud.table()).Where(dbx.Eq(crud.cfg.PrimaryKey, toInt64(pkVal))).Update(item)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, map[string]int64{"affected": affected})
}

// Del 删除：兼容 DELETE ?ids[]=1&ids[]=2 与 JSON body {id|ids}。
func (crud *CRUD) Del(c *xf.Context) error {
	keys := parseIDs(c)
	if len(keys) == 0 {
		return response.Fail(c, "id required")
	}
	// Delete 的 bean 传一个空结构体：表名已由 XStmt 显式指定（xorm 的 session.Table 优先），
	// 空结构体不会带入任何列，仅用于满足 xorm 的 bean 参数要求。
	if err := dbx.XStmt(crud.table()).Where(dbx.In(crud.cfg.PrimaryKey, keys...)).Delete(&dummyBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, nil)
}

// Sortable 拖拽排序：交换 move 与 target 两行的 weigh，得到一个稳定且可重复的顺序。
func (crud *CRUD) Sortable(c *xf.Context) error {
	var p struct {
		Move   interface{} `json:"move"`
		Target interface{} `json:"target"`
	}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	if isZero(p.Move) || isZero(p.Target) {
		return response.Fail(c, "move and target required")
	}
	if !db.HasColumn(crud.table(), "weigh") {
		return response.Fail(c, "table has no weigh column")
	}
	weighOf := func(id interface{}) (int64, bool) {
		var rows []map[string]interface{}
		if err := dbx.XStmt(crud.table()).Cols("weigh").Where(dbx.Eq(crud.cfg.PrimaryKey, toInt64(id))).Limit(1).List(&rows); err != nil || len(rows) == 0 {
			return 0, false
		}
		return toInt64Value(rows[0]["weigh"]), true
	}
	mw, ok1 := weighOf(p.Move)
	tw, ok2 := weighOf(p.Target)
	if !ok1 || !ok2 {
		return response.Fail(c, "record not found")
	}
	if mw == tw {
		// 权重相同时拉开一点差距，保证交换后位置确实变化。
		tw++
	}
	if _, err := dbx.XStmt(crud.table()).Where(dbx.Eq(crud.cfg.PrimaryKey, toInt64(p.Move))).Update(map[string]interface{}{"weigh": tw}); err != nil {
		return response.Fail(c, err.Error())
	}
	if _, err := dbx.XStmt(crud.table()).Where(dbx.Eq(crud.cfg.PrimaryKey, toInt64(p.Target))).Update(map[string]interface{}{"weigh": mw}); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.Success(c, nil)
}

// ---- 内部辅助 ----

// fillAudit 复刻 BuildAdmin/PHP 控制器对审计列的自动填充：
//   - 新增时补 create_time / create_user（若不存在或调用方未提供）
//   - 新增与编辑都补 update_time / update_user
//
// 仅当目标表确实含有这些列时才写入。时间列类型按 information_schema 识别：
// datetime/timestamp 写 "2006-01-02 15:04:05"，否则（bigint 存 Unix 时间戳）写当前 Unix 秒。
// create_user / update_user 取当前鉴权管理员 id（未鉴权时回退为 0）。
func (crud *CRUD) fillAudit(c *xf.Context, item map[string]interface{}, isInsert bool) {
	nowUnix := time.Now().Unix()
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	isDT := func(col string) bool { return db.IsDateTime(crud.table(), col) }

	uid := int64(0)
	uname := ""
	if a, ok := auth.CurrentAdminFromCtx(c); ok {
		uid = a.ID
		uname = a.Username
	}
	// create_user/update_user 在不同表里既有 int（管理员 id）也有 varchar（用户名，
	// 如 ba_cms_label 存 'admin'）。按列类型决定写入 id 还是用户名。
	userVal := func(col string) interface{} {
		if db.IsNumeric(crud.table(), col) {
			return uid
		}
		if uname != "" {
			return uname
		}
		return uid
	}

	if isInsert {
		if db.HasColumn(crud.table(), "create_time") && item["create_time"] == nil {
			if isDT("create_time") {
				item["create_time"] = nowStr
			} else {
				item["create_time"] = nowUnix
			}
		}
		if db.HasColumn(crud.table(), "create_user") && item["create_user"] == nil {
			item["create_user"] = userVal("create_user")
		}
	}
	if db.HasColumn(crud.table(), "update_time") {
		if isDT("update_time") {
			item["update_time"] = nowStr
		} else {
			item["update_time"] = nowUnix
		}
	}
	if db.HasColumn(crud.table(), "update_user") && item["update_user"] == nil {
		item["update_user"] = userVal("update_user")
	}
}

func (crud *CRUD) applyOrder(stmt *dbx.DBXStmt, orderParam string) *dbx.DBXStmt {
	order := strings.TrimSpace(orderParam)
	if order == "" {
		order = crud.cfg.OrderBy
	}
	// 前端排序参数形如 "weigh,ascending" / "id,descending"。
	if parts := strings.Split(order, ","); len(parts) == 2 {
		switch strings.ToLower(strings.TrimSpace(parts[1])) {
		case "ascending", "asc":
			order = parts[0] + " ASC"
		case "descending", "desc":
			order = parts[0] + " DESC"
		}
	}
	for _, p := range parseOrder(order) {
		// 白名单：字段名只允许字母数字下划线，避免 order by 注入。
		if !isIdent(p.field) {
			continue
		}
		if p.desc {
			stmt = stmt.Desc(p.field)
		} else {
			stmt = stmt.Asc(p.field)
		}
	}
	return stmt
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

type orderPart struct {
	field string
	desc  bool
}

func parseOrder(s string) []orderPart {
	var out []orderPart
	for _, seg := range strings.Split(s, ",") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		fields := strings.Fields(seg)
		field := fields[0]
		desc := len(fields) > 1 && strings.EqualFold(fields[1], "DESC")
		out = append(out, orderPart{field: field, desc: desc})
	}
	return out
}

func (crud *CRUD) hide(rows []map[string]interface{}) {
	for _, row := range rows {
		for _, h := range crud.cfg.HiddenFields {
			delete(row, h)
		}
	}
}

func (crud *CRUD) clean(item map[string]interface{}) {
	for _, h := range crud.cfg.HiddenFields {
		delete(item, h)
	}
}

// ---- 通用搜索（前端 table.filter.search）----

type searchCond struct {
	Field    string `json:"field"`
	Val      string `json:"val"`
	Operator string `json:"operator"`
	Render   string `json:"render"`
}

func parseSearch(c *xf.Context) []searchCond {
	q := c.QueryParams()
	var out []searchCond
	// 形式一：search=[{"field":"status","val":"1","operator":"eq"}]
	if raw := q.Get("search"); raw != "" {
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, "[") {
			_ = json.Unmarshal([]byte(raw), &out)
			return out
		}
	}
	// 形式二：axios 默认把数组序列化成 search[0][field]=...&search[0][val]=...
	byIdx := map[int]*searchCond{}
	for k, vs := range q {
		if !strings.HasPrefix(k, "search[") || len(vs) == 0 {
			continue
		}
		rest := strings.TrimPrefix(k, "search[")
		end := strings.Index(rest, "]")
		if end <= 0 {
			continue
		}
		idx, err := strconv.Atoi(rest[:end])
		if err != nil {
			continue
		}
		key := strings.Trim(rest[end+1:], "[]")
		if key == "" {
			continue
		}
		if byIdx[idx] == nil {
			byIdx[idx] = &searchCond{}
		}
		switch key {
		case "field":
			byIdx[idx].Field = vs[0]
		case "val":
			byIdx[idx].Val = vs[0]
		case "operator":
			byIdx[idx].Operator = vs[0]
		case "render":
			byIdx[idx].Render = vs[0]
		}
	}
	idxs := make([]int, 0, len(byIdx))
	for i := range byIdx {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	for _, i := range idxs {
		out = append(out, *byIdx[i])
	}
	return out
}

// buildSearchConds 对齐 PHP Backend::queryBuilder 的通用搜索协议（v2.3.9）：
// 操作符 = <> LIKE NOT LIKE > >= < <= FIND_IN_SET IN NOT IN NULL NOT NULL RANGE NOT RANGE，
// 别名 eq/ne/gt/egt/lt/elt，render=datetime 的时间值转 unix 秒。
func buildSearchConds(filters []searchCond) []dbx.Cond {
	var conds []dbx.Cond
	for _, f := range filters {
		if !isIdent(f.Field) {
			continue
		}
		op := searchOpAlias(strings.ToUpper(strings.TrimSpace(f.Operator)))
		// PHP 对 NULL/NOT NULL 不要求 val 非空；其余操作符空值跳过。
		if f.Val == "" && op != "NULL" && op != "NOT NULL" {
			continue
		}
		// 日期时间渲染列：底层是 int 时间戳（PHP strtotime 等价转换）。
		if f.Render == "datetime" {
			switch op {
			case "RANGE", "NOT RANGE":
				parts := strings.SplitN(f.Val, ",", 2)
				if len(parts) < 2 {
					continue
				}
				t0, ok0 := phpStrtotime(parts[0])
				t1, ok1 := phpStrtotime(parts[1])
				if !ok0 || !ok1 {
					continue
				}
				if op == "RANGE" {
					conds = append(conds, dbx.Op(f.Field, ">=", t0), dbx.Op(f.Field, "<=", t1))
				} else {
					conds = append(conds, dbx.Op(f.Field, "<", t0), dbx.Op(f.Field, ">", t1))
				}
				continue
			case "NULL", "NOT NULL":
				conds = append(conds, nullCond(f.Field, op == "NOT NULL"))
				continue
			default:
				ts, ok := phpStrtotime(f.Val)
				if !ok {
					continue
				}
				conds = append(conds, dbx.Eq(f.Field, ts))
				continue
			}
		}
		switch op {
		case "EQ", "=", "":
			conds = append(conds, dbx.Eq(f.Field, f.Val))
		case "NEQ", "!=", "<>":
			conds = append(conds, dbx.Op(f.Field, "<>", f.Val))
		case "LIKE":
			conds = append(conds, dbx.Op(f.Field, "LIKE", "%"+escapeLike(f.Val)+"%"))
		case "NOT LIKE":
			conds = append(conds, dbx.Op(f.Field, "NOT LIKE", "%"+escapeLike(f.Val)+"%"))
		case ">", ">=", "<", "<=":
			conds = append(conds, dbx.Op(f.Field, op, f.Val))
		case "RANGE", "NOT RANGE":
			// PHP 半开区间：只给一头时退化为 >=/<=（NOT RANGE 为 </>），两头齐是 BETWEEN。
			parts := strings.SplitN(f.Val, ",", 2)
			low, high := "", ""
			if len(parts) == 2 {
				low, high = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			} else {
				low = strings.TrimSpace(parts[0])
			}
			switch {
			case low == "" && high == "":
				continue
			case low == "":
				if op == "RANGE" {
					conds = append(conds, dbx.Op(f.Field, "<=", high))
				} else {
					conds = append(conds, dbx.Op(f.Field, ">", high))
				}
			case high == "":
				if op == "RANGE" {
					conds = append(conds, dbx.Op(f.Field, ">=", low))
				} else {
					conds = append(conds, dbx.Op(f.Field, "<", low))
				}
			default:
				conds = append(conds, dbx.Op(f.Field, ">=", low), dbx.Op(f.Field, "<=", high))
			}
		case "FIND_IN_SET":
			// MySQL 无参版本；值内联前先做 SQL 单引号转义。
			conds = append(conds, dbx.Sql(fmt.Sprintf("FIND_IN_SET(%s, `%s`)", sqlLiteral(f.Val), f.Field)))
		case "IN", "NOT IN":
			items := strings.Split(f.Val, ",")
			vals := make([]interface{}, 0, len(items))
			for _, it := range items {
				if it = strings.TrimSpace(it); it != "" {
					vals = append(vals, it)
				}
			}
			if len(vals) == 0 {
				continue
			}
			if op == "IN" {
				conds = append(conds, dbx.In(f.Field, vals...))
			} else {
				conds = append(conds, dbx.NotIn(f.Field, vals...))
			}
		case "NULL":
			conds = append(conds, nullCond(f.Field, false))
		case "NOT NULL":
			conds = append(conds, nullCond(f.Field, true))
		}
	}
	return conds
}

// searchOpAlias 对应 PHP getOperatorByAlias。
func searchOpAlias(op string) string {
	switch op {
	case "NE":
		return "<>"
	case "EQ":
		return "="
	case "GT":
		return ">"
	case "EGT":
		return ">="
	case "LT":
		return "<"
	case "ELT":
		return "<="
	}
	return op
}

// nullCond 组装 `field IS [NOT] NULL`（字段名已过 isIdent 白名单）。
func nullCond(field string, not bool) dbx.Cond {
	if not {
		return dbx.Sql(fmt.Sprintf("`%s` IS NOT NULL", field))
	}
	return dbx.Sql(fmt.Sprintf("`%s` IS NULL", field))
}

// sqlLiteral 把值包装成单引号 SQL 字面量（反斜杠与单引号转义）。
func sqlLiteral(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "'", `\'`)
	return "'" + s + "'"
}

// phpStrtotime 近似 PHP strtotime：unix 秒原样接受，其余按常用日期/时间格式解析。
func phpStrtotime(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	layouts := []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02", "2006/1/2"}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t.Unix(), true
		}
	}
	return 0, false
}

// escapeLike 转义 LIKE 通配符，避免用户输入 % / _ 把查询放大成全表匹配。
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "%", "\\%")
	s = strings.ReplaceAll(s, "_", "\\_")
	return s
}

// ---- 通用请求解析 ----

func readBodyMap(c *xf.Context) (map[string]interface{}, error) {
	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return nil, err
	}
	if item == nil {
		return nil, errEmptyBody
	}
	return item, nil
}

var errEmptyBody = &simpleError{"empty body"}

type simpleError struct{ s string }

func (e *simpleError) Error() string { return e.s }

// parseIDs 兼容三种 id 传参：query 的 ids[]/ids、JSON body 的 ids/id。
func parseIDs(c *xf.Context) []interface{} {
	var keys []interface{}
	q := c.QueryParams()
	for _, k := range []string{"ids[]", "ids"} {
		for _, v := range q[k] {
			for _, seg := range strings.Split(v, ",") {
				if seg = strings.TrimSpace(seg); seg != "" {
					keys = append(keys, toInt64(seg))
				}
			}
		}
	}
	if len(keys) > 0 {
		return keys
	}
	var f struct {
		Id  interface{}   `json:"id"`
		Ids []interface{} `json:"ids"`
	}
	if _, err := c.ReadJSON(&f); err == nil {
		for _, v := range f.Ids {
			keys = append(keys, toInt64(v))
		}
		if len(keys) == 0 && f.Id != nil {
			keys = append(keys, toInt64(f.Id))
		}
	}
	return keys
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// normalizeRow 把行内 []byte 值转成 string（xorm map 扫描行为），避免 JSON 被 base64 编码。
func normalizeRow(row map[string]interface{}) {
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
}

func isZero(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return true
	case int:
		return x == 0
	case int64:
		return x == 0
	case float64:
		return x == 0
	case string:
		return x == ""
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr {
		return rv.IsNil()
	}
	return false
}

// toInt64 把 JSON 反序列化得到的 float64 数值规整为 int64，
// 避免 xorm 在 IN / EQ 比较整数列时因浮点字面量（如 1.0）产生类型不匹配。
func toInt64(v interface{}) interface{} {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
	case string:
		// query 中的 id 一律是字符串，整型主键需要转成数字，避免 MySQL 隐式转换导致索引失效。
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n
		}
	}
	return v
}

func toInt64Value(v interface{}) int64 {
	switch x := toInt64(v).(type) {
	case int64:
		return x
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}
