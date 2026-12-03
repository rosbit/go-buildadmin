// 分组的数据范围：复刻 PHP app/admin/library/Auth::getAllAuthGroups()。
//
// PHP 用它做两件事：角色组列表/下拉只放出「本管理员管得到」的分组（admin\Group::getGroups），
// 以及编辑、删除分组前的 checkAuth。判定口径就是横幅里那句话——
// 权限相同算同级、包含且有额外权限才算上级，所以同级不能管同级。
package auth

import (
	"strings"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// GroupAuthMethod 复刻 auth\Group::$authMethod = 'allAuthAndOthers'：
// 要拥有该分组的全部权限、并且自己还有额外权限，才算「管得住」这个分组。
const GroupAuthMethod = "allAuthAndOthers"

// AllAuthMethods 本管理员「拥有该分组全部权限」即可操作的口径（PHP 的另一种取值，
// 改了 $authMethod 才会走到；这里保留常量便于对照）。
const AllAuthMethod = "allAuth"

// AllAuthGroups 返回权限节点是本管理员权限子集的分组 id。
// rules 为 '*'（超管级）或空的分组一律排除；method 只认上面两个值，其余按 PHP 一样什么都不返回。
// 超管不该走到这里——PHP 在调用点用 isSuperAdmin() 短路，超管看全部分组。
//
// 分组查询不带 status 条件，对应 PHP 显式传 `[]` 的那两个调用点（auth\Group 的 getGroups/checkAuth）。
func AllAuthGroups(adminID int64, method string) []int64 {
	return allAuthGroups(adminID, method, false)
}

// AllAuthGroupsEnabled 同 AllAuthGroups，但只统计启用分组。
// 对应 PHP getAllAuthGroups($dataLimit) 的默认分组条件 [['status','=',1]]——
// 数据权限闸（Backend::getDataLimitAdminIds）走的就是这个默认值。
func AllAuthGroupsEnabled(adminID int64, method string) []int64 {
	return allAuthGroups(adminID, method, true)
}

func allAuthGroups(adminID int64, method string, onlyEnabled bool) []int64 {
	owned := RuleIDs(adminID)
	if len(owned) == 0 {
		return nil
	}
	ownedSet := make(map[string]bool, len(owned))
	for _, id := range owned {
		ownedSet[id] = true
	}

	stmt := dbx.XStmt(db.T("admin_group")).Cols("id", "rules")
	if onlyEnabled {
		stmt = stmt.Where(dbx.Eq("status", "1"))
	}
	var rows []map[string]interface{}
	if err := stmt.Asc("id").List(&rows); err != nil {
		return nil
	}

	var out []int64
	for _, r := range rows {
		normalizeRow(r)
		rules := strings.TrimSpace(asString(r["rules"]))
		if rules == "" || rules == "*" {
			continue
		}
		groupRules := make([]string, 0, 8)
		for _, g := range strings.Split(rules, ",") {
			if g = strings.TrimSpace(g); g == "" {
				continue
			}
			if !ownedSet[g] {
				groupRules = nil
				break
			}
			groupRules = append(groupRules, g)
		}
		if len(groupRules) == 0 {
			continue
		}
		switch method {
		case AllAuthMethod:
			out = append(out, toInt64(r["id"]))
		case GroupAuthMethod:
			// PHP 的 array_diff($rules, $groupRules)：去掉分组权限后自己还剩至少一个节点。
			if hasExtraAuth(owned, groupRules) {
				out = append(out, toInt64(r["id"]))
			}
		}
	}
	return out
}

func hasExtraAuth(owned []string, groupRules []string) bool {
	inGroup := make(map[string]bool, len(groupRules))
	for _, g := range groupRules {
		inGroup[g] = true
	}
	for _, id := range owned {
		if !inGroup[id] {
			return true
		}
	}
	return false
}
