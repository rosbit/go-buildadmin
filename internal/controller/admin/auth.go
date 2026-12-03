// auth 模块的控制器：RBAC 相关接口。
//
// 与通用 CRUD 的差异（必须单独实现）：
//   - auth.Rule / auth.Group 的 index 返回「树」，不是分页列表；
//   - auth.Admin 需要读写 bd_admin_group_access（字段 group_arr / group_name_arr）；
//   - 新增/编辑管理员要处理密码盐值与哈希；
//   - 分组/规则变更后要失效权限缓存。
package admin

import (
	"encoding/json"
	"errors"
	"fmt"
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

// ---- auth.Rule ----

var ruleCRUD = crud.New(crud.Config{
	Table:        "admin_rule",
	SearchFields: []string{"title", "name", "path"},
	OrderBy:      "weigh DESC,id ASC",
})

// RuleIndex 规则/菜单树（GET /admin/auth.Rule/index）。
func RuleIndex(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	keyword := strings.ToLower(strings.TrimSpace(c.QueryParam("quickSearch")))
	if keyword == "" {
		keyword = strings.ToLower(strings.TrimSpace(c.QueryParam("keyword")))
	}

	var rows []map[string]interface{}
	if admin.Super {
		rows = auth.AllRules(false)
	} else {
		rows = auth.VisibleRules(admin.ID, false)
	}
	if keyword != "" {
		filtered := make([]map[string]interface{}, 0, len(rows))
		for _, r := range rows {
			if strings.Contains(strings.ToLower(asStr(r["title"])), keyword) ||
				strings.Contains(strings.ToLower(asStr(r["name"])), keyword) ||
				strings.Contains(strings.ToLower(asStr(r["path"])), keyword) {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}

	// isTree=false（如权限分配时的下拉、远程 select）返回平铺数据。
	if strings.EqualFold(c.QueryParam("isTree"), "false") {
		return response.Page(c, rows, int64(len(rows)))
	}
	return response.Page(c, auth.BuildTree(rows), int64(len(rows)))
}

// RuleSelect 上级菜单远程下拉（/admin/auth.Rule/select）。
// 复刻 PHP auth\Rule::select → getMenus：只出 type in (menu_dir, menu) 且 status=1 的节点，
// 非超管再限own规则；有 initValue（编辑回显选中项）时摊平返回，否则组装带树枝缩进的平铺 options。
func RuleSelect(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	base := auth.AllRules(true)
	if !admin.Super {
		base = auth.VisibleRules(admin.ID, true)
	}
	rows := make([]map[string]interface{}, 0, len(base))
	for _, r := range base {
		t := asStr(r["type"])
		if t != "menu_dir" && t != "menu" {
			continue
		}
		rows = append(rows, r)
	}

	keyword := strings.ToLower(strings.TrimSpace(c.QueryParam("quickSearch")))
	initValues := ajaxMultiParam(c, "initValue")
	initKey := c.QueryParam("initKey")
	if initKey == "" {
		initKey = "id"
	}
	if len(initValues) > 0 {
		want := map[string]bool{}
		for _, v := range initValues {
			want[strings.TrimSpace(v)] = true
		}
		filtered := make([]map[string]interface{}, 0, len(rows))
		for _, r := range rows {
			if want[strings.TrimSpace(asStr(r[initKey]))] {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	} else if keyword != "" {
		filtered := make([]map[string]interface{}, 0, len(rows))
		for _, r := range rows {
			if strings.Contains(strings.ToLower(asStr(r["title"])), keyword) {
				filtered = append(filtered, r)
			}
		}
		rows = filtered
	}

	options := rows
	if len(initValues) == 0 && !strings.EqualFold(c.QueryParam("isTree"), "false") {
		options = auth.TreeSelectFlat(auth.BuildTree(rows), "title")
	}
	return response.Success(c, map[string]interface{}{"options": options})
}

// RuleAdd 新增规则（POST /admin/auth.Rule/add）。
//
// 相比通用 CRUD，多了 PHP auth\Rule::add 的两件事：
//   - AdminRule::setComponentAttr：component 里的反斜杠换成斜杠（Go 没有模型属性器，写在控制器里）；
//   - 新增的是子节点时，给「已拥有其父级」的非超管分组补上这条节点，否则下级角色打不开新菜单。
//
// 补分组必须有自增 id，所以这里自己 INSERT 并取 LastInsertId，而不是走 ruleCRUD.Add。
func RuleAdd(c *xf.Context) error {
	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return response.Fail(c, err.Error())
	}
	if item == nil {
		return response.Fail(c, "empty body")
	}
	if v, ok := item["component"]; ok {
		item["component"] = normalizeComponent(cmsStr(v))
	}
	// PHP 的 preExcludeFields 把 create_time/update_time 从入参里剔掉，再由模型自动写时间戳。
	data := tableCols(db.T("admin_rule"), item, "create_time", "update_time")
	now := time.Now().Unix()
	if db.HasColumn(db.T("admin_rule"), "create_time") {
		data["create_time"] = now
	}
	if db.HasColumn(db.T("admin_rule"), "update_time") {
		data["update_time"] = now
	}
	newID, err := insertRowAndGetID(db.T("admin_rule"), data)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	appendGroupRule(adminGroupTable(), toI64(data["pid"]), newID)
	auth.InvalidateRules()
	return response.Success(c, nil)
}

// RuleEdit 编辑规则（GET 回显 / POST 保存）。
//
// POST 分支除 PHP AdminRule::setComponentAttr 外，还有那段注释成「满足意图并消除副作用」的成环防护：
// 新父级若是自己的儿子，就把父级提升为根。
func RuleEdit(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		return ruleCRUD.Edit(c)
	}
	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return response.Fail(c, err.Error())
	}
	if item == nil {
		return response.Fail(c, "empty body")
	}
	saveID := toI64(item["id"])
	if saveID == 0 {
		saveID = toI64(c.QueryParam("id"))
	}
	if saveID == 0 {
		return response.Fail(c, "record not found")
	}
	detachRuleCycleParent(db.T("admin_rule"), saveID, toI64(item["pid"]))
	if v, ok := item["component"]; ok {
		item["component"] = normalizeComponent(cmsStr(v))
	}
	updates := tableCols(db.T("admin_rule"), item, "update_time")
	if db.HasColumn(db.T("admin_rule"), "update_time") {
		updates["update_time"] = time.Now().Unix()
	}
	if _, err := dbx.XStmt(db.T("admin_rule")).Where(dbx.Eq("id", saveID)).Update(updates); err != nil {
		return response.Fail(c, err.Error())
	}
	auth.InvalidateRules()
	return response.Success(c, nil)
}

// RuleDel 删除规则：先做 PHP Rule::del 的子级元素检查，未一并删除的儿子会拦住整批删除。
func RuleDel(c *xf.Context) error {
	ids := queryIDs(c)
	bad, err := hasUndeletedRuleChild(db.T("admin_rule"), ids)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	if bad {
		return response.Fail(c, groupChildMsg)
	}
	auth.InvalidateRules()
	return ruleCRUD.Del(c)
}

// ---- auth.Group ----

var groupCRUD = crud.New(crud.Config{
	Table:        "admin_group",
	SearchFields: []string{"name"},
	OrderBy:      "id ASC",
	AfterQuery: func(c *xf.Context, rows []map[string]interface{}) error {
		for _, row := range rows {
			row["rules"] = adminGroupRulesForEdit(asStr(row["rules"]))
		}
		return nil
	},
})

// GroupIndex 分组树（GET /admin/auth.Group/index），额外返回当前管理员所属分组 id。
// GroupIndex 列表（GET /admin/auth.Group/index）；GroupSelect 远程下拉
// （/admin/auth.Group/select，PHP 是独立 select() 方法，前端 remoteSelect 指向它）。
func GroupIndex(c *xf.Context) error { return groupList(c, isTrueParam(c.QueryParam("select"))) }

func GroupSelect(c *xf.Context) error { return groupList(c, true) }

func groupList(c *xf.Context, isSelect bool) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}

	initValues := ajaxMultiParam(c, "initValue")
	initKey := c.QueryParam("initKey")
	if initKey != "id" && initKey != "name" {
		initKey = "id"
	}
	// PHP 的 assembleTree = isTree && !initValue：有初始值时不组树，直接把选中那几行摊平回显，
	// 否则父级下面的分组只存在于 children 里，remoteSelect 找不到 option，「上级分组」就显示裸 id。
	assembleTree := !strings.EqualFold(c.QueryParam("isTree"), "false") && len(initValues) == 0

	stmt := dbx.XStmt(db.T("admin_group"))
	if isSelect {
		stmt = stmt.Where(dbx.Eq("status", "1"))
	}
	for _, word := range strings.Fields(ajaxQuickSearch(c)) {
		stmt = stmt.Where(dbx.Op("name", "LIKE", "%"+word+"%"))
	}
	if len(initValues) > 0 {
		stmt = stmt.Where(dbx.In(initKey, idsToArgs(initValues)...))
	}

	// PHP auth\Group::getGroups 的数据范围：非超管只看得到「自己所属的分组」+ 「管得住的分组」
	//（权限是自己子集且自己另有额外权限）。absoluteAuth=1（编辑管理员里选「上级分组」的下拉）
	// 时不并入自己的分组——同级权限相同不算上级，不该出现在上级候选里。
	// 两者皆无时不做查询（空列表），与 PHP 的 id in ([]) 一致。
	hasVisibleScope := true
	if !admin.Super {
		ids := auth.AllAuthGroups(admin.ID, auth.GroupAuthMethod)
		if !isTrueParam(c.QueryParam("absoluteAuth")) {
			ids = append(ids, auth.GroupIDs(admin.ID)...)
		}
		if len(ids) == 0 {
			hasVisibleScope = false
		} else {
			args := make([]interface{}, 0, len(ids))
			for _, id := range ids {
				args = append(args, id)
			}
			stmt = stmt.Where(dbx.In("id", args...))
		}
	}

	var rows []map[string]interface{}
	if hasVisibleScope {
		if err := stmt.Asc("id").List(&rows); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	for _, r := range rows {
		normalizeRow(r)
		r["rules"] = adminGroupRulesText(asStr(r["rules"]))
	}

	if isSelect {
		options := rows
		if assembleTree {
			// 下拉是纯文本 option，层级靠 name 里的 ├/└/│ 缩进表达（ba\Tree::getTreeArray）。
			options = auth.TreeSelectFlat(auth.BuildTree(rows), "name")
		}
		return response.Success(c, map[string]interface{}{"options": options})
	}

	list := rows
	if assembleTree {
		list = auth.BuildTree(rows)
	}
	return response.Success(c, map[string]interface{}{
		"list":   list,
		"total":  len(rows),
		"group":  auth.GroupIDs(admin.ID),
		"remark": routeRemark("auth/group"),
	})
}

// GroupAdd 新增分组（rules 兼容数组与逗号串）。
func GroupAdd(c *xf.Context) error {
	return withBodyMap(c, func(item map[string]interface{}) error {
		if err := handleGroupRules(c, item); err != nil {
			return err
		}
		item["create_time"] = time.Now().Unix()
		item["update_time"] = time.Now().Unix()
		if err := dbx.XStmt(db.T("admin_group")).Insert(item); err != nil {
			return err
		}
		auth.InvalidateRules()
		return response.Success(c, nil)
	})
}

// GroupEdit 编辑分组。
// PHP 在 edit() 开头（POST 之前）就 checkAuth：非超管只能操作「管得住」的分组。
func GroupEdit(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	if strings.EqualFold(c.Method(), "GET") {
		if id := toI64(c.QueryParam("id")); id != 0 && !groupOperable(admin, id) {
			return response.Fail(c, groupOperateMsg)
		}
		return groupCRUD.Edit(c)
	}

	return withBodyMap(c, func(item map[string]interface{}) error {
		id := toI64(item["id"])
		if id == 0 {
			return fmt.Errorf("id required")
		}
		if !groupOperable(admin, id) {
			return errors.New(groupOperateMsg)
		}
		// 自己所在的管理组不能改——改它等于给自己换权限。
		if inList64(auth.GroupIDs(admin.ID), id) {
			return errors.New(groupSelfEditMsg)
		}
		if err := handleGroupRules(c, item); err != nil {
			return err
		}
		delete(item, "id")
		delete(item, "children")
		item["update_time"] = time.Now().Unix()
		if _, err := dbx.XStmt(db.T("admin_group")).Where(dbx.Eq("id", id)).Update(item); err != nil {
			return err
		}
		auth.InvalidateRules()
		return response.Success(c, nil)
	})
}

// GroupDel 删除分组，并清理管理员-分组关联。
// 复刻 PHP auth\Group::del 的三道闸：先 checkAuth，再要求子分组一起删，最后跳过自己所在的分组。
func GroupDel(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	ids := queryIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "id required")
	}
	// PHP 只对「表里确实存在」的行做 checkAuth，这里同样先取一次现存 id。
	var existRows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_group")).Cols("id").Where(dbx.In("id", ids...)).List(&existRows); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range existRows {
		normalizeRow(r)
		if !groupOperable(admin, toI64(r["id"])) {
			return response.Fail(c, groupOperateMsg)
		}
	}

	// 子分组没一起删就先报错（PHP：请首先删除子元素，或使用批量删除！）。
	var subRows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_group")).Cols("id").Where(dbx.In("pid", ids...)).List(&subRows); err == nil {
		for _, r := range subRows {
			normalizeRow(r)
			if sub := toI64(r["id"]); sub != 0 && !inIDs(ids, sub) {
				return response.Fail(c, groupChildMsg)
			}
		}
	}

	// 自己所在的分组静默跳过（PHP 就是这么写的），一条都没删成时报「未删除任何行」。
	// 删除集合取自现存行：传了表里没有的 id 时不冒充「删除成功」。
	own := auth.GroupIDs(admin.ID)
	del := make([]interface{}, 0, len(existRows))
	for _, r := range existRows {
		if id := toI64(r["id"]); id != 0 && !inList64(own, id) {
			del = append(del, id)
		}
	}
	if len(del) == 0 {
		return response.Fail(c, groupNoRowsDel)
	}
	if err := dbx.XStmt(db.T("admin_group")).Where(dbx.In("id", del...)).Delete(&groupBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	_ = dbx.XStmt(db.T("admin_group_access")).Where(dbx.In("group_id", del...)).Delete(&groupBean{})
	auth.InvalidateRules()
	return response.Success(c, nil)
}

// 分组数据权限的提示文案，取自 PHP app/admin/lang/zh-cn/auth/group.php 与 zh-cn.php。
// Go 侧没有后台 i18n，与 handleGroupRules 的做法一致：直接内置中文。
const (
	groupOperateMsg  = "您需要拥有该分组的所有权限且还有额外权限时，才可以操作该分组~"
	groupSelfEditMsg = "不能修改自己所在的管理组！"
	groupChildMsg    = "请首先删除子元素，或使用批量删除！"
	groupNoRowsDel   = "未删除任何行"
)

// groupOperable 复刻 PHP auth\Group::checkAuth——超管不受限，其余要命中 allAuthAndOthers 口径的分组。
func groupOperable(admin *auth.CurrentAdmin, id int64) bool {
	if admin.Super {
		return true
	}
	return inList64(auth.AllAuthGroups(admin.ID, auth.GroupAuthMethod), id)
}

func inList64(list []int64, id int64) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func inIDs(list []interface{}, id int64) bool {
	for _, x := range list {
		if toI64(x) == id {
			return true
		}
	}
	return false
}

// ---- auth.Admin ----

var adminCRUD = crud.New(crud.Config{
	Table:        "admin",
	SearchFields: []string{"username", "nickname", "email", "mobile"},
	HiddenFields: []string{"password", "salt"},
	OrderBy:      "id DESC",
})

// AdminIndex 管理员列表（GET /admin/auth.Admin/index），补齐 group_arr / group_name_arr。
func AdminIndex(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	page := atoiDef(c.QueryParam("page"), 1)
	limit := atoiDef(c.QueryParam("limit"), 10)
	keyword := c.QueryParam("quickSearch")
	if keyword == "" {
		keyword = c.QueryParam("keyword")
	}

	stmt := dbx.XStmt(db.T("admin"))
	if keyword != "" {
		// PHP 的 quickSearchField = ['username','nickname']（auth/Admin.php:25），不含 email/mobile。
		stmt = stmt.Where(dbx.Or(
			dbx.Op("username", "LIKE", "%"+keyword+"%"),
			dbx.Op("nickname", "LIKE", "%"+keyword+"%"),
		))
	}
	// 列头筛选与排序（PHP 的 queryBuilder 会把 search[]/order 一并拼进去）。
	for _, cond := range crud.BuildSearchConds(crud.ParseSearch(c)) {
		stmt = stmt.Where(cond)
	}
	// 数据权限（PHP 把它注入在 queryBuilder 的 where 里）：超管不加限制。
	if scope := auth.DataLimitAdminIDs(admin, auth.GroupAuthMethod); scope != nil {
		args := make([]interface{}, 0, len(scope))
		for _, id := range scope {
			args = append(args, id)
		}
		stmt = stmt.Where(dbx.In("id", args...))
	}
	total, err := stmt.Count(&adminBean{})
	if err != nil {
		return response.Fail(c, err.Error())
	}
	var rows []map[string]interface{}
	applyCmsOrder(stmt, c.QueryParam("order"), "id DESC")
	if err := stmt.Limit(limit, (page-1)*limit).List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		normalizeRow(r)
		delete(r, "password")
		delete(r, "salt")
		delete(r, "login_failure")
		r["avatar"] = defaultAvatar(r["avatar"])
	}
	attachAdminGroups(rows)
	return response.Page(c, rows, total)
}

// 管理员数据权限的提示文案，取自 PHP app/admin/lang/zh-cn.php（Go 侧没有后台 i18n，直接内置中文）。
// 'No rows were deleted' 与 auth.Group::del 用的是同一条，那里叫 groupNoRowsDel。
const (
	adminNoPermMsg = "没有权限操作！"
	adminNoRowsDel = "未删除任何行"
)

// canSeeAdmin 判断某个管理员在当前管理员的数据范围内。
// 范围口径来自 PHP auth/Admin.php:27-28 的 $dataLimit='allAuthAndOthers' + $dataLimitField='id'
// 经 Backend::getDataLimitAdminIds() 算出的集合；PHP 在 edit 里是取到行后逐行 in_array，这里一致。
func canSeeAdmin(admin *auth.CurrentAdmin, id int64) bool {
	ids := auth.DataLimitAdminIDs(admin, auth.GroupAuthMethod)
	return ids == nil || inList64(ids, id)
}

// AdminEdit：GET 回显（带 group_arr）/ POST 保存（同步分组）。
func AdminEdit(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	if strings.EqualFold(c.Method(), "GET") {
		id := toI64(c.QueryParam("id"))
		if id == 0 {
			return response.Fail(c, "id required")
		}
		var rows []map[string]interface{}
		if err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", id)).Limit(1).List(&rows); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			return response.Fail(c, "record not found")
		}
		// PHP auth\Admin::edit：取到行后比对数据范围，越权直接报错。
		if !canSeeAdmin(admin, id) {
			return response.Fail(c, adminNoPermMsg)
		}
		row := rows[0]
		normalizeRow(row)
		delete(row, "password")
		delete(row, "salt")
		delete(row, "login_failure")
		row["avatar"] = defaultAvatar(row["avatar"])
		attachAdminGroups([]map[string]interface{}{row})
		return response.Success(c, map[string]interface{}{"row": row})
	}

	return withBodyMap(c, func(item map[string]interface{}) error {
		id := toI64(item["id"])
		if id == 0 {
			return fmt.Errorf("id required")
		}
		if !canSeeAdmin(admin, id) {
			return errors.New(adminNoPermMsg)
		}
		groupArr := extractGroupArr(item)
		delete(item, "id")
		delete(item, "group_arr")
		delete(item, "group_name_arr")
		delete(item, "children")

		if _, ok := item["avatar"]; ok {
			item["avatar"] = clearDefaultAvatar(item["avatar"])
		}

		// 密码为空表示不修改；有值则重置哈希（v2.2.2 起 password_hash/bcrypt，salt 废弃）。
		if pwd, _ := item["password"].(string); pwd == "" {
			delete(item, "password")
			delete(item, "salt")
		} else {
			hash, err := auth.HashPassword(pwd)
			if err != nil {
				return err
			}
			item["password"] = hash
			delete(item, "salt")
		}
		item["update_time"] = time.Now().Unix()
		if _, err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", id)).Update(item); err != nil {
			return err
		}
		if groupArr != nil {
			if err := replaceAdminGroups(id, groupArr); err != nil {
				return err
			}
		}
		auth.InvalidateRulesOf(id)
		return response.Success(c, nil)
	})
}

// AdminAdd 新增管理员：生成盐值 + 哈希，并写入 bd_admin_group_access。
func AdminAdd(c *xf.Context) error {
	return withBodyMap(c, func(item map[string]interface{}) error {
		username, _ := item["username"].(string)
		password, _ := item["password"].(string)
		if username == "" {
			return fmt.Errorf("username required")
		}
		if password == "" {
			return fmt.Errorf("password required")
		}
		groupArr := extractGroupArr(item)
		delete(item, "id")
		delete(item, "group_arr")
		delete(item, "group_name_arr")
		delete(item, "children")

		if _, ok := item["avatar"]; ok {
			item["avatar"] = clearDefaultAvatar(item["avatar"])
		}

		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		item["password"] = hash
		now := time.Now().Unix()
		if db.HasColumn(db.T("admin"), "create_time") {
			item["create_time"] = now
		}
		if db.HasColumn(db.T("admin"), "update_time") {
			item["update_time"] = now
		}
		if err := dbx.XStmt(db.T("admin")).Insert(item); err != nil {
			return err
		}

		var rows []map[string]interface{}
		if err := dbx.XStmt(db.T("admin")).Cols("id").Where(dbx.Eq("username", username)).Desc("id").Limit(1).List(&rows); err != nil {
			return err
		}
		if len(rows) == 1 {
			newID := toI64(rows[0]["id"])
			if err := replaceAdminGroups(newID, groupArr); err != nil {
				return err
			}
			auth.InvalidateRulesOf(newID)
		}
		return response.Success(c, nil)
	})
}

// AdminDel 删除管理员并清理分组关联。
//
// PHP auth\Admin::del 有两道闸：where 里的数据权限（拿不到的行根本选不出来），
// 和循环里的 `if ($v->id != $this->auth->id)`——自己不在可删集合内。
// 两道都拦掉时 count 为 0，报「未删除任何行」，而不是假装成功。
func AdminDel(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	ids := queryIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "id required")
	}
	scope := auth.DataLimitAdminIDs(admin, auth.GroupAuthMethod) // nil：超管，不加数据限制
	target := make([]interface{}, 0, len(ids))
	for _, raw := range ids {
		id := toI64(raw)
		if id == admin.ID {
			continue
		}
		if scope != nil && !inList64(scope, id) {
			continue
		}
		target = append(target, id)
	}
	if len(target) == 0 {
		return response.Fail(c, adminNoRowsDel)
	}
	if err := dbx.XStmt(db.T("admin")).Where(dbx.In("id", target...)).Delete(&adminBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	_ = dbx.XStmt(db.T("admin_group_access")).Where(dbx.In("uid", target...)).Delete(&adminBean{})
	_ = auth.DeleteTokensOf(target)
	for _, id := range target {
		auth.InvalidateRulesOf(toI64(id))
	}
	return response.Success(c, nil)
}

// ---- 内部辅助 ----

type adminBean struct{}
type groupBean struct{}

func withBodyMap(c *xf.Context, fn func(map[string]interface{}) error) error {
	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return response.Fail(c, err.Error())
	}
	if item == nil {
		return response.Fail(c, "empty body")
	}
	if err := fn(item); err != nil {
		return response.Fail(c, err.Error())
	}
	return nil
}

// adminGroupRulesForEdit 复刻 PHP auth\Group::edit 的回显：逗号串拆成 id 数组，并剔除
// 选中规则的父级 id（父级勾选状态由子级决定）。'*' 原样返回，前端据此全选顶层节点。
// 必须返回数组：把逗号串直接交给 el-tree 的 default-checked-keys，权限树整段渲染不出来。
func adminGroupRulesForEdit(rules string) []string {
	rules = strings.Trim(strings.TrimSpace(rules), ",")
	if rules == "" {
		return []string{}
	}
	ids := strings.Split(rules, ",")
	if rules == "*" {
		return []string{"*"}
	}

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

	var rows []map[string]interface{}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(idArgs)), ",")
	if err := queryRows(&rows, "SELECT DISTINCT pid FROM "+db.T("admin_rule")+" WHERE id IN ("+ph+")", idArgs...); err == nil {
		for _, r := range rows {
			delete(keep, asStr(r["pid"]))
		}
	}

	out := make([]string, 0, len(keep))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && keep[id] {
			out = append(out, id)
		}
	}
	return out
}

// adminGroupRulesText 复刻 PHP getGroups 的列表显示：rules 换成「首个权限名等 N 项」，
// '*' 与空分别显示「超级管理员」「无权限」。首个 id 已从规则表删除时标题为空，
// 只剩「等 N 项」——PHP 的 value('title') 返回 null 正是这个结果。
// 只用于列表；编辑回显走 adminGroupRulesForEdit，两者形态不同、不能互换。
func adminGroupRulesText(rules string) string {
	rules = strings.Trim(strings.TrimSpace(rules), ",")
	if rules == "" {
		return "无权限"
	}
	if rules == "*" {
		return "超级管理员"
	}
	ids := strings.Split(rules, ",")
	title := ""
	var rows []map[string]interface{}
	if err := queryRows(&rows, "SELECT title FROM "+db.T("admin_rule")+" WHERE id = ? LIMIT 1", strings.TrimSpace(ids[0])); err == nil && len(rows) == 1 {
		if t, ok := rows[0]["title"].(string); ok {
			title = t
		}
	}
	if len(ids) == 1 {
		return title
	}
	return title + "等 " + fmt.Sprint(len(ids)) + " 项"
}

// handleGroupRules 复刻 PHP auth\Group::handleRules——分组权限入库前的三道校验：
//  1. 丢弃规则表里已不存在的 id（否则可以提交「未来的权限号」等着生效）；
//  2. 勾满全部规则且自己是超管 → 写成 '*'；
//  3. 非超管：不能建出与自己权限完全相同的分组，也不能分配自己不拥有的节点。
//
// 少了这三道，任何有 auth.Group/add 权限的管理员都能把自己并不拥有的规则配进分组（越权）。
// rules 缺省、为空或只有一个 '*' 时与 PHP 一样不写这一列（unset），保留库里原值。
func handleGroupRules(c *xf.Context, item map[string]interface{}) error {
	delete(item, "children")
	v, ok := item["rules"]
	if !ok {
		return nil
	}
	ids := ruleIDList(v)
	if len(ids) == 0 || (len(ids) == 1 && ids[0] == "*") {
		delete(item, "rules")
		return nil
	}
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return fmt.Errorf("not logged in")
	}

	all, err := allRuleIDs()
	if err != nil {
		return err
	}
	checked := make([]string, 0, len(ids))
	for _, id := range ids {
		if all[id] && !inList(checked, id) {
			checked = append(checked, id)
		}
	}

	// PHP 只判断「是否覆盖全部规则」；输入全是失效 id 时 checked 为空，那样会把 '*' 写进库，
	// 这里多加一个非空判断，比 PHP 严一档。
	if len(checked) > 0 && len(checked) == len(all) && admin.Super {
		item["rules"] = "*"
		return nil
	}

	owned := ruleIDList(strings.Join(auth.RuleIDs(admin.ID), ","))
	if len(diffIDs(owned, checked)) == 0 {
		return fmt.Errorf("角色组拥有您的全部权限，请联系上级管理员添加或无需添加！")
	}
	if !admin.Super && len(diffIDs(checked, owned)) > 0 {
		return fmt.Errorf("分组权限节点超出可分配范围，请刷新重试~")
	}
	item["rules"] = strings.Join(checked, ",")
	return nil
}

// ruleIDList 把提交的 rules（数组或逗号串）拆成规范化的 id 列表，'*' 原样保留。
func ruleIDList(v interface{}) []string {
	var raw []string
	switch x := v.(type) {
	case []interface{}:
		for _, i := range x {
			raw = append(raw, asStr(i))
		}
	case string:
		raw = strings.Split(x, ",")
	}
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if s == "*" {
			out = append(out, s)
			continue
		}
		if n := toI64(s); n != 0 {
			out = append(out, fmt.Sprint(n))
		}
	}
	return out
}

func allRuleIDs() (map[string]bool, error) {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_rule")).Cols("id").List(&rows); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		normalizeRow(r)
		if n := toI64(r["id"]); n != 0 {
			out[fmt.Sprint(n)] = true
		}
	}
	return out, nil
}

// diffIDs 返回 a 中不在 b 里的元素（对应 PHP 的 array_diff）。
func diffIDs(a, b []string) []string {
	var out []string
	for _, s := range a {
		if !inList(b, s) {
			out = append(out, s)
		}
	}
	return out
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func extractGroupArr(item map[string]interface{}) []int64 {
	v, ok := item["group_arr"]
	if !ok || v == nil {
		return nil
	}
	var out []int64
	switch arr := v.(type) {
	case []interface{}:
		for _, x := range arr {
			if n := toI64(x); n != 0 {
				out = append(out, n)
			}
		}
	case []int64:
		out = append(out, arr...)
	}
	return out
}

func replaceAdminGroups(uid int64, groupIDs []int64) error {
	if err := dbx.XStmt(db.T("admin_group_access")).Where(dbx.Eq("uid", uid)).Delete(&adminBean{}); err != nil {
		return err
	}
	for _, gid := range groupIDs {
		if err := dbx.XStmt(db.T("admin_group_access")).Insert(map[string]interface{}{"uid": uid, "group_id": gid}); err != nil {
			return err
		}
	}
	return nil
}

// attachAdminGroups 为管理员行补 group_arr / group_name_arr（一次批量查询，避免 N+1）。
func attachAdminGroups(rows []map[string]interface{}) {
	if len(rows) == 0 {
		return
	}
	ids := make([]interface{}, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, toI64(r["id"]))
	}
	var access []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_group_access")).Where(dbx.In("uid", ids...)).List(&access); err != nil {
		return
	}
	uidGroups := map[int64][]int64{}
	gidSet := map[int64]bool{}
	for _, a := range access {
		uid := toI64(a["uid"])
		gid := toI64(a["group_id"])
		uidGroups[uid] = append(uidGroups[uid], gid)
		gidSet[gid] = true
	}

	nameByID := map[int64]string{}
	if len(gidSet) > 0 {
		gidVals := make([]interface{}, 0, len(gidSet))
		for gid := range gidSet {
			gidVals = append(gidVals, gid)
		}
		var groups []map[string]interface{}
		if err := dbx.XStmt(db.T("admin_group")).Cols("id", "name").Where(dbx.In("id", gidVals...)).List(&groups); err == nil {
			for _, g := range groups {
				normalizeRow(g)
				nameByID[toI64(g["id"])] = asStr(g["name"])
			}
		}
	}

	for _, r := range rows {
		uid := toI64(r["id"])
		gids := uidGroups[uid]
		if gids == nil {
			gids = []int64{}
		}
		names := make([]string, 0, len(gids))
		for _, gid := range gids {
			if n, ok := nameByID[gid]; ok {
				names = append(names, n)
			}
		}
		r["group_arr"] = gids
		r["group_name_arr"] = names
	}
}

func queryIDs(c *xf.Context) []interface{} {
	q := c.QueryParams()
	var out []interface{}
	for _, k := range []string{"ids[]", "ids"} {
		for _, v := range q[k] {
			for _, seg := range strings.Split(v, ",") {
				if seg = strings.TrimSpace(seg); seg != "" {
					out = append(out, toI64(seg))
				}
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	// 兼容 JSON body：BuildAdmin 的批量操作常把 {id} / {ids:[...]} 放在 POST body。
	var f struct {
		Id  interface{}   `json:"id"`
		Ids []interface{} `json:"ids"`
	}
	if _, err := c.ReadJSON(&f); err == nil {
		for _, v := range f.Ids {
			out = append(out, toI64(v))
		}
		if len(out) == 0 && f.Id != nil {
			out = append(out, toI64(f.Id))
		}
	}
	return out
}

func toI64(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case json.Number:
		// x-fiber 的 ReadJSON 使用 UseNumber()，数字默认是 json.Number。
		// 必须显式按十进制解析：json.Number.Int64() 用的是 base 0，"044" 会被读成八进制的 36。
		if n, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
			return n
		}
		if f, err := x.Float64(); err == nil {
			return int64(f)
		}
	case string:
		x = strings.TrimSpace(x)
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func atoiDef(s string, def int) int {
	var n int
	if _, err := fmt.Sscan(strings.TrimSpace(s), &n); err != nil || n <= 0 {
		return def
	}
	return n
}

func asStr(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprintf("%v", v)
}

func normalizeRow(row map[string]interface{}) {
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
}

// RuleSortable 规则拖拽排序（POST /admin/auth.Rule/sortable），复用通用 weigh 增量重排。
func RuleSortable(c *xf.Context) error { return ruleCRUD.Sortable(c) }
