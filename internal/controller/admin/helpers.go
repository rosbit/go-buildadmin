package admin

import (
	"strings"

	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
)

// 从 go-yeast-admin 各控制器文件收敛来的小包级助手
// （其余公共件见 utils.go；asStr/toI64/atoiDef 定义在 auth.go 原文件内）。

// cmsStr 安全取字符串：nil 返回 ""（asStr 会把 nil 格式化成 "<nil>"）。
func cmsStr(v interface{}) string {
	if v == nil {
		return ""
	}
	return asStr(v)
}

func strVals(ss []string) []interface{} {
	out := make([]interface{}, 0, len(ss))
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

// isTrueParam 表单/查询参数的真值判定（空、"0"、"false" 为假），对应 PHP 的 (bool)$v 习惯。
func isTrueParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "0", "false":
		return false
	}
	return true
}

// normalizeComponent 复刻 Rule 模型的 setComponentAttr：反斜杠统一为正斜杠。
func normalizeComponent(v string) string {
	return strings.ReplaceAll(strings.TrimSpace(v), "\\", "/")
}

// defaultIfEmpty 空串（含纯空白）时回退默认值。
func defaultIfEmpty(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// truthyParam 查询参数的真值判定（"1"/"true"/"yes"/"on"），对齐 PHP 的 param('select') 习惯。
func truthyParam(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// negBool RANGE/NOT RANGE 片段内部的连接符：取反时用 OR。
func negBool(neg bool) string {
	if neg {
		return " OR "
	}
	return " AND "
}

// authRemark 复刻 PHP get_route_remark：按当前请求路径取控制器在 admin_rule 上的备注。
// 移植自 crud.Index 的同款取法，供手写列表控制器复用。
func authRemark(c *xf.Context) string {
	return auth.RouteRemark(auth.RouteNameFromPath(c.Path()))
}
