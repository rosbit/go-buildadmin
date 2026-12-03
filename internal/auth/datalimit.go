// 管理员数据权限：复刻 PHP app/common/controller/Backend.php::getDataLimitAdminIds()。
//
// PHP 把它注入在 queryBuilder() 里（`[$dataLimitField,'in',$adminIds]`），凡走 queryBuilder 的动作
// 都受限；auth.Admin 声明了 $dataLimit='allAuthAndOthers' + $dataLimitField='id'，
// 所以「管理员」列表/编辑/删除只能碰自己 + 权限被自己完全覆盖且自己另有额外权限的那些分组里的管理员。
// 未注册 queryBuilder 的动作（如 edit）在 PHP 里是取到行之后逐行比对，语义相同。
package auth

import (
	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// GroupAdminIDs 复刻 Auth::getGroupAdmins()：分组内管理员的 uid 列表。
func GroupAdminIDs(groupIDs []int64) []int64 {
	if len(groupIDs) == 0 {
		return nil
	}
	args := make([]interface{}, 0, len(groupIDs))
	for _, id := range groupIDs {
		args = append(args, id)
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_group_access")).Cols("uid").Where(dbx.In("group_id", args...)).List(&rows); err != nil {
		return nil
	}
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		normalizeRow(r)
		out = append(out, toInt64(r["uid"]))
	}
	return out
}

// DataLimitAdminIDs 返回当前管理员的数据范围。
// 返回 nil 表示「不加限制」——只有超管会拿到 nil（PHP 在函数开头用 isSuperAdmin() 短路）。
// 非超管恒含自己，所以权限再低也至少管得动自己这一行。
func DataLimitAdminIDs(admin *CurrentAdmin, method string) []int64 {
	if admin == nil || admin.Super {
		return nil
	}
	return withSelf(GroupAdminIDs(AllAuthGroupsEnabled(admin.ID, method)), admin.ID)
}

// withSelf 复刻 PHP 的 `$adminIds[] = $this->auth->id; return array_unique($adminIds);`。
// 不去掉 0：PHP 也不会，auth->id 异常时两边行为要一致（范围里只有 0，等于谁都看不到）。
func withSelf(ids []int64, self int64) []int64 {
	seen := make(map[int64]bool, len(ids)+1)
	out := make([]int64, 0, len(ids)+1)
	add := func(id int64) {
		if seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range ids {
		add(id)
	}
	add(self)
	return out
}
