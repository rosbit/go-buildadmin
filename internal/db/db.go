package db

import (
	"fmt"
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/config"
)

// colCache 缓存各表的列名 -> 数据类型（来自 information_schema），避免每次写入都查字典。
var colCache = map[string]map[string]string{}

var colMu sync.Mutex

// dbName 当前连接的数据库名，供 information_schema 查询定位表。
var dbName string

// Init 根据配置建立全局数据库连接（dbx 全局单例 dbx.DB）。
// 一期仅实现 mysql；postgres 分支预留（需解决 dbx 反引号与占位符方言，见 PLAN.md §4）。
// 注意：xorm 在 NewEngine 时不会立即 ping，因此即使数据库暂不可达也不会返回错误，
// 真正的连接错误会在第一次查询时暴露。
func Init(cfg config.DatabaseConfig) error {
	if cfg.Type != "" && cfg.Type != "mysql" {
		return fmt.Errorf("database type %q not supported yet (only mysql in P0)", cfg.Type)
	}
	// 时区必须写进 DSN，不能只 SET 一次：SET 只作用于「当前那一条连接」，
	// 连接池里的其它连接仍是 SYSTEM(=UTC)，NOW() 会随机差 8 小时，
	// 表现为「今天发的文章时有时无」。go-sql-driver 会把非保留参数当作系统变量，
	// 在每条新连接建立时执行 SET time_zone=...；值需 URL 编码（dbx 拼 DSN 不做转义），
	// 带引号的 '+08:00' → %27%2B08%3A00%27。
	tz := cfg.TimeZone
	if tz == "" {
		tz = "+08:00"
	}
	dsn := dbx.GenerateMysqlDSN(
		dbx.Host(cfg.Host, cfg.Port),
		dbx.User(cfg.User, cfg.Password),
		dbx.DBName(cfg.DBName),
		dbx.Attr("charset", cfg.Charset),
		dbx.Attr("time_zone", url.QueryEscape("'"+tz+"'")),
	)
	if err := dbx.CreateMysqlConnection(dsn, cfg.Debug); err != nil {
		return fmt.Errorf("create mysql connection: %w", err)
	}
	dbName = cfg.DBName

	// 列表查询用 a.date<NOW() 过滤「未来文章」，PHP 那边用的是进程时区算出的时间串；
	// MySQL 若默认 UTC，NOW() 会慢 8 小时，当天发布的文章就成了「未来文章」被过滤掉。
	// 打印数据库时钟与本机时钟，时区不一致时一眼可见。
	if rows, err := dbx.DB.QueryInterface("SELECT NOW() AS n, @@session.time_zone AS tz"); err == nil && len(rows) > 0 {
		log.Printf("db time: %s (session tz %s) | local time: %s",
			rowString(rows[0]["n"]), rowString(rows[0]["tz"]),
			time.Now().Format("2006-01-02 15:04:05 MST"))
	}
	return nil
}

// rowString 把 dbx 返回的 []byte 转成字符串（NULL 返回空）。
func rowString(v interface{}) string {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case string:
		return x
	case nil:
		return "NULL"
	default:
		return fmt.Sprint(x)
	}
}

// TableExists 判断指定表是否真实存在于当前数据库。
// 用于路由注册时跳过「自定义内容模型」运行时才创建的动态表（可能在本环境尚未生成）。
func TableExists(table string) bool {
	var rows []map[string]interface{}
	// 直接对该表做一次 LIMIT 1 探测，不存在时 dbx 会返回错误。
	if err := dbx.XStmt(table).Limit(1).List(&rows); err != nil {
		return false
	}
	return true
}

// Columns 返回表的「列名 -> 数据类型」映射（带缓存）。数据类型来自 information_schema.columns，
// 用于写入时判断某审计/默认值列是否存在、以及时间列是 datetime 还是 bigint 时间戳。
func Columns(table string) map[string]string {
	colMu.Lock()
	if m, ok := colCache[table]; ok {
		colMu.Unlock()
		return m
	}
	colMu.Unlock()

	var rows []map[string]interface{}
	err := dbx.XStmt("information_schema.columns").
		Where(dbx.Eq("table_schema", dbName), dbx.Eq("table_name", table)).
		Asc("ordinal_position").
		List(&rows)
	if err != nil {
		log.Printf("WARN: Columns(%s) query failed: %v", table, err)
		return nil
	}
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		if name := columnName(r); name != "" {
			m[name] = columnType(r)
		}
	}
	colMu.Lock()
	colCache[table] = m
	colMu.Unlock()
	return m
}

// InvalidateColumns 清除某表的列缓存。
// 运行时 DDL（如 CRUD 生成器建表/改表）之后必须调用，
// 否则 Columns/HasColumn 会一直返回改表前的旧结构。
func InvalidateColumns(table string) {
	colMu.Lock()
	delete(colCache, table)
	colMu.Unlock()
}

// InvalidateAllColumns 清空全部列缓存（/admin/ajax/clearCache 用）。
func InvalidateAllColumns() {
	colMu.Lock()
	colCache = map[string]map[string]string{}
	colMu.Unlock()
}

// HasColumn 判断表是否包含指定列（基于 Columns 缓存）。
func HasColumn(table, column string) bool {
	_, ok := Columns(table)[column]
	return ok
}

// IsDateTime 判断列是否为 datetime/timestamp 类型（区别于 bigint 存 Unix 时间戳）。
func IsDateTime(table, column string) bool {
	dt := Columns(table)[column]
	return dt == "datetime" || dt == "timestamp"
}

// ColumnType 返回列的 MySQL 数据类型（小写，如 varchar/bigint/datetime）。
func ColumnType(table, column string) string {
	return Columns(table)[column]
}

// IsNumeric 判断列是否为数值类型。
func IsNumeric(table, column string) bool {
	switch Columns(table)[column] {
	case "tinyint", "smallint", "mediumint", "int", "integer", "bigint", "decimal", "numeric", "float", "double":
		return true
	}
	return false
}

// columnName 从 information_schema 的一行中取出列名，兼容大小写不同的 key 与 []byte 值。
func columnName(r map[string]interface{}) string {
	for _, k := range []string{"COLUMN_NAME", "column_name", "Column_Name"} {
		switch v := r[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case []byte:
			if len(v) > 0 {
				return string(v)
			}
		}
	}
	return ""
}

// columnType 从 information_schema 的一行中取出数据类型（DATA_TYPE）。
func columnType(r map[string]interface{}) string {
	for _, k := range []string{"DATA_TYPE", "data_type"} {
		switch v := r[k].(type) {
		case string:
			return v
		case []byte:
			return string(v)
		}
	}
	return ""
}

// Schema 返回当前连接的库名（information_schema 定位用）。
func Schema() string {
	colMu.Lock()
	defer colMu.Unlock()
	return dbName
}
