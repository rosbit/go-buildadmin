package admin

// 包级公共助手：从 go-yeast-admin 的 cmssort.go / cmsmodel.go / cmscontent.go /
// usergroup.go / userrule.go 中提取（去掉官网业务专属部分），供 auth/config/ajaxtable
// 等移植文件共用。

import (
	"strconv"
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/crud"
)

// idsToArgs 把字符串 id 数组转成 dbx.In 需要的参数。
func idsToArgs(ids []string) []interface{} {
	out := make([]interface{}, 0, len(ids))
	for _, id := range ids {
		if n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func strconv64(n int64) string {
	return strconv.FormatInt(n, 10)
}

// queryRows 用原生 SQL 查询并按 map 扫描（空结果集统一成空切片，前端 el-table 期望数组）。
func queryRows(dest *[]map[string]interface{}, sql string, args ...interface{}) error {
	all := append([]interface{}{sql}, args...)
	rows, err := dbx.DB.QueryInterface(all...)
	if err != nil {
		return err
	}
	if rows == nil {
		rows = []map[string]interface{}{}
	}
	for _, r := range rows {
		crud.NormalizeRow(r)
	}
	*dest = rows
	return nil
}

type cmsOrderPart struct {
	field string
	desc  bool
}

// parseCmsOrder 支持前端的 "sorting,asc" / "id,descending"（字段与方向成对），
// 也兼容 "weigh DESC,id DESC" 这种 SQL 片段式写法。
func parseCmsOrder(s string) []cmsOrderPart {
	toks := strings.Split(s, ",")
	for i := range toks {
		toks[i] = strings.TrimSpace(toks[i])
	}
	isDir := func(t string) bool {
		switch strings.ToLower(t) {
		case "asc", "desc", "ascending", "descending":
			return true
		}
		return false
	}
	if len(toks) >= 2 && isDir(toks[1]) {
		out := make([]cmsOrderPart, 0, len(toks)/2)
		for i := 0; i+1 < len(toks); i += 2 {
			if toks[i] == "" || !isDir(toks[i+1]) {
				break
			}
			out = append(out, cmsOrderPart{
				field: toks[i],
				desc:  strings.HasPrefix(strings.ToLower(toks[i+1]), "desc"),
			})
		}
		return out
	}

	var out []cmsOrderPart
	for _, seg := range toks {
		fields := strings.Fields(seg)
		if len(fields) == 0 {
			continue
		}
		desc := false
		if len(fields) > 1 {
			switch strings.ToLower(fields[1]) {
			case "desc", "descending":
				desc = true
			}
		}
		out = append(out, cmsOrderPart{field: fields[0], desc: desc})
	}
	return out
}

// applyCmsOrder 把 order 参数（或默认串）应用到 stmt；prefix 用于带别名 JOIN 查询。
func applyCmsOrder(stmt *dbx.DBXStmt, order, def string, prefix ...string) {
	p := ""
	if len(prefix) > 0 && prefix[0] != "" {
		p = prefix[0] + "."
	}
	if strings.TrimSpace(order) == "" {
		for _, part := range strings.Split(def, ",") {
			fields := strings.Fields(strings.TrimSpace(part))
			if len(fields) == 0 || !isIdentStr(fields[0]) {
				continue
			}
			if len(fields) > 1 && strings.EqualFold(fields[1], "DESC") {
				stmt.Desc(p + fields[0])
			} else {
				stmt.Asc(p + fields[0])
			}
		}
		return
	}
	for _, part := range parseCmsOrder(order) {
		if !isIdentStr(part.field) {
			continue
		}
		if part.desc {
			stmt.Desc(p + part.field)
		} else {
			stmt.Asc(p + part.field)
		}
	}
}

func isIdentStr(s string) bool {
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

func likeEsc(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "%", "\\%")
	s = strings.ReplaceAll(s, "_", "\\_")
	return s
}

// backendLang 复刻 PHP get_backend_lang：query 的 acode 优先，其次 cookie b_lg，默认 cn。
func backendLang(c *xf.Context) string {
	if v := strings.TrimSpace(c.QueryParam("acode")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.CookieValue("b_lg")); v != "" {
		return v
	}
	return "cn"
}

func currentNickname(c *xf.Context) string {
	if a, ok := auth.CurrentAdminFromCtx(c); ok {
		if strings.TrimSpace(a.Nickname) != "" {
			return a.Nickname
		}
		return a.Username
	}
	return ""
}

func currentUsername(c *xf.Context) string {
	if a, ok := auth.CurrentAdminFromCtx(c); ok {
		return a.Username
	}
	return ""
}
