// RBAC：复刻 BuildAdmin 的「管理员 → 分组 → 规则」权限模型。
//
// 数据模型：
//   - ba_admin_group_access(uid, group_id)   管理员与分组的多对多关系
//   - ba_admin_group(id, pid, rules, status) 分组，rules 是逗号分隔的 ba_admin_rule.id 列表，'*' 表示全部权限
//   - ba_admin_rule(id, pid, type, name, ...) 规则/菜单，name 即权限节点（如 routine/config/edit）
//
// 校验方式与 PHP ba\Auth 一致：取管理员所有启用分组 rules 的并集，若含 '*' 则放行一切；
// 否则把规则名（小写）与「请求路径归一化后的节点」比对。
package auth

import (
	"strings"
	"sync"
	"time"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// ruleCacheTTL 权限缓存时长。权限变更（改分组/规则）后最多滞后这么久生效，
// 避免每个请求都做 3 次权限查询；写操作里会调用 InvalidateRules 主动失效。
const ruleCacheTTL = 15 * time.Second

type cachedRules struct {
	names map[string]bool
	super bool
	at    time.Time
}

var (
	rulesMu    sync.Mutex
	rulesCache = map[int64]cachedRules{}
)

// InvalidateRules 清空权限缓存（分组/规则/管理员变更后调用）。
func InvalidateRules() {
	rulesMu.Lock()
	rulesCache = map[int64]cachedRules{}
	rulesMu.Unlock()
}

// InvalidateRulesOf 只失效某个管理员的权限缓存。
func InvalidateRulesOf(adminID int64) {
	rulesMu.Lock()
	delete(rulesCache, adminID)
	rulesMu.Unlock()
}

// GroupIDs 返回管理员所属的分组 id。
func GroupIDs(adminID int64) []int64 {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_group_access")).Where(dbx.Eq("uid", adminID)).List(&rows); err != nil {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		normalizeRow(r)
		ids = append(ids, toInt64(r["group_id"]))
	}
	return ids
}

// RuleIDs 返回管理员所有启用分组的规则 id（含特殊标记 "*"）。
func RuleIDs(adminID int64) []string {
	groupIDs := GroupIDs(adminID)
	if len(groupIDs) == 0 {
		return nil
	}
	ids := make([]interface{}, 0, len(groupIDs))
	for _, g := range groupIDs {
		ids = append(ids, g)
	}
	var groups []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_group")).Where(dbx.In("id", ids...), dbx.Eq("status", "1")).List(&groups); err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range groups {
		normalizeRow(g)
		rules, _ := g["rules"].(string)
		for _, item := range strings.Split(rules, ",") {
			item = strings.TrimSpace(item)
			if item == "" || seen[item] {
				continue
			}
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

// IsSuperAdmin 复刻 PHP Auth::isSuperAdmin：任一分组 rules 含 '*'。
func IsSuperAdmin(adminID int64) bool {
	for _, id := range RuleIDs(adminID) {
		if id == "*" {
			return true
		}
	}
	return false
}

// RuleNames 返回管理员拥有的权限节点集合（全小写）以及是否超级管理员。
func RuleNames(adminID int64) (map[string]bool, bool) {
	rulesMu.Lock()
	if e, ok := rulesCache[adminID]; ok && time.Since(e.at) < ruleCacheTTL {
		rulesMu.Unlock()
		return e.names, e.super
	}
	rulesMu.Unlock()

	names := map[string]bool{}
	super := false
	var idVals []interface{}
	for _, id := range RuleIDs(adminID) {
		if id == "*" {
			super = true
			continue
		}
		if n := toInt64(id); n != 0 {
			idVals = append(idVals, n)
		}
	}
	if !super && len(idVals) > 0 {
		var rows []map[string]interface{}
		if err := dbx.XStmt(db.T("admin_rule")).Where(dbx.In("id", idVals...), dbx.Eq("status", "1")).List(&rows); err == nil {
			for _, r := range rows {
				normalizeRow(r)
				name := strings.ToLower(asString(r["name"]))
				if name != "" {
					names[name] = true
				}
			}
		}
	}

	rulesMu.Lock()
	rulesCache[adminID] = cachedRules{names: names, super: super, at: time.Now()}
	rulesMu.Unlock()
	return names, super
}

// Can 判断管理员是否有某个权限节点。
func Can(adminID int64, node string) bool {
	if node == "" {
		return true
	}
	names, super := RuleNames(adminID)
	if super {
		return true
	}
	return names[strings.ToLower(node)]
}

// NodeFromPath 把后台 URL 归一化成权限节点：
//
//	/admin/routine.Config/edit  → routine/config/edit
//	/admin/auth.admin/index     → auth/admin/index
//
// 与 ba_admin_rule.name 的命名一致（模块小写 + '/' + 控制器小写 + '/' + 方法小写）。
func NodeFromPath(path string) string {
	p := strings.TrimPrefix(path, "/admin/")
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return ""
	}
	seg := strings.SplitN(p, "/", 2)
	ctrl := strings.ReplaceAll(seg[0], ".", "/")
	if len(seg) == 1 {
		return strings.ToLower(ctrl)
	}
	return strings.ToLower(ctrl + "/" + seg[1])
}

// Menus 返回当前管理员可见的规则树（含按钮节点，由前端按 type 过滤）。
func Menus(adminID int64) []map[string]interface{} {
	return BuildTree(applyMenuKeepalive(VisibleRules(adminID, true)))
}

// applyMenuKeepalive 复刻 PHP getOriginAuthRules 的这一步：keepalive 非空（PHP !empty）时换成规则 name。
// SPA 侧 layouts/backend/router-view/main.vue 用 `typeof meta.keepalive == 'string'` 判定，
// 留 0/1 的话多标签缓存整体不生效。
// MySQL 驱动把 tinyint 列扫成 int64（normalizeRow 只处理 []byte），故真值判断必须覆盖数字形态。
func applyMenuKeepalive(rows []map[string]interface{}) []map[string]interface{} {
	for _, r := range rows {
		if phpTruthy(r["keepalive"]) {
			r["keepalive"] = asString(r["name"])
		}
	}
	return rows
}

// phpTruthy 对应 PHP !empty()：nil/0/""/"0"/false 为假，其余为真。
func phpTruthy(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int64:
		return x != 0
	case int:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "0"
	case []byte:
		s := string(x)
		return s != "" && s != "0"
	}
	return true
}

// VisibleRules 查询管理员可见的规则。
//   - 超管：全部启用规则
//   - 普通管理员：id 在分组 rules 并集内且启用的规则
func VisibleRules(adminID int64, onlyEnabled bool) []map[string]interface{} {
	stmt := dbx.XStmt(db.T("admin_rule"))
	names, super := RuleNames(adminID)
	if !super {
		if len(names) == 0 {
			return nil
		}
		// 按 name 过滤（规则 id 与 name 都要能对上，这里用 name 集合反查 id 更直接）
		var idVals []interface{}
		for _, id := range RuleIDs(adminID) {
			if id != "*" {
				if n := toInt64(id); n != 0 {
					idVals = append(idVals, n)
				}
			}
		}
		if len(idVals) == 0 {
			return nil
		}
		stmt = stmt.Where(dbx.In("id", idVals...))
	}
	if onlyEnabled {
		stmt = stmt.Where(dbx.Eq("status", "1"))
	}
	var rows []map[string]interface{}
	if err := stmt.Desc("weigh").Asc("id").List(&rows); err != nil {
		return nil
	}
	for _, r := range rows {
		normalizeRow(r)
	}
	return rows
}

// BuildTree 把扁平行组装成树（children 恒为数组，前端 el-table/el-tree 直接可用）。
// pid 指向的父节点不在结果集内时：菜单类节点提升为根（避免按权限过滤后菜单丢失），
// 按钮类节点丢弃（否则会以「查看 / 编辑 / 删除」的形式散落在根菜单上）。
func BuildTree(rows []map[string]interface{}) []map[string]interface{} {
	idSet := make(map[int64]bool, len(rows))
	for _, r := range rows {
		idSet[toInt64(r["id"])] = true
	}
	children := map[int64][]map[string]interface{}{}
	roots := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		pid := toInt64(r["pid"])
		r["children"] = []map[string]interface{}{}
		if pid == 0 {
			roots = append(roots, r)
			continue
		}
		if !idSet[pid] {
			if asString(r["type"]) == "button" {
				continue
			}
			roots = append(roots, r)
			continue
		}
		children[pid] = append(children[pid], r)
	}
	var attach func(nodes []map[string]interface{})
	attach = func(nodes []map[string]interface{}) {
		for _, n := range nodes {
			if kids, ok := children[toInt64(n["id"])]; ok {
				n["children"] = kids
				attach(kids)
			}
		}
	}
	attach(roots)
	return roots
}

// RuleTree 返回全部规则树。
func RuleTree(onlyEnabled bool) []map[string]interface{} {
	return BuildTree(AllRules(onlyEnabled))
}

// AllRules 返回全部规则（平铺，按 weigh DESC, id ASC）。
func AllRules(onlyEnabled bool) []map[string]interface{} {
	stmt := dbx.XStmt(db.T("admin_rule"))
	if onlyEnabled {
		stmt = stmt.Where(dbx.Eq("status", "1"))
	}
	var rows []map[string]interface{}
	if err := stmt.Desc("weigh").Asc("id").List(&rows); err != nil {
		return nil
	}
	for _, r := range rows {
		normalizeRow(r)
	}
	return rows
}
