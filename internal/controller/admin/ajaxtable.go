// 数据表自省（/admin/ajax/getTableList 等）。
//
// 复刻 PHP app\admin\controller\Ajax 的四个只读方法，供数据安全管理两个规则弹窗
// （敏感字段 / 数据回收）的远程下拉取「连接标识 / 数据表 / 字段 / 主键」。
// PHP 支持多数据库连接，Go 只连一库：connection 参数按原样回显，取值一律走本库，
// 与 PHP 在默认连接下的结果一致。
package admin

import (
	"regexp"
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/response"
)

// ajaxConnectionKey 对应 PHP config('database.default')，前端把它当连接标识回填表单。
const ajaxConnectionKey = "mysql"

// AjaxDatabaseConnectionList 数据库连接列表（库名脱敏后返回）。
func AjaxDatabaseConnectionList(c *xf.Context) error {
	list := []map[string]interface{}{}
	qs := ajaxQuickSearch(c)
	if qs == "" || ajaxQuickMatch(qs, ajaxConnectionKey) {
		list = append(list, map[string]interface{}{
			"type":     "mysql",
			"database": ajaxMaskDBName(config.C.Database.DBName),
			"key":      ajaxConnectionKey,
		})
	}
	return response.Success(c, map[string]interface{}{"list": list})
}

// AjaxTableList 数据表列表：仅返回带项目前缀的表（samePrefix=1 时），并剥掉前缀。
func AjaxTableList(c *xf.Context) error {
	prefix := config.C.Database.Prefix
	// PHP 侧 samePrefix 默认 true，只在显式传 0/false 时关闭。
	samePrefix := true
	if v, ok := ajaxParam(c, "samePrefix"); ok {
		samePrefix = isTrueParam(v)
	}
	qs := ajaxQuickSearch(c)
	connection, _ := ajaxParam(c, "connection")
	exclude := map[string]bool{}
	for _, t := range ajaxMultiParam(c, "excludeTable") {
		exclude[t] = true
	}

	var rows []map[string]interface{}
	if err := dbx.XStmt("information_schema.tables").
		Where(dbx.Eq("table_schema", config.C.Database.DBName)).
		Asc("table_name").
		List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}

	list := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		name := ajaxField(r, "TABLE_NAME", "table_name")
		if name == "" {
			continue
		}
		// PHP 的展示串是「表名 - 表注释」，quickSearch 也匹配这个串。
		display := name
		if comment := ajaxField(r, "TABLE_COMMENT", "table_comment"); comment != "" {
			display = name + " - " + comment
		}
		if qs != "" && !ajaxQuickMatch(qs, display) {
			continue
		}
		short := ajaxStripPrefix(name, prefix)
		if samePrefix && !ajaxHasPrefix(name, prefix) {
			continue
		}
		if exclude[short] {
			continue
		}
		list = append(list, map[string]interface{}{
			"table":      short,
			"comment":    display,
			"connection": connection,
			"prefix":     prefix,
		})
	}
	return response.Success(c, map[string]interface{}{"list": list})
}

// AjaxTableFieldList 字段列表：clean=1 时只取注释冒号前的名字，另返回主键。
func AjaxTableFieldList(c *xf.Context) error {
	table, _ := ajaxParam(c, "table")
	table = strings.TrimSpace(table)
	if table == "" {
		return response.Fail(c, "Parameter error")
	}
	clean := true
	if v, ok := ajaxParam(c, "clean"); ok {
		clean = isTrueParam(v)
	}
	full := ajaxFullTableName(table, config.C.Database.Prefix)

	var rows []map[string]interface{}
	if err := dbx.XStmt("information_schema.columns").
		Where(dbx.Eq("table_schema", config.C.Database.DBName), dbx.Eq("table_name", full)).
		Asc("ordinal_position").
		List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	fieldList := make(map[string]interface{}, len(rows))
	for _, r := range rows {
		name := ajaxField(r, "COLUMN_NAME", "column_name")
		if name == "" {
			continue
		}
		if !clean {
			fieldList[name] = r
			continue
		}
		seg := ""
		if comment := ajaxField(r, "COLUMN_COMMENT", "column_comment"); comment != "" {
			seg = strings.Split(comment, ":")[0]
		}
		fieldList[name] = seg
	}
	return response.Success(c, map[string]interface{}{
		"pk":        ajaxTablePkOf(full),
		"fieldList": fieldList,
	})
}

// AjaxTablePk 表主键（数据回收弹窗选表后自动填主键）。
func AjaxTablePk(c *xf.Context) error {
	table, _ := ajaxParam(c, "table")
	table = strings.TrimSpace(table)
	if table == "" {
		return response.Fail(c, "Parameter error")
	}
	full := ajaxFullTableName(table, config.C.Database.Prefix)
	if !ajaxTableExists(full) {
		return response.Fail(c, "Data table does not exist")
	}
	return response.Success(c, map[string]interface{}{"pk": ajaxTablePkOf(full)})
}

// ajaxFullTableName 补齐配置前缀（与 PHP TableManager::tableName 一致）：
// 先把可能已带的前缀剥掉，再把前缀加回开头，所以短名和全名都能解析到同一张表。
func ajaxFullTableName(table, prefix string) string {
	return prefix + ajaxStripPrefix(strings.TrimSpace(table), prefix)
}

func ajaxStripPrefix(name, prefix string) string {
	if !ajaxHasPrefix(name, prefix) {
		return name
	}
	return name[len(prefix):]
}

// ajaxHasPrefix 对应 PHP 的 preg_match('/^'.$prefix.'/i')，空前缀匹配所有表。
func ajaxHasPrefix(name, prefix string) bool {
	return prefix == "" || (len(name) >= len(prefix) && strings.EqualFold(name[:len(prefix)], prefix))
}

func ajaxTableExists(table string) bool {
	var rows []map[string]interface{}
	err := dbx.XStmt("information_schema.tables").
		Where(dbx.Eq("table_schema", config.C.Database.DBName), dbx.Eq("table_name", table)).
		Limit(1).List(&rows)
	return err == nil && len(rows) > 0
}

// ajaxTablePkOf 返回主键列：单列给字符串、复合主键给数组，与 PHP getPk() 的形态一致。
func ajaxTablePkOf(table string) interface{} {
	var rows []map[string]interface{}
	if err := dbx.XStmt("information_schema.key_column_usage").
		Where(dbx.Eq("table_schema", config.C.Database.DBName), dbx.Eq("table_name", table),
			dbx.Eq("constraint_name", "PRIMARY")).
		Asc("ordinal_position").
		List(&rows); err != nil {
		return ""
	}
	cols := make([]string, 0, len(rows))
	for _, r := range rows {
		if name := ajaxField(r, "COLUMN_NAME", "column_name"); name != "" {
			cols = append(cols, name)
		}
	}
	switch len(cols) {
	case 0:
		return ""
	case 1:
		return cols[0]
	}
	out := make([]interface{}, 0, len(cols))
	for _, col := range cols {
		out = append(out, col)
	}
	return out
}

// ajaxMaskDBName 复刻 PHP 的 substr_replace($db, '****', 1, strlen($db) > 4 ? 2 : 1)：
// 从第 2 个字符起遮掉 1~2 个字符，串不够长时把余下部分整段换成 ****。
func ajaxMaskDBName(db string) string {
	if db == "" {
		return ""
	}
	cut := 1
	if len(db) > 4 {
		cut = 2
	}
	end := 1 + cut
	if end > len(db) {
		end = len(db)
	}
	return db[:1] + "****" + db[end:]
}

// ajaxQuickSearch 取列表页搜索框的关键字（PHP 侧 /s 过滤后仍是正则）。
func ajaxQuickSearch(c *xf.Context) string {
	qs, _ := ajaxParam(c, "quickSearch")
	return strings.TrimSpace(qs)
}

// ajaxQuickMatch 按 PHP 的 preg_match("/$qs/i") 匹配；表达式非法时退回子串匹配，
// 免得半个正则把整个下拉打成 500。
func ajaxQuickMatch(qs, s string) bool {
	if re, err := regexp.Compile("(?i)" + qs); err == nil {
		return re.MatchString(s)
	}
	return strings.Contains(strings.ToLower(s), strings.ToLower(qs))
}

// ajaxParam 同时读 query 与表单字段，对应 PHP request() 的 GET/POST 合并取值。
// 第二个返回值区分「传了空值」与「没传」，供 samePrefix/clean 这类有默认值的参数使用。
func ajaxParam(c *xf.Context, name string) (string, bool) {
	if v := c.QueryParam(name); v != "" {
		return v, true
	}
	if v := c.QueryParam(name + "[]"); v != "" {
		return v, true
	}
	if v := c.FormValue(name); v != "" {
		return v, true
	}
	return "", false
}

// ajaxMultiParam 读 excludeTable[] 这类重复参数。
func ajaxMultiParam(c *xf.Context, name string) []string {
	out := []string{}
	args := c.Request().URI().QueryArgs()
	for _, key := range []string{name + "[]", name} {
		for _, v := range args.PeekMulti(key) {
			if s := strings.TrimSpace(string(v)); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// ajaxField 从 information_schema 的行里取字段，兼容驱动返回的大小写。
func ajaxField(r map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := r[k]; ok {
			if s := cmsStr(v); s != "" {
				return s
			}
		}
	}
	return ""
}
