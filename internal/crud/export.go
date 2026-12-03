package crud

import (
	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"
)

// 本文件把 crud 内部几个通用能力导出，供「不能走通用 CRUD」的定制控制器复用
// （如 cms.ContentSort 的树形列表需要自己拼 WHERE / ORDER BY）。

// SearchCond 对应前端 table.filter.search 的一项。
type SearchCond = searchCond

// ParseSearch 解析 index 请求里的 search 参数（JSON 或 axios 的 search[0][field] 形式）。
func ParseSearch(c *xf.Context) []SearchCond { return parseSearch(c) }

// BuildSearchConds 把前端搜索项转成 dbx 条件；非法字段/空值会被忽略。
func BuildSearchConds(filters []SearchCond) []dbx.Cond { return buildSearchConds(filters) }

// NormalizeRow 把 xorm map 扫描出的 []byte 列值转成 string，避免 JSON base64。
func NormalizeRow(row map[string]interface{}) { normalizeRow(row) }

// ParseIDs 兼容 ?ids[]=1&ids[]=2、?ids=1,2 与 JSON body {id|ids} 三种删参传法。
func ParseIDs(c *xf.Context) []interface{} { return parseIDs(c) }
