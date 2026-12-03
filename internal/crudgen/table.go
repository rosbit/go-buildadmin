// Package crudgen 复刻 PHP app/admin/library/crud：表结构自省、字段配置模型、
// DDL 生成与代码生成（控制器/模型/验证器/视图/语言包/菜单）。
//
// 与 PHP 的关键差异（PLAN.md 既定）：
//   - 生成产物为「运行时模块配置」（genreg 从 ba_crud_log 动态派发），不再编译期
//     生成 Go 源码——等价于 PHP 生成即生效的解释执行体验；
//   - 无 WEB 终端：prettier / npm 步骤跳过，Vue 文件按内置模板直出；
//   - 单库：PHP connection 多库路由降级为固定默认连接，列名仍写默认值保持数据形状一致。
package crudgen

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// Column 是数据表一列的自省结果（对齐 PHP TableManager::getColumnData 消费的关键键）。
type Column struct {
	ColumnName    string
	DataType      string // 小写，如 varchar/int（不含长度）
	ColumnType    string // 完整类型，如 varchar(20) unsigned
	TableComment  string
	ColumnComment string
	IsNullable    bool
	ColumnDefault *string
	Extra         string // auto_increment 等
	Key           string // PRI 等
	Length        int
	Precision     int
	Scale         int
}

// TableData 是「表 + 全部列」的自省结果，字段设计器与代码生成共用。
type TableData struct {
	TableName  string
	Comment    string
	Columns    []Column
	PrimaryKey string // 单列主键名，空=无/复合
}

// ShowTableData 读取一张表的列结构（information_schema，MySQL/PG 通用部分）。
func ShowTableData(table string) (*TableData, error) {
	if !IsIdent(table) {
		return nil, fmt.Errorf("invalid table name")
	}
	var rows []map[string]interface{}
	err := dbx.XStmt("information_schema.columns").
		Where(dbx.Eq("table_schema", currentSchema()), dbx.Eq("table_name", table)).
		Asc("ordinal_position").
		List(&rows)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("table %s not found", table)
	}
	td := &TableData{TableName: table}
	for _, r := range rows {
		col, err := parseColumn(r)
		if err != nil {
			return nil, err
		}
		if col.Key == "PRI" && td.PrimaryKey == "" {
			if td.PrimaryKey != "" {
				td.PrimaryKey = "" // 复合主键不支持，交由调用方报错
				break
			}
			td.PrimaryKey = col.ColumnName
		}
		td.Columns = append(td.Columns, col)
	}
	// 表注释
	var trows []map[string]interface{}
	if err := dbx.XStmt("information_schema.tables").
		Where(dbx.Eq("table_schema", currentSchema()), dbx.Eq("table_name", table)).
		Limit(1).List(&trows); err == nil && len(trows) > 0 {
		td.Comment = str(trows[0]["TABLE_COMMENT"])
	}
	return td, nil
}

// parseColumn 把 information_schema 一行转成 Column（列名大小写随 MySQL 版本/配置，双取）。
func parseColumn(r map[string]interface{}) (Column, error) {
	get := func(keys ...string) interface{} {
		for _, k := range keys {
			if v, ok := r[k]; ok {
				return v
			}
		}
		return nil
	}
	c := Column{
		ColumnName:    str(get("COLUMN_NAME", "column_name")),
		ColumnComment: str(get("COLUMN_COMMENT", "column_comment")),
		Extra:         str(get("EXTRA", "extra")),
		Key:           strings.ToUpper(str(get("COLUMN_KEY", "column_key"))),
	}
	typ := str(get("DATA_TYPE", "data_type"))
	full := str(get("COLUMN_TYPE", "column_type"))
	c.DataType = strings.ToLower(typ)
	c.ColumnType = strings.ToLower(full)
	c.IsNullable = strings.EqualFold(str(get("IS_NULLABLE", "is_nullable")), "YES")
	if def := get("COLUMN_DEFAULT", "column_default"); def != nil {
		s := str(def)
		c.ColumnDefault = &s
	}
	// 长度/精度：varchar(20)、decimal(10,2)
	if m := reParen.FindStringSubmatch(c.ColumnType); m != nil {
		if strings.Contains(m[1], ".") {
			parts := strings.Split(m[1], ".")
			c.Precision, _ = strconv.Atoi(parts[0])
			c.Scale, _ = strconv.Atoi(parts[1])
		} else {
			c.Length, _ = strconv.Atoi(m[1])
		}
	}
	if c.ColumnName == "" {
		return c, fmt.Errorf("column missing name")
	}
	return c, nil
}

func currentSchema() string {
	return db.Schema()
}

// reParen 提取类型括号内的长度/精度，如 varchar(20)、decimal(10,2)。
var reParen = regexp.MustCompile(`\(([0-9,.]+)\)`)

// ── DDL 组装（表设计器 add/change 列）──

// CreateTableSQL 生成建表语句。columns 为字段设计结果；pk 为主键列名。
func CreateTableSQL(table, comment string, columns []Column, pk string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", db.Quote(table))
	for i, col := range columns {
		b.WriteString("  ")
		fmt.Fprintf(&b, "%s %s", db.Quote(col.ColumnName), colDef(col))
		if col.Extra == "auto_increment" {
			b.WriteString(" AUTO_INCREMENT")
		}
		if i < len(columns)-1 || pk != "" {
			b.WriteString(",\n")
		} else {
			b.WriteString("\n")
		}
	}
	if pk != "" {
		fmt.Fprintf(&b, "  PRIMARY KEY (%s)\n", db.Quote(pk))
	}
	fmt.Fprintf(&b, ") ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci")
	if comment != "" {
		fmt.Fprintf(&b, " COMMENT=%s", sqlString(comment))
	}
	return b.String()
}

// colDef 渲染列类型与约束（不含 AUTO_INCREMENT）。
func colDef(col Column) string {
	var b strings.Builder
	typ := col.ColumnType
	if typ == "" {
		typ = col.DataType
	}
	b.WriteString(typ)
	if col.IsNullable {
		b.WriteString(" NULL")
	} else {
		b.WriteString(" NOT NULL")
	}
	if col.ColumnDefault != nil && col.Extra != "auto_increment" {
		b.WriteString(" DEFAULT " + defaultLiteral(col))
	}
	if col.ColumnComment != "" {
		b.WriteString(" COMMENT " + sqlString(col.ColumnComment))
	}
	return b.String()
}

func defaultLiteral(col Column) string {
	def := ""
	if col.ColumnDefault != nil {
		def = *col.ColumnDefault
	}
	switch col.DataType {
	case "int", "bigint", "smallint", "tinyint", "mediumint", "decimal", "numeric", "float", "double":
		if def == "" {
			def = "0"
		}
		return def
	case "datetime", "timestamp", "date":
		if def == "" {
			def = "NULL"
		}
		return def
	}
	return sqlString(def)
}

// AddColumnSQL / ChangeColumnSQL / DropColumnSQL —— 表设计器的列操作。
func AddColumnSQL(table string, col Column, after string) string {
	stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", db.Quote(table), db.Quote(col.ColumnName), colDef(col))
	if after != "" && after != col.ColumnName && IsIdent(after) {
		stmt += " AFTER " + db.Quote(after)
	}
	return stmt
}

func ChangeColumnSQL(table string, col Column) string {
	return fmt.Sprintf("ALTER TABLE %s CHANGE COLUMN %s %s",
		db.Quote(table), db.Quote(col.ColumnName), db.Quote(col.ColumnName)) + " " + colDef(col)
}

func DropColumnSQL(table, column string) string {
	return fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s", db.Quote(table), db.Quote(column))
}

func sqlString(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `'`, `''`) + "'"
}

// IsIdent 表/列名白名单（字母数字下划线）。
func IsIdent(s string) bool {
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

func str(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}

// SortColumnsByComment 稳定列序（自省已按 ordinal_position，暴露给编辑后重排）。
func SortColumnsBySort(columns []Column, order []string) []Column {
	if len(order) == 0 {
		return columns
	}
	idx := map[string]int{}
	for i, name := range order {
		idx[name] = i
	}
	out := append([]Column{}, columns...)
	sort.SliceStable(out, func(i, j int) bool {
		a, okA := idx[out[i].ColumnName]
		b, okB := idx[out[j].ColumnName]
		if !okA {
			a = len(order)
		}
		if !okB {
			b = len(order)
		}
		return a < b
	})
	return out
}
