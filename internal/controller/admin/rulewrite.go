// 规则表写入侧的共享实现（auth.Rule 与 user.Rule）。
//
// PHP 在这两个控制器里各写了一遍相同的三段：新增子节点后给分组补权限、
// 改父级时防止父子互指、删除前检查有没有落单的儿子。这里只保留一份实现，
// 免得两侧各自漂移。
package admin

import (
	"errors"
	"sort"
	"strings"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// db.T("admin_rule") 在 cmsmodel.go 声明；这里是与它配对的角色组表名。
// adminGroupTable 角色组表名（运行时拼前缀，包级常量会在 config.Load 前求值）。
func adminGroupTable() string { return db.T("admin_group") }

// insertRowAndGetID 插入一行并取回自增 id。
//
// 通用 CRUD 的 Add 拿不到 id（dbx 的 Insert 只返回 error），而「新增子规则要给分组补权限」
// 必须有 id，所以这里用 dbx.DB.Exec + LastInsertId，与 userrule.go 的 UserRuleAdd 同一套做法。
// 列名来自 tableCols 的白名单产出（只可能是 db.Columns 里真实存在的列名），拼进反引号不构成注入面。
func insertRowAndGetID(table string, data map[string]interface{}) (int64, error) {
	cols := make([]string, 0, len(data))
	for col := range data {
		cols = append(cols, col)
	}
	// 固定列序，便于日志与测试比对同一次写入的 SQL。
	sort.Strings(cols)
	placeholders := make([]string, 0, len(cols))
	args := make([]interface{}, 0, len(cols))
	for _, col := range cols {
		placeholders = append(placeholders, "?")
		args = append(args, data[col])
	}
	sql := "INSERT INTO " + table + " (`" + strings.Join(cols, "`,`") + "`) VALUES (" + strings.Join(placeholders, ",") + ")"
	if len(cols) == 0 {
		return 0, errors.New("empty insert data")
	}
	// xorm 的 Exec 是 (...interface{})，SQL 要作为第一个元素并进参数切片。
	res, err := dbx.DB.Exec(append([]interface{}{sql}, args...)...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// tableCols 只保留表内真实存在的列，并跳过 skip 里点名不要的（主键恒跳过，因为它由调用方单独定位）。
func tableCols(table string, item map[string]interface{}, skip ...string) map[string]interface{} {
	skipSet := map[string]bool{"id": true}
	for _, s := range skip {
		skipSet[s] = true
	}
	cols := db.Columns(table)
	out := make(map[string]interface{}, len(item))
	for k, v := range item {
		if _, ok := cols[k]; !ok || skipSet[k] {
			continue
		}
		out[k] = v
	}
	return out
}

// hasUndeletedRuleChild 复刻 PHP Rule::del 的子级元素检查：
// 有儿子没被一并选中删除时，整批删除被拒绝（两侧 PHP 用的是同一段代码和同一条文案）。
func hasUndeletedRuleChild(ruleTable string, ids []interface{}) (bool, error) {
	if len(ids) == 0 {
		return false, nil
	}
	selected := make(map[int64]bool, len(ids))
	for _, id := range ids {
		selected[toI64(id)] = true
	}
	var children []map[string]interface{}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	if err := queryRows(&children, "SELECT id,pid FROM "+ruleTable+" WHERE pid IN ("+ph+")", ids...); err != nil {
		return false, err
	}
	for _, r := range children {
		if !selected[toI64(r["id"])] {
			return true, nil
		}
	}
	return false, nil
}

// detachRuleCycleParent 复刻 PHP Rule::edit 里注释为「满足意图并消除副作用」的那一步：
// 把 X 的父级改成 Y 时，如果 Y 正好是 X 的儿子，就把 Y 提升为根，避免父子互指成环。
// 成环后 BuildTree 会把这一对整体丢掉（谁都不在 roots 里），菜单上就再也点不开了。
func detachRuleCycleParent(ruleTable string, saveID, newPID int64) {
	if newPID <= 0 || saveID <= 0 {
		return
	}
	var parents []map[string]interface{}
	if err := queryRows(&parents, "SELECT id,pid FROM "+ruleTable+" WHERE id=?", newPID); err != nil || len(parents) == 0 {
		return
	}
	if toI64(parents[0]["pid"]) == saveID {
		_, _ = dbx.XStmt(ruleTable).Where(dbx.Eq("id", newPID)).Update(map[string]interface{}{"pid": int64(0)})
	}
}

// appendGroupRule 复刻 PHP Rule::add 的分组回填：
// 新增的是子节点时，把所有「已经拥有其父级、但还没有这条」的非超管分组补上新节点，
// 否则下级角色会因为缺子节点权限而打不开刚建好的菜单/按钮。
func appendGroupRule(groupTable string, pid, newID int64) {
	if pid <= 0 || newID <= 0 {
		return
	}
	var groups []map[string]interface{}
	if err := queryRows(&groups, "SELECT id,rules FROM "+groupTable+" WHERE rules <> '*'"); err != nil {
		return
	}
	for _, g := range groups {
		next, ok := appendRuleToRulesStr(cmsStr(g["rules"]), pid, newID)
		if !ok {
			continue
		}
		_, _ = dbx.XStmt(groupTable).Where(dbx.Eq("id", toI64(g["id"]))).
			Update(map[string]interface{}{"rules": next})
	}
}

// appendRuleToRulesStr 是 appendGroupRule 的判定核心，对应 PHP 那句
// `if (in_array($data['pid'], $rules) && !in_array($this->model->id, $rules))`：
// 分组已拥有父节点、且还没有新节点时，把新节点追加到 rules 末尾；否则原样不动。
// 入参是 bd_admin_group.rules 的原始逗号串（BuildAdmin 存成 "1,2,3," 这种带尾逗号的形式）。
func appendRuleToRulesStr(rules string, pid, newID int64) (string, bool) {
	rules = strings.Trim(strings.TrimSpace(rules), ",")
	parts := []string{}
	if rules != "" {
		parts = strings.Split(rules, ",")
	}
	hasPid := false
	hasNew := false
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == strconv64(pid) {
			hasPid = true
		}
		if p == strconv64(newID) {
			hasNew = true
		}
	}
	if !hasPid || hasNew {
		return rules, false
	}
	return strings.Join(append(parts, strconv64(newID)), ","), true
}
