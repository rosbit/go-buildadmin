package crudgen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
	"go-buildadmin/internal/genreg"
)

// Design 是一次 generate 提交的完整设计（对齐 PHP {type, table, fields}）。
type Design struct {
	Type   string      `json:"type"` // create|db|log|ai（sql 与 PHP 一致未实现）
	Table  TableDesign `json:"table"`
	Fields []FieldItem `json:"fields"`
}

type TableDesign struct {
	Name              string         `json:"name"`
	Comment           string         `json:"comment"`
	QuickSearchFields []string       `json:"quickSearchField"`
	FormFields        []string       `json:"formFields"`
	ColumnFields      []string       `json:"columnFields"`
	DefaultSortField  string         `json:"defaultSortField"`
	DefaultSortType   string         `json:"defaultSortType"`
	Rebuild           string         `json:"rebuild"` // Yes/No
	WebViewsDir       string         `json:"webViewsDir"`
	DesignChanges     []DesignChange `json:"designChange"`
}

type DesignChange struct {
	Type    string `json:"type"` // change-field-name/del-field/add-field/change-field-attr/change-field-order
	Index   int    `json:"index"`
	OldName string `json:"oldName"`
	NewName string `json:"newName"`
	Sync    bool   `json:"sync"`
	After   string `json:"after"`
}

// Options 生成器运行参数（来自 config.yaml crud 段）。
type Options struct {
	// WebDir 前端源码目录（生成 vue/语言包的位置），空则跳过前端产出。
	WebDir string
}

// Generate 主流程（对齐 PHP Crud::generate 的时序，产出物差异见包注释）：
// crud_log(start) → 表 DDL → 菜单 → 前端文件 → crud_log(success, fields=ModuleConfig)。
// 任一步失败 → crud_log(error) 并返回错误。
func Generate(d Design, opt Options) (int64, error) {
	if !IsIdent(d.Table.Name) {
		return 0, fmt.Errorf("非法表名: %s", d.Table.Name)
	}
	pd, err := ParseName(d.Table.WebViewsDir)
	if err != nil {
		pd, err = ParseName(d.Table.Name)
		if err != nil {
			return 0, err
		}
	}

	logID, err := recordStatus(0, "start", d, pd)
	if err != nil {
		return 0, err
	}
	if err := doGenerate(d, pd, opt); err != nil {
		recordStatus(logID, "error", d, pd)
		return logID, err
	}
	recordStatus(logID, "success", d, pd)
	genreg.Reload()
	return logID, nil
}

func doGenerate(d Design, pd *PathData, opt Options) error {
	// 1) 数据表
	if err := applyTableDDL(d); err != nil {
		return err
	}
	// 2) 菜单/权限节点
	if err := createMenu(pd, d.Table.Comment); err != nil {
		return err
	}
	// 3) 前端文件（WebDir 未配置则跳过——生产部署可只挂产物）
	if opt.WebDir != "" {
		files, err := renderFrontend(d, pd)
		if err != nil {
			return err
		}
		for path, content := range files {
			full := filepath.Join(opt.WebDir, path)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyTableDDL create/rebuild 全量建表；db 来源应用 designChange 增量。
func applyTableDDL(d Design) error {
	prefixed := db.T(d.Table.Name)
	exists := db.TableExists(prefixed)
	rebuild := strings.EqualFold(d.Table.Rebuild, "yes") || d.Type == "create"

	if exists && d.Type == "db" && len(d.Table.DesignChanges) > 0 {
		return applyDesignChanges(d)
	}
	if exists {
		if !rebuild {
			return nil // 表存在且不重建：直接用现有表（db 无变更场景）
		}
		if hasData := tableHasData(prefixed); hasData {
			return fmt.Errorf("表 %s 已有数据，禁止重建", d.Table.Name)
		}
		if _, err := dbx.DB.Exec("DROP TABLE " + db.Quote(prefixed)); err != nil {
			return err
		}
	}
	columns := make([]Column, 0, len(d.Fields))
	pk := ""
	for _, f := range d.Fields {
		col := fieldToColumn(f)
		columns = append(columns, col)
		if f.PrimaryKey && pk == "" {
			pk = f.Name
		}
	}
	if pk == "" {
		return fmt.Errorf("必须指定一个主键字段")
	}
	return execRaw(CreateTableSQL(prefixed, d.Table.Comment, columns, pk))
}

func tableHasData(prefixed string) bool {
	var rows []map[string]interface{}
	err := dbx.XStmt(prefixed).Limit(1).List(&rows)
	return err == nil && len(rows) > 0
}

func applyDesignChanges(d Design) error {
	prefixed := db.T(d.Table.Name)
	byName := map[string]FieldItem{}
	for _, f := range d.Fields {
		byName[f.Name] = f
	}
	// 先改名/删除，再属性与顺序（PHP 同策略）。
	for _, pass := range []int{0, 1} {
		for _, ch := range d.Table.DesignChanges {
			if !ch.Sync {
				continue
			}
			switch ch.Type {
			case "change-field-name":
				if pass != 0 {
					continue
				}
				f, ok := byName[ch.NewName]
				if !ok || !IsIdent(ch.OldName) || !IsIdent(ch.NewName) {
					continue
				}
				if err := execRaw(fmt.Sprintf("ALTER TABLE %s CHANGE COLUMN %s %s %s",
					db.Quote(prefixed), db.Quote(ch.OldName), db.Quote(ch.NewName), colDef(fieldToColumn(f)))); err != nil {
					return err
				}
			case "del-field":
				if pass != 0 {
					continue
				}
				if IsIdent(ch.OldName) {
					if err := execRaw(DropColumnSQL(prefixed, ch.OldName)); err != nil {
						return err
					}
				}
			case "add-field":
				if pass != 1 {
					continue
				}
				f, ok := byName[ch.NewName]
				if !ok {
					continue
				}
				if err := execRaw(AddColumnSQL(prefixed, fieldToColumn(f), ch.After)); err != nil {
					return err
				}
			case "change-field-attr":
				if pass != 1 {
					continue
				}
				f, ok := byName[ch.NewName]
				if !ok || !IsIdent(ch.NewName) {
					continue
				}
				if err := execRaw(fmt.Sprintf("ALTER TABLE %s CHANGE COLUMN %s %s %s",
					db.Quote(prefixed), db.Quote(ch.NewName), db.Quote(ch.NewName), colDef(fieldToColumn(f)))); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// fieldToColumn 设计字段 → DDL 列。
func fieldToColumn(f FieldItem) Column {
	col := Column{
		ColumnName:    f.Name,
		DataType:      strings.ToLower(f.Type),
		ColumnType:    buildColumnType(f),
		ColumnComment: f.Comment,
		IsNullable:    f.Null,
	}
	// 防御：NOT NULL 数字列未显式给默认值时补 0——原版向导把 weigh/number 拖入
	// 字段库即自带 default:0（crud/index.ts fieldItem 预设），API/历史数据缺省时
	// 会建出「NOT NULL 无默认」列，表单不含该字段时插入报 MySQL 严格模式 1364。
	if !col.IsNullable && col.Extra != "auto_increment" && col.ColumnDefault == nil &&
		f.DefaultType != "NULL" {
		switch col.DataType {
		case "int", "bigint", "smallint", "tinyint", "mediumint", "decimal", "numeric", "float", "double":
			zero := "0"
			col.ColumnDefault = &zero
		}
	}
	if f.AutoIncrement {
		col.Extra = "auto_increment"
		col.IsNullable = false
	}
	if f.Default != nil && f.DefaultType == "INPUT" {
		s := fmt.Sprint(f.Default)
		col.ColumnDefault = &s
	} else if f.DefaultType == "EMPTY STRING" {
		s := ""
		col.ColumnDefault = &s
	} else if f.DefaultType == "NULL" {
		col.IsNullable = true
		col.ColumnDefault = nil
	}
	return col
}

func buildColumnType(f FieldItem) string {
	t := strings.ToLower(f.Type)
	switch t {
	case "enum", "set":
		if f.DataType != "" && strings.HasPrefix(f.DataType, t) {
			return f.DataType
		}
		quots := make([]string, 0)
		if d, ok := ParseCommentDict(f.Name, f.Comment); ok {
			for _, p := range d.Pairs {
				quots = append(quots, "'"+p[0]+"'")
			}
		}
		if len(quots) == 0 {
			quots = []string{"'opt0'", "'opt1'"}
		}
		return t + "(" + strings.Join(quots, ",") + ")"
	case "decimal", "float", "double":
		if f.Precision > 0 {
			return fmt.Sprintf("%s(%d,%d)", t, f.Precision, f.Scale)
		}
		if f.Length > 0 {
			return fmt.Sprintf("%s(%d)", t, f.Length)
		}
		return t
	case "varchar", "char":
		if f.Length > 0 {
			return fmt.Sprintf("%s(%d)", t, f.Length)
		}
		if t == "varchar" {
			return "varchar(255)"
		}
		return t
	case "int", "bigint", "smallint", "tinyint", "mediumint":
		out := t
		if f.Length > 0 && t != "tinyint" {
			out = fmt.Sprintf("%s(%d)", t, f.Length)
		}
		if t == "tinyint" && f.Length == 1 {
			out = "tinyint(1)"
		}
		if f.Unsigned {
			out += " unsigned"
		}
		return out
	}
	return t
}

// ── crud_log ──

// recordStatus 写/更新 crud_log。status=start 时插入；success/error 更新既有行，
// 同时把 ModuleConfig 写进 fields 列（genreg 的运行期注册数据，
// 与 PHP「fields=字段元数据」不同形但同为 text JSON，PHP 侧记录互不影响）。
func recordStatus(id int64, status string, d Design, pd *PathData) (int64, error) {
	now := time.Now().Unix()
	designJSON, _ := json.Marshal(d)
	mc := ModuleConfigFor(d, pd)
	mcJSON, _ := json.Marshal(mc)
	if status == "start" {
		res, err := dbx.DB.Exec(
			"INSERT INTO "+db.Quote(db.T("crud_log"))+" (table_name,comment,`table`,fields,sync,status,connection,create_time) VALUES (?,?,?,?,?,?,?,?)",
			d.Table.Name, d.Table.Comment, string(designJSON), string(mcJSON), 0, "start", "", now)
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil || id == 0 {
			// 兜底：回读最新一行（自增主键）。
			var rows []map[string]interface{}
			if e := dbx.XStmt(db.T("crud_log")).Desc("id").Limit(1).List(&rows); e == nil && len(rows) > 0 {
				id = toI64(normalizeOne(rows[0])["id"])
			}
		}
		return id, nil
	}
	_, err := dbx.XStmt(db.T("crud_log")).Where(dbx.Eq("id", id)).
		Update(map[string]interface{}{"status": status, "table": string(designJSON), "fields": string(mcJSON)})
	return id, err
}

// ModuleConfigFor 从设计推导运行时模块配置（genreg 消费）。
func ModuleConfigFor(d Design, pd *PathData) genreg.ModuleConfig {
	quick := d.Table.QuickSearchFields
	if len(quick) == 0 {
		for _, f := range d.Fields {
			if f.DesignType == "string" && len(quick) < 3 {
				quick = append(quick, f.Name)
			}
		}
	}
	order := "id DESC"
	if d.Table.DefaultSortField != "" {
		dir := "ASC"
		if strings.EqualFold(d.Table.DefaultSortType, "desc") {
			dir = "DESC"
		}
		order = d.Table.DefaultSortField + " " + dir + ", id DESC"
	}
	hidden := []string{}
	for _, f := range d.Fields {
		if f.DesignType == "password" {
			hidden = append(hidden, f.Name)
		}
	}
	return genreg.ModuleConfig{
		ControllerPath: pd.PathJoined(),
		Table:          d.Table.Name,
		SearchFields:   quick,
		OrderBy:        order,
		HiddenFields:   hidden,
	}
}

func createMenu(pd *PathData, comment string) error {
	menuName := pd.MenuName
	var exists []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_rule")).Where(dbx.Eq("name", menuName)).Limit(1).List(&exists); err == nil && len(exists) > 0 {
		return nil // 已存在跳过（PHP Menu::create 'ignore' 语义）
	}
	now := time.Now().Unix()
	title := comment
	if title == "" {
		title = pd.OriginalName
	}
	title = strings.TrimSuffix(title, "表") + "管理"
	pid, err := ensureMenuDirs(pd.Path, now)
	if err != nil {
		return err
	}
	component := "/src/views/backend/" + pd.Views + "/index.vue"
	menuID, err := insertRule(pid, "menu", title, menuName, menuName, map[string]interface{}{
		"menu_type": "tab", "keepalive": 1, "component": component,
	}, now)
	if err != nil {
		return err
	}
	for _, btn := range []struct{ suffix, title string }{
		{"/index", "查看"}, {"/add", "添加"}, {"/edit", "编辑"}, {"/del", "删除"}, {"/sortable", "快速排序"},
	} {
		if _, err := insertRule(menuID, "button", btn.title, menuName+btn.suffix, "", map[string]interface{}{}, now); err != nil {
			return err
		}
	}
	return nil
}

func ensureMenuDirs(dirs []string, now int64) (int64, error) {
	pid := int64(0)
	for _, dseg := range dirs {
		var rows []map[string]interface{}
		q := dbx.XStmt(db.T("admin_rule")).Where(dbx.Eq("type", "menu_dir"), dbx.Eq("title", dseg)).Where(dbx.Eq("pid", pid))
		if err := q.Limit(1).List(&rows); err == nil && len(rows) > 0 {
			pid = toI64(rows[0]["id"])
			continue
		}
		// name 与 path 用完整目录段（PHP 同款），title 用段名。
		id, err := insertRule(pid, "menu_dir", dseg, dseg, dseg, map[string]interface{}{}, now)
		if err != nil {
			return 0, err
		}
		pid = id
	}
	return pid, nil
}

func insertRule(pid int64, ruleType, title, name, path string, extra map[string]interface{}, now int64) (int64, error) {
	row := map[string]interface{}{
		"pid": pid, "type": ruleType, "title": title, "name": name, "path": path,
		"status": 1, "weigh": 0, "create_time": now, "update_time": now,
	}
	for k, v := range extra {
		row[k] = v
	}
	// 直接 Exec INSERT 拿 LastInsertId：
	// ①「ORDER BY id DESC LIMIT 1 回读」在并发下可能拿到别人的行；
	// ② unsigned id 列经 map 扫描是 uint64，旧 toI64 不认——正是本函数此前
	//    把按钮/菜单 pid 全写成 0（前端权限按钮消失）的根因；
	// ③ LAST_INSERT_ID() 是会话级函数，连接池下单独回查会落到别的连接。
	cols := make([]string, 0, len(row))
	vals := make([]interface{}, 0, len(row))
	for k := range row {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	ph := make([]string, 0, len(cols))
	for _, c := range cols {
		ph = append(ph, "?")
		vals = append(vals, row[c])
	}
	res, err := dbx.DB.Exec(append([]interface{}{"INSERT INTO " + db.Quote(db.T("admin_rule")) + " (`" + strings.Join(cols, "`,`") + "`) VALUES (" + strings.Join(ph, ",") + ")"}, vals...)...)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil || id == 0 {
		return 0, fmt.Errorf("admin_rule insert id lookup failed: %v", err)
	}
	return id, nil
}

// Delete 反向删除：菜单节点 + 前端文件 + crud_log 状态；数据表保留（同 PHP）。
func Delete(logID int64, opt Options) error {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("crud_log")).Where(dbx.Eq("id", logID)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return fmt.Errorf("记录不存在")
	}
	row := normalizeOne(rows[0])
	designJSON := strOf(row["table"])
	var d Design
	if err := json.Unmarshal([]byte(designJSON), &d); err != nil {
		return fmt.Errorf("crud_log 设计数据损坏: %w", err)
	}
	pd, err := ParseName(d.Table.WebViewsDir)
	if err != nil {
		pd, err = ParseName(d.Table.Name)
		if err != nil {
			return err
		}
	}
	// 菜单（menu + buttons，name 等于 menuName 或以 menuName/ 开头）删除。
	// dbx 的语句级 .Or 会整体替换条件，须用 Where(dbx.Or(...)) 组合。
	menuName := pd.MenuName
	ids := []interface{}{}
	var mrows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_rule")).Cols("id").
		Where(dbx.Or(dbx.Eq("name", menuName), dbx.Op("name", "LIKE", menuName+"/%"))).
		List(&mrows); err == nil {
		for _, m := range mrows {
			ids = append(ids, toI64(m["id"]))
		}
	}
	if len(ids) > 0 {
		if err := dbx.XStmt(db.T("admin_rule")).Where(dbx.In("id", ids...)).Delete(&qBean{}); err != nil {
			return err
		}
	}
	// 前端文件删除（限 web 源码目录内，防穿越）
	if opt.WebDir != "" {
		targets := []string{
			filepath.Join("src/views/backend", pd.Views, "index.vue"),
			filepath.Join("src/views/backend", pd.Views, "popupForm.vue"),
			filepath.Join("src/lang/backend/en", pd.Lang+".ts"),
			filepath.Join("src/lang/backend/zh-cn", pd.Lang+".ts"),
		}
		base, _ := filepath.Abs(opt.WebDir)
		for _, t := range targets {
			full, err := filepath.Abs(filepath.Join(base, t))
			if err != nil || !strings.HasPrefix(full, base+string(os.PathSeparator)) {
				continue
			}
			_ = os.Remove(full)
		}
		_ = os.Remove(filepath.Join(base, "src/views/backend", pd.Views))
	}
	if _, err := dbx.XStmt(db.T("crud_log")).Where(dbx.Eq("id", logID)).
		Update(map[string]interface{}{"status": "delete"}); err != nil {
		return err
	}
	genreg.Reload()
	return nil
}

type qBean struct{}

func normalizeOne(row map[string]interface{}) map[string]interface{} {
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
	return row
}

func strOf(v interface{}) string {
	s, _ := v.(string)
	return s
}

func toI64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		var n int64
		_, _ = fmt.Sscanf(strings.TrimSpace(x), "%d", &n)
		return n
	}
	return 0
}

// queryRowsSimple 原生查询（map 扫描 + []byte 归一）。
func queryRowsSimple(sql string, dest *[]map[string]interface{}) error {
	rows, err := dbx.DB.QueryInterface(sql)
	if err != nil {
		return err
	}
	for _, r := range rows {
		normalizeOne(r)
	}
	*dest = rows
	return nil
}

func execRaw(sql string) error {
	_, err := dbx.DB.Exec(sql)
	return err
}
