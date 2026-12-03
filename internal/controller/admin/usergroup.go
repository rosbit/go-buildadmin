// 会员分组（user.Group 控制器，/admin/user.Group/index|add|edit|del|select）。
//
// 对应 PHP app/admin/controller/user/Group.php（继承通用 Backend trait）：
//   - 前端提交的 rules 是「规则 id 数组」，入库前走 handleRules：
//     全选了所有 user_rule → 存 '*'，否则存逗号分隔的 id 串；
//     非数组/空数组 → 不写该字段（新增时为空，编辑时保持原值）；
//   - 编辑回显时把 rules 转成数组，并剔除「作为其他选中规则父级」的 id
//     （父级勾选状态由子级决定，否则整棵树显示成全选）；'*' 展开全部 id，
//     便于 el-tree 直接呈全选态（PHP 原样返回 ['*']，由前端特判，效果一致）；
//   - user_group.status 是数字 0/1（不同于 ba_user.status 的 enable/disable）；
//   - PHP 的 select() 是空实现（trait index 遇到 select=1 继续走列表），
//     故 UserGroupSelect 直接复用列表逻辑；
//   - 会员侧权限每次实时查库（auth.UserGroupRuleIDs 无缓存），分组/规则变更后
//     不需要像 auth.Group 那样 InvalidateRules。
package admin

import (
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// UserGroupIndex 分组列表（GET /admin/user.Group/index）；
// remoteSelect 会带 search=[{field:status,val:1,operator:eq}]。
func UserGroupIndex(c *xf.Context) error {
	page := atoiDef(c.QueryParam("page"), 1)
	limit := atoiDef(c.QueryParam("limit"), 10)

	where := []string{"1=1"}
	args := []interface{}{}
	if kw := strings.TrimSpace(c.QueryParam("quickSearch")); kw != "" {
		where = append(where, "name LIKE ?")
		args = append(args, "%"+likeEsc(kw)+"%")
	}
	for _, f := range crud.ParseSearch(c) {
		field := strings.TrimSpace(f.Field)
		val := strings.TrimSpace(f.Val)
		if val == "" {
			continue
		}
		op := strings.ToUpper(strings.TrimSpace(f.Operator))
		col := ""
		switch field {
		case "id":
			col = "id"
		case "name":
			col = "name"
		case "status":
			col = "status"
		}
		if col == "" {
			continue
		}
		switch op {
		case "EQ", "=", "":
			where = append(where, col+" = ?")
			args = append(args, val)
		case "NEQ", "!=", "<>":
			where = append(where, col+" <> ?")
			args = append(args, val)
		case "LIKE":
			where = append(where, col+" LIKE ?")
			args = append(args, "%"+likeEsc(val)+"%")
		case "NOT LIKE":
			where = append(where, col+" NOT LIKE ?")
			args = append(args, "%"+likeEsc(val)+"%")
		}
	}

	whereSQL := strings.Join(where, " AND ")
	var countRows []map[string]interface{}
	if err := queryRows(&countRows, "SELECT COUNT(*) AS c FROM "+db.T("user_group")+" WHERE "+whereSQL, args...); err != nil {
		return response.Fail(c, err.Error())
	}
	total := int64(0)
	if len(countRows) > 0 {
		total = toI64(countRows[0]["c"])
	}

	order := "id ASC"
	if o := strings.TrimSpace(c.QueryParam("order")); o != "" {
		parts := strings.Split(o, ",")
		field := strings.TrimSpace(parts[0])
		if isIdentStr(field) {
			if len(parts) > 1 && strings.EqualFold(strings.TrimSpace(parts[1]), "descending") {
				order = field + " DESC"
			} else {
				order = field + " ASC"
			}
		}
	}

	rows := []map[string]interface{}{}
	sql := "SELECT * FROM " + db.T("user_group") + " WHERE " + whereSQL + " ORDER BY " + order + " LIMIT ? OFFSET ?"
	if err := queryRows(&rows, sql,
		append(append([]interface{}{}, args...), limit, (page-1)*limit)...); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		crud.NormalizeRow(r)
	}
	return response.PageRemark(c, rows, total, authRemark(c))
}

// UserGroupSelect 远程下拉（/admin/user.Group/select）。
// PHP trait 的 select() 为空、index 直接返回分页列表，这里等价复用 UserGroupIndex。
func UserGroupSelect(c *xf.Context) error { return UserGroupIndex(c) }

// UserGroupAdd 新增分组（POST /admin/user.Group/add）。
func UserGroupAdd(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		return response.Fail(c, "Parameter error")
	}
	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return response.Fail(c, err.Error())
	}
	if item == nil {
		return response.Fail(c, "Parameter %s can not be empty")
	}
	name := strings.TrimSpace(cmsStr(item["name"]))
	if name == "" {
		return response.Fail(c, "Group name cannot be empty")
	}

	now := time.Now().Unix()
	data := map[string]interface{}{
		"name":        name,
		"status":      defaultIfEmpty(cmsStr(item["status"]), "1"),
		"create_time": now,
		"update_time": now,
	}
	if rules, ok := normalizeGroupRules(item["rules"]); ok {
		data["rules"] = rules
	}
	if err := dbx.XStmt(db.T("user_group")).Insert(data); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Added successfully", nil)
}

// UserGroupEdit 编辑回显与保存（GET/POST /admin/user.Group/edit）。
func UserGroupEdit(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		id := toI64(c.QueryParam("id"))
		if id == 0 {
			return response.Fail(c, "Record not found")
		}
		var rows []map[string]interface{}
		if err := queryRows(&rows, "SELECT * FROM "+db.T("user_group")+" WHERE id=? LIMIT 1", id); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			return response.Fail(c, "Record not found")
		}
		row := rows[0]
		crud.NormalizeRow(row)
		row["rules"] = groupRulesForEdit(cmsStr(row["rules"]))
		return response.Success(c, map[string]interface{}{"row": row})
	}

	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return response.Fail(c, err.Error())
	}
	if item == nil {
		return response.Fail(c, "Parameter %s can not be empty")
	}
	saveID := toI64(item["id"])
	if saveID == 0 {
		saveID = toI64(c.QueryParam("id"))
	}
	if saveID == 0 {
		return response.Fail(c, "Record not found")
	}

	updates := map[string]interface{}{}
	if v, ok := item["name"]; ok {
		name := strings.TrimSpace(cmsStr(v))
		if name == "" {
			return response.Fail(c, "Group name cannot be empty")
		}
		updates["name"] = name
	}
	if v, ok := item["status"]; ok {
		updates["status"] = cmsStr(v)
	}
	if rules, ok := normalizeGroupRules(item["rules"]); ok {
		updates["rules"] = rules
	}
	updates["update_time"] = time.Now().Unix()

	if _, err := dbx.XStmt(db.T("user_group")).Where(dbx.Eq("id", saveID)).Update(updates); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Update successful", nil)
}

// UserGroupDel 删除分组（PHP trait del，无额外联动）。
func UserGroupDel(c *xf.Context) error {
	ids := queryIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "Parameter %s can not be empty")
	}
	if err := dbx.XStmt(db.T("user_group")).Where(dbx.In("id", ids...)).Delete(&memberBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Deleted successfully", nil)
}

// normalizeGroupRules 复刻 PHP Group::handleRules：
// 数组且非空 → 全选 user_rule 则 '*'，否则逗号串；否则 ok=false（调用方不写该列）。
func normalizeGroupRules(v interface{}) (string, bool) {
	list, ok := toStringSlice(v)
	if !ok || len(list) == 0 {
		return "", false
	}
	var all []map[string]interface{}
	if err := queryRows(&all, "SELECT id FROM "+db.T("user_rule")); err != nil {
		return strings.Join(list, ","), true
	}
	selected := map[string]bool{}
	for _, id := range list {
		selected[id] = true
	}
	super := len(all) > 0
	for _, r := range all {
		if !selected[cmsStr(r["id"])] {
			super = false
			break
		}
	}
	if super {
		return "*", true
	}
	return strings.Join(list, ","), true
}

// groupRulesForEdit 把 rules 转成 id 数组，并剔除「作为选中规则父级」的 id。
// 复刻 PHP Group::edit GET：取选中规则的 distinct pid 集合，再从数组里移除这些 pid。
func groupRulesForEdit(rules string) []string {
	rules = strings.TrimSpace(rules)
	if rules == "" {
		return []string{}
	}
	if rules == "*" {
		// '*' 表示全选，前端树需要所有 id 才能显示全选状态。
		var all []map[string]interface{}
		if err := queryRows(&all, "SELECT id FROM "+db.T("user_rule")); err == nil {
			out := make([]string, 0, len(all))
			for _, r := range all {
				out = append(out, cmsStr(r["id"]))
			}
			return out
		}
		return []string{"*"}
	}
	ids := strings.Split(rules, ",")
	idArgs := make([]interface{}, 0, len(ids))
	keep := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		idArgs = append(idArgs, id)
		keep[id] = true
	}
	if len(idArgs) == 0 {
		return []string{}
	}

	var rows []map[string]interface{}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(idArgs)), ",")
	if err := queryRows(&rows, "SELECT DISTINCT pid FROM "+db.T("user_rule")+" WHERE id IN ("+ph+")", idArgs...); err == nil {
		for _, r := range rows {
			delete(keep, cmsStr(r["pid"]))
		}
	}
	out := make([]string, 0, len(keep))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && keep[id] {
			out = append(out, id)
		}
	}
	return out
}

// toStringSlice 把 JSON 数组/逗号串统一成字符串数组（前端可能传 ["1","2"] 或 "1,2"）。
func toStringSlice(v interface{}) ([]string, bool) {
	switch x := v.(type) {
	case []interface{}:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s := strings.TrimSpace(cmsStr(item))
			if s != "" {
				out = append(out, s)
			}
		}
		return out, true
	case []string:
		return x, true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return nil, false
		}
		parts := strings.Split(s, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out, true
	}
	return nil, false
}
