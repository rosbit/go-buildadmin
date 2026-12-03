// Package security 复刻 PHP app/common/event/Security.php（挂在 backendInit 的全局事件）：
// 拦截后台所有 edit/del 动作——删除前按「数据回收规则」整行快照入
// security_data_recycle_log；编辑时按「敏感数据规则」对比库中现值与提交值，
// 差异逐字段记入 security_sensitive_data_log（password 字段脱敏为 ******，空改动跳过）。
//
// Go 侧以「鉴权之后、业务 handler 之前」的中间件实现同一时序；
// 记录失败只写 WARN 日志、绝不阻断业务（PHP try/catch + return true 语义）。
// 一期单库：规则/日志的 connection 列原样写入，不做多库路由（PLAN.md 砍项）。
package security

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/rosbit/dbx"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/db"
)

// Middleware 在 AuthMiddleware 之后注册（需要当前管理员身份写 admin_id）。
// 只处理 /admin/ 下 action 为 edit/del 的 POST/DELETE 请求。
func Middleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		path := strings.TrimPrefix(c.Path(), "/index.php")
		if !strings.HasPrefix(path, "/admin/") {
			return c.Next()
		}
		node := auth.NodeFromPath(path) // 全小写：auth/admin/del
		i := strings.LastIndexByte(node, '/')
		if i <= 0 {
			return c.Next()
		}
		controllerAs, action := node[:i], node[i+1:]
		m := strings.ToUpper(c.Method())

		switch {
		case action == "del" && (m == fiber.MethodDelete || m == fiber.MethodPost):
			runSafely(c, controllerAs, func() { interceptDel(c, controllerAs) })
		case action == "edit" && m == fiber.MethodPost:
			runSafely(c, controllerAs, func() { interceptEdit(c, controllerAs) })
		}
		return c.Next()
	}
}

// runSafely 拦截器任何 panic 都不允许带走进程（同 adminlog 记账的兜底策略）。
func runSafely(c fiber.Ctx, controllerAs string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("WARN: [DataSecurity] %v", r)
		}
	}()
	_ = controllerAs
	fn()
}

// ── 删除回收 ──

type recycleRule struct {
	ID         int64
	Data       string // data_table 名
	PrimaryKey string
}

func findRecycleRule(controllerAs string) (id int64, table, pk string) {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("security_data_recycle")).
		Where(dbx.Eq("controller_as", controllerAs), dbx.Eq("status", 1)).
		Limit(1).List(&rows)
	if err != nil || len(rows) == 0 {
		return 0, "", ""
	}
	r := rows[0]
	return toI64(r["id"]), toStr(r["data_table"]), toStr(r["primary_key"])
}

func interceptDel(c fiber.Ctx, controllerAs string) {
	recycleID, table, pk := findRecycleRule(controllerAs)
	if table == "" || !isIdent(table) || !isIdent(pk) {
		return
	}
	ids := requestIDs(c)
	if len(ids) == 0 {
		return
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	var rows []map[string]interface{}
	q := append([]interface{}{"SELECT * FROM " + db.Quote(db.T(table)) + " WHERE " + db.Quote(pk) + " IN (" + ph + ")"}, ids...)
	res, err := dbx.DB.QueryInterface(q...)
	if err != nil {
		log.Printf("WARN: [DataSecurity] recycle query %s: %v", table, err)
		return
	}
	rows = res
	adminID := currentAdminID(c)
	now := time.Now().Unix()
	for _, row := range rows {
		row = normalize(row)
		data, err := jsonNoEscape(row)
		if err != nil {
			continue
		}
		if err := dbx.XStmt(db.T("security_data_recycle_log")).Insert(map[string]interface{}{
			"admin_id":    adminID,
			"recycle_id":  recycleID,
			"data":        data,
			"connection":  "",
			"data_table":  table,
			"primary_key": pk,
			"is_restore":  0,
			"ip":          auth.ClientIP(c),
			"useragent":   cut(toStr(c.Request().Header.UserAgent()), 255),
			"create_time": now,
		}); err != nil {
			log.Printf("WARN: [DataSecurity] Failed to recycle data %s: %v", table, err)
		}
	}
}

// ── 敏感字段留痕 ──

func findSensitiveRule(controllerAs string) (id int64, table, pk string, fields map[string]string) {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("security_sensitive_data")).
		Where(dbx.Eq("controller_as", controllerAs), dbx.Eq("status", 1)).
		Limit(1).List(&rows)
	if err != nil || len(rows) == 0 {
		return 0, "", "", nil
	}
	r := normalize(rows[0])
	fields = map[string]string{}
	if fs := toStr(r["data_fields"]); fs != "" {
		_ = json.Unmarshal([]byte(fs), &fields)
	}
	return toI64(r["id"]), toStr(r["data_table"]), toStr(r["primary_key"]), fields
}

func interceptEdit(c fiber.Ctx, controllerAs string) {
	sensitiveID, table, pk, fields := findSensitiveRule(controllerAs)
	if table == "" || !isIdent(table) || !isIdent(pk) || len(fields) == 0 {
		return
	}
	body := requestJSON(c)
	dataID := paramValue(c, body, pk)
	if dataID == "" {
		return
	}
	cols := make([]string, 0, len(fields))
	for f := range fields {
		if isIdent(f) {
			cols = append(cols, db.Quote(f))
		}
	}
	if len(cols) == 0 {
		return
	}
	var cur []map[string]interface{}
	res, err := dbx.DB.QueryInterface("SELECT "+strings.Join(cols, ",")+" FROM "+db.Quote(db.T(table))+
		" WHERE "+db.Quote(pk)+"=? LIMIT 1", dataID)
	if err != nil {
		log.Printf("WARN: [DataSecurity] sensitive query %s: %v", table, err)
		return
	}
	cur = res
	if len(cur) == 0 {
		return
	}
	current := normalize(cur[0])
	adminID := currentAdminID(c)
	now := time.Now().Unix()
	for field, title := range fields {
		if !isIdent(field) {
			continue
		}
		newVal, exists := body[field]
		if !exists {
			continue
		}
		oldVal := toStr(current[field])
		newStr := toStr(newVal)
		// PHP 松散比较 !=：数字串按数值等值比较（1 == "1"），字符串退化等值。
		if looseEqual(oldVal, newStr) {
			continue
		}
		if strings.Contains(strings.ToLower(field), "password") {
			if newStr == "" {
				continue
			}
			newStr = "******"
		}
		if err := dbx.XStmt(db.T("security_sensitive_data_log")).Insert(map[string]interface{}{
			"admin_id":     adminID,
			"sensitive_id": sensitiveID,
			"connection":   "",
			"data_table":   table,
			"primary_key":  pk,
			"data_field":   field,
			"data_comment": title,
			"id_value":     toI64(dataID),
			"before":       oldVal,
			"after":        newStr,
			"ip":           auth.ClientIP(c),
			"useragent":    cut(toStr(c.Request().Header.UserAgent()), 255),
			"is_rollback":  0,
			"create_time":  now,
		}); err != nil {
			log.Printf("WARN: [DataSecurity] Sensitive data recording failed: %v", err)
		}
	}
}

// ── 小工具 ──

func currentAdminID(c fiber.Ctx) int64 {
	if a, ok := auth.CurrentAdminFromCtx(c); ok {
		return a.ID
	}
	return 0
}

// requestIDs 取 del 的 ids：query ids[]/ids 逗号串 或 JSON body {ids:[...]}。
func requestIDs(c fiber.Ctx) []interface{} {
	var out []interface{}
	raw := ""
	c.Request().URI().QueryArgs().VisitAll(func(k, v []byte) {
		ks := string(k)
		if ks == "ids[]" || ks == "ids" {
			raw = string(v)
		}
	})
	if raw != "" {
		for _, seg := range strings.Split(raw, ",") {
			if seg = strings.TrimSpace(seg); seg != "" {
				out = append(out, seg)
			}
		}
		return out
	}
	for _, id := range bodyIDs(c) {
		out = append(out, id)
	}
	return out
}

func bodyIDs(c fiber.Ctx) []interface{} {
	m := requestJSON(c)
	switch v := m["ids"].(type) {
	case []interface{}:
		return v
	case string:
		var out []interface{}
		for _, seg := range strings.Split(v, ",") {
			if seg = strings.TrimSpace(seg); seg != "" {
				out = append(out, seg)
			}
		}
		return out
	}
	return nil
}

var bodyCacheKey = "security_body_cache"

// requestJSON 解析 POST JSON（同请求只解一次，缓存进 ctx）。
func requestJSON(c fiber.Ctx) map[string]interface{} {
	if v := c.Locals(bodyCacheKey); v != nil {
		if m, ok := v.(map[string]interface{}); ok {
			return m
		}
	}
	out := map[string]interface{}{}
	body := c.Body()
	if len(body) > 0 {
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.UseNumber()
		_ = dec.Decode(&out)
	}
	if len(out) == 0 {
		c.Request().PostArgs().VisitAll(func(k, v []byte) { out[string(k)] = string(v) })
	}
	c.Locals(bodyCacheKey, out)
	return out
}

func paramValue(c fiber.Ctx, body map[string]interface{}, key string) string {
	if v, ok := body[key]; ok {
		return toStr(v)
	}
	return string(c.Request().URI().QueryArgs().Peek(key))
}

func normalize(row map[string]interface{}) map[string]interface{} {
	if row == nil {
		return map[string]interface{}{}
	}
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
	return row
}

// jsonNoEscape 对齐 PHP json_encode(..., JSON_UNESCAPED_UNICODE)：中文原样、不转义 HTML。
func jsonNoEscape(v interface{}) (string, error) {
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

func looseEqual(a, b string) bool {
	if a == b {
		return true
	}
	na, okA := parseNum(a)
	nb, okB := parseNum(b)
	return okA && okB && na == nb
}

func parseNum(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	var f float64
	_, err := fmt.Sscanf(s, "%g", &f)
	if err != nil {
		return 0, false
	}
	// "1abc" 会解析成功，需要整串是数字形态（近似 PHP is_numeric）。
	for i, r := range s {
		if (r == '-' || r == '+') && i == 0 {
			continue
		}
		if r >= '0' && r <= '9' {
			continue
		}
		if r == '.' || r == 'e' || r == 'E' || r == '-' || r == '+' {
			continue
		}
		return 0, false
	}
	return f, true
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

func toI64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		var n int64
		_, _ = fmt.Sscanf(strings.TrimSpace(x), "%d", &n)
		return n
	case []byte:
		var n int64
		_, _ = fmt.Sscanf(strings.TrimSpace(string(x)), "%d", &n)
		return n
	}
	return 0
}

func toStr(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case json.Number:
		return x.String()
	}
	return fmt.Sprint(v)
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !isRuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
