package auth

import (
	"strings"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// 会员 RBAC：复刻 PHP extend/ba/Auth.php（会员侧配置为
// auth_group=user_group、auth_group_access 为空、auth_rule=user_rule），
// 即「ba_user.group_id → ba_user_group.rules」这一条链路。
//
// rules 是逗号分隔的 ba_user_rule.id；含 '*' 表示拥有全部权限。

// UserGroupRuleIDs 返回会员所属分组声明的规则 id 集合（含 "*"）。
// 分组被禁用（status != 1）时返回空，对齐 PHP getGroups 的 where ag.status='1'。
func UserGroupRuleIDs(uid int64) []string {
	userTbl := db.T("user")
	groupTbl := db.T("user_group")
	var rows []map[string]interface{}
	err := dbx.XStmt(userTbl).
		SelectCols(groupTbl+".rules AS rules, "+groupTbl+".status AS status").
		// 会员与分组是单值外键（user.group_id），不是多对多。
		LeftJoin(userTbl, groupTbl, userTbl+".group_id = "+groupTbl+".id").
		Where(dbx.Eq(userTbl+".id", uid)).
		Limit(1).List(&rows)
	if err != nil || len(rows) == 0 {
		return nil
	}
	normalizeRow(rows[0])
	// MySQL tinyint 扫成 int64，asString 只会得到 ""；按 PHP where status='1' 的松散比较走 phpTruthy。
	if !phpTruthy(rows[0]["status"]) {
		return nil
	}
	raw := strings.Trim(asString(rows[0]["rules"]), ",")
	if raw == "" {
		return nil
	}
	out := make([]string, 0, 8)
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// UserIsSuper 判断会员是否为「拥有全部权限」的分组。
func UserIsSuper(uid int64) bool {
	for _, id := range UserGroupRuleIDs(uid) {
		if id == "*" {
			return true
		}
	}
	return false
}

// UserRuleRows 返回会员可见的有效规则行（status=1）。
// super 会员返回全部规则，否则按 id 集合过滤。
func UserRuleRows(uid int64) []map[string]interface{} {
	ids := UserGroupRuleIDs(uid)
	if len(ids) == 0 {
		return nil
	}
	var rows []map[string]interface{}
	stmt := dbx.XStmt(db.T("user_rule")).Where(dbx.Eq("status", "1"))
	if !containsStar(ids) {
		args := make([]interface{}, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
		}
		stmt = stmt.Where(dbx.In("id", args...))
	}
	if err := stmt.Desc("weigh").Asc("id").List(&rows); err != nil {
		return nil
	}
	return normalizeRuleRows(rows)
}

// UserCan 判断会员是否拥有某个权限节点。
// node 形如 "account/profile"（controller 小写 + "/" + action 小写），
// 对应 PHP Frontend 里的 controllerPath . '/' . action。
func UserCan(uid int64, node string) bool {
	if node == "" {
		return false
	}
	node = strings.ToLower(node)
	ids := UserGroupRuleIDs(uid)
	if len(ids) == 0 {
		return false
	}
	if containsStar(ids) {
		return true
	}
	for _, r := range UserRuleRows(uid) {
		if asString(r["name"]) == node {
			return true
		}
	}
	return false
}

// UserMenus 返回会员中心左侧菜单树（menu_dir / menu / nav_user_menu / nav）。
// 复刻 ba\Auth::getMenus：按 pid 组装 children。
func UserMenus(uid int64) []map[string]interface{} {
	rows := UserRuleRows(uid)
	menus := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		switch asString(r["type"]) {
		case "menu_dir", "menu", "nav_user_menu", "nav":
			menus = append(menus, r)
		}
	}
	return buildAuthTree(menus)
}

// UserNoLoginRules 返回未登录情况下也有效的规则（ba_user_rule.no_login_valid=1），
// 复刻 api/Index::index 未登录分支：type in route/nav/button。
func UserNoLoginRules() []map[string]interface{} {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("user_rule")).
		Where(dbx.Eq("status", "1")).
		Where(dbx.Eq("no_login_valid", 1)).
		Where(dbx.In("type", "route", "nav", "button")).
		Desc("weigh").Asc("id").
		List(&rows)
	if err != nil {
		return nil
	}
	return buildAuthTree(normalizeRuleRows(rows))
}

// buildAuthTree 按 pid 组装树，子节点键名为 children（与 PHP ba\Auth::getChildren 一致）。
// 父级缺失的节点提升为根，避免整棵子树消失。
func buildAuthTree(rows []map[string]interface{}) []map[string]interface{} {
	byParent := map[int64][]map[string]interface{}{}
	existing := map[int64]bool{}
	for _, r := range rows {
		existing[toInt64(r["id"])] = true
	}
	for _, r := range rows {
		pid := toInt64(r["pid"])
		if pid != 0 && !existing[pid] {
			pid = 0
		}
		byParent[pid] = append(byParent[pid], r)
	}
	var attach func(nodes []map[string]interface{}) []map[string]interface{}
	attach = func(nodes []map[string]interface{}) []map[string]interface{} {
		for _, n := range nodes {
			if kids, ok := byParent[toInt64(n["id"])]; ok && len(kids) > 0 {
				n["children"] = attach(kids)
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

// normalizeRuleRows 把每行的 []byte 转 string，并把 keepalive 语义补成 name
// （前端 el-table 的 render:switch 依赖这些列）。
func normalizeRuleRows(rows []map[string]interface{}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		normalizeRow(r)
		if asString(r["keepalive"]) != "" {
			r["keepalive"] = asString(r["name"])
		}
		out = append(out, r)
	}
	return out
}

func containsStar(ids []string) bool {
	for _, id := range ids {
		if id == "*" {
			return true
		}
	}
	return false
}
