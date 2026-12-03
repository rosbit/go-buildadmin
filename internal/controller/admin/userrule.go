// 会员权限规则（user.Rule 控制器，/admin/user.Rule/index|add|edit|del|sortable|select）。
//
// 对应 PHP app/admin/controller/user/Rule.php + app/admin/model/UserRule.php：
//   - 列表是树形（前端 :pagination="false" + unfold 按钮），默认排序 weigh desc（+ id asc 稳定化）；
//   - assembleTree = isTree && !initValue：有 initValue[] 时不组树（远程下拉回显指定节点）；
//   - 新增后把 weigh 更新为自身 id（UserRule::onAfterInsert）；
//   - 新增子规则时，给所有「rules<>'*' 且已包含父规则」的 user_group 补上新规则 id
//     （PHP Rule::add 在事务里做；复用 rulewrite.go 的 appendGroupRule）；
//   - 编辑时若把 pid 指向自己的直接子级，先把父级 pid 置 0（消除环，
//     复用 rulewrite.go 的 detachRuleCycleParent）；
//   - 删除前检查子级：子级未一起删除时报「请先删除子级」（与 auth.Rule 同文案）；
//   - select 的 options 是「树枝缩进」的平铺数组（PHP tree->assembleTree(getTreeArray(data,'title'))），
//     与 auth.Rule::select 一致走 auth.TreeSelectFlat；条件同 index（keyword/initValue/status=1）；
//   - user_rule 的 status 是数字 0/1。
//
// 与 PHP/go-yeast-admin 的差异：删除规则后会把被删 id 从各分组的 rules 串里摘掉
// （PHP 不清理，留下悬空 id；Go 侧兜底防止分组回显出无主节点）。
package admin

import (
	"strconv"
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// userRuleCRUD 只为 sortable 复用通用 weigh 增量重排（与 auth.Rule 的 RuleSortable 同款）。
var userRuleCRUD = crud.New(crud.Config{
	Table:        "user_rule",
	SearchFields: []string{"title", "name", "path"},
	OrderBy:      "weigh DESC,id ASC",
})

// UserRuleIndex 规则列表（GET /admin/user.Rule/index，默认树形）。
func UserRuleIndex(c *xf.Context) error {
	// PHP index：select=1 走 select() 分支后直接响应 {options}。
	if truthyParam(c.QueryParam("select")) {
		return UserRuleSelect(c)
	}

	where, args, hasInit := userRuleConds(c)

	order := "weigh DESC, id ASC"
	if o := strings.TrimSpace(c.QueryParam("order")); o != "" {
		if col, desc, ok := userRuleOrder(o); ok {
			if desc {
				order = col + " DESC, id ASC"
			} else {
				order = col + " ASC, id ASC"
			}
		}
	}

	rows := []map[string]interface{}{}
	if err := queryRows(&rows,
		"SELECT * FROM "+db.T("user_rule")+" WHERE "+strings.Join(where, " AND ")+" ORDER BY "+order,
		args...); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		crud.NormalizeRow(r)
	}

	list := rows
	if userRuleAssembleTree(c, hasInit) {
		list = buildRuleTree(rows)
	}
	// PHP 返回 {list, remark}（不分页，无 total）。
	return response.Success(c, map[string]interface{}{"list": list, "remark": authRemark(c)})
}

// UserRuleSelect 远程下拉（/admin/user.Rule/select）：status=1，options 为树枝缩进平铺。
func UserRuleSelect(c *xf.Context) error {
	where, args, hasInit := userRuleConds(c)
	where = append(where, "status = ?")
	args = append(args, "1")

	rows := []map[string]interface{}{}
	if err := queryRows(&rows,
		"SELECT * FROM "+db.T("user_rule")+" WHERE "+strings.Join(where, " AND ")+" ORDER BY weigh DESC, id ASC",
		args...); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		crud.NormalizeRow(r)
	}

	options := rows
	if userRuleAssembleTree(c, hasInit) {
		options = auth.TreeSelectFlat(buildRuleTree(rows), "title")
	}
	return response.Success(c, map[string]interface{}{"options": options})
}

// UserRuleSortable 规则拖拽排序（POST /admin/user.Rule/sortable）。
func UserRuleSortable(c *xf.Context) error { return userRuleCRUD.Sortable(c) }

// userRuleConds 组装 index/select 共用的查询条件（PHP getRules：keyword + initValue）。
// 返回 hasInit：有初始化值时不组装树。
func userRuleConds(c *xf.Context) ([]string, []interface{}, bool) {
	where := []string{"1=1"}
	args := []interface{}{}

	initVals := ajaxMultiParam(c, "initValue")
	hasInit := len(initVals) > 0
	initKey := strings.TrimSpace(c.QueryParam("initKey"))
	if initKey == "" {
		initKey = "id"
	}
	if hasInit && isIdentStr(initKey) {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(initVals)), ",")
		where = append(where, initKey+" IN ("+ph+")")
		for _, v := range initVals {
			args = append(args, v)
		}
	}

	if kw := strings.TrimSpace(c.QueryParam("quickSearch")); kw != "" {
		// PHP 按空格分词，每个词都要命中 title。
		for _, word := range strings.Fields(kw) {
			where = append(where, "title LIKE ?")
			args = append(args, "%"+likeEsc(word)+"%")
		}
	}
	return where, args, hasInit
}

// userRuleAssembleTree 复刻 PHP initialize：assembleTree = isTree(默认 true) && !initValue。
func userRuleAssembleTree(c *xf.Context, hasInit bool) bool {
	isTree := true
	if v := strings.TrimSpace(c.QueryParam("isTree")); v != "" {
		isTree = !strings.EqualFold(v, "false")
	}
	return isTree && !hasInit
}

// UserRuleAdd 新增规则（POST /admin/user.Rule/add）。
// weigh 最终等于自身 id（onAfterInsert 需要先拿到自增 id，走 insertRowAndGetID），
// 并把新节点补进「已包含父规则」的非 * 分组。
func UserRuleAdd(c *xf.Context) error {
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
	title := strings.TrimSpace(cmsStr(item["title"]))
	if title == "" {
		return response.Fail(c, "Rule title cannot be empty")
	}
	name := strings.TrimSpace(cmsStr(item["name"]))
	if name == "" {
		return response.Fail(c, "Rule name cannot be empty")
	}

	now := time.Now().Unix()
	data := map[string]interface{}{
		"pid":            toI64(item["pid"]),
		"type":           defaultIfEmpty(cmsStr(item["type"]), "menu"),
		"title":          title,
		"name":           name,
		"path":           cmsStr(item["path"]),
		"icon":           cmsStr(item["icon"]),
		"menu_type":      defaultIfEmpty(cmsStr(item["menu_type"]), "tab"),
		"url":            cmsStr(item["url"]),
		"component":      normalizeComponent(cmsStr(item["component"])),
		"no_login_valid": toI64(item["no_login_valid"]),
		"extend":         defaultIfEmpty(cmsStr(item["extend"]), "none"),
		"remark":         cmsStr(item["remark"]),
		"weigh":          toI64(item["weigh"]),
		"status":         defaultIfEmpty(cmsStr(item["status"]), "1"),
		"create_time":    now,
		"update_time":    now,
	}

	newID, err := insertRowAndGetID(db.T("user_rule"), data)
	if err != nil {
		return response.Fail(c, err.Error())
	}

	// onAfterInsert：weigh = 自身 id。
	if newID > 0 {
		_, _ = dbx.XStmt(db.T("user_rule")).Where(dbx.Eq("id", newID)).
			Update(map[string]interface{}{"weigh": newID})
	}

	// 子规则：把新 id 补进「已包含父规则」的分组（* 分组无需补）。
	if pid := toI64(data["pid"]); pid > 0 && newID > 0 {
		appendGroupRule(db.T("user_group"), pid, newID)
	}
	return response.SuccessMsg(c, "Added successfully", nil)
}

// UserRuleEdit 编辑回显与保存（GET/POST /admin/user.Rule/edit）。
func UserRuleEdit(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		id := toI64(c.QueryParam("id"))
		if id == 0 {
			return response.Fail(c, "Record not found")
		}
		var rows []map[string]interface{}
		if err := queryRows(&rows, "SELECT * FROM "+db.T("user_rule")+" WHERE id=? LIMIT 1", id); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			return response.Fail(c, "Record not found")
		}
		row := rows[0]
		crud.NormalizeRow(row)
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

	// 消除环：若新父级的 pid 正好是本节点，先把父级提升为根（PHP edit 的「满足意图并消除副作用」）。
	detachRuleCycleParent(db.T("user_rule"), saveID, toI64(item["pid"]))

	// PHP preExcludeFields 只排 create_time/update_time，remark 可编辑。
	updates := tableCols(db.T("user_rule"), item, "create_time", "update_time")
	if v, ok := updates["component"]; ok {
		updates["component"] = normalizeComponent(cmsStr(v))
	}
	if v, ok := updates["title"]; ok && strings.TrimSpace(cmsStr(v)) == "" {
		return response.Fail(c, "Rule title cannot be empty")
	}
	if v, ok := updates["name"]; ok && strings.TrimSpace(cmsStr(v)) == "" {
		return response.Fail(c, "Rule name cannot be empty")
	}
	updates["update_time"] = time.Now().Unix()

	if _, err := dbx.XStmt(db.T("user_rule")).Where(dbx.Eq("id", saveID)).Update(updates); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Update successful", nil)
}

// UserRuleDel 删除规则：子级未一并删除时报错（PHP Rule::del 的 subData 检查）。
func UserRuleDel(c *xf.Context) error {
	ids := queryIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "Parameter %s can not be empty")
	}
	bad, err := hasUndeletedRuleChild(db.T("user_rule"), ids)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	if bad {
		// 与 auth.Rule 同一文案（PHP 两侧用的是同一个 lang key）。
		return response.Fail(c, groupChildMsg)
	}

	if err := dbx.XStmt(db.T("user_rule")).Where(dbx.In("id", ids...)).Delete(&memberBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	// 从分组 rules 里摘掉被删节点，避免悬空 id（PHP 不清，Go 侧兜底）。
	removeRulesFromGroups(ids)
	return response.SuccessMsg(c, "Deleted successfully", nil)
}

// buildRuleTree 按 pid 组装树；子节点键名 children（前端 el-table 的树形约定）。
// 父级缺失的节点提升为根，避免节点整体消失。
func buildRuleTree(rows []map[string]interface{}) []map[string]interface{} {
	existing := make(map[int64]bool, len(rows))
	for _, r := range rows {
		existing[toI64(r["id"])] = true
	}
	byParent := map[int64][]map[string]interface{}{}
	for _, r := range rows {
		pid := toI64(r["pid"])
		if pid != 0 && !existing[pid] {
			pid = 0
		}
		byParent[pid] = append(byParent[pid], r)
	}
	var attach func(nodes []map[string]interface{}) []map[string]interface{}
	attach = func(nodes []map[string]interface{}) []map[string]interface{} {
		for _, n := range nodes {
			kids, ok := byParent[toI64(n["id"])]
			if ok && len(kids) > 0 {
				n["children"] = attach(kids)
			} else {
				// 叶子必须给空数组，否则前端不出展开图标。
				n["children"] = []map[string]interface{}{}
			}
		}
		return nodes
	}
	roots := byParent[0]
	if roots == nil {
		return []map[string]interface{}{}
	}
	return attach(roots)
}

// removeRulesFromGroups 从所有分组的 rules 里移除被删除的规则 id。
func removeRulesFromGroups(ids []interface{}) {
	drop := map[string]bool{}
	for _, id := range ids {
		drop[strconv.FormatInt(toI64(id), 10)] = true
	}
	var groups []map[string]interface{}
	if err := queryRows(&groups, "SELECT id,rules FROM "+db.T("user_group")+" WHERE rules <> '*'"); err != nil {
		return
	}
	for _, g := range groups {
		rules := strings.Trim(cmsStr(g["rules"]), ",")
		if rules == "" {
			continue
		}
		parts := strings.Split(rules, ",")
		keep := make([]string, 0, len(parts))
		changed := false
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if drop[p] {
				changed = true
				continue
			}
			keep = append(keep, p)
		}
		if changed {
			_, _ = dbx.XStmt(db.T("user_group")).Where(dbx.Eq("id", toI64(g["id"]))).
				Update(map[string]interface{}{"rules": strings.Join(keep, ",")})
		}
	}
}

// userRuleOrder 只允许规则表内的列参与排序。
func userRuleOrder(order string) (string, bool, bool) {
	parts := strings.Split(order, ",")
	if len(parts) == 0 {
		return "", false, false
	}
	field := strings.TrimSpace(parts[0])
	switch field {
	case "id", "weigh", "status", "pid", "title":
	default:
		return "", false, false
	}
	desc := len(parts) > 1 && strings.EqualFold(strings.TrimSpace(parts[1]), "descending")
	return field, desc, true
}
