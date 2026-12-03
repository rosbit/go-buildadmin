// 会员管理（user.User 控制器，/admin/user.User/index|add|edit|del）。
//
// 对应 PHP app/admin/controller/user/User.php + app/admin/model/User.php：
//   - 列表 withJoin(['userGroup'])：行内嵌套 userGroup{id,name}（前端列 prop 即 userGroup.name）；
//   - 列表/详情不输出 salt，password 置空（PHP withoutField('password,salt') + edit 里的 $row->password=”;
//   - 密码 v2.2.2 起为 bcrypt（PHP hash_password）：新增直接写 auth.HashUserPassword 的结果，
//     编辑非空走 auth.ResetUserPassword（PHP resetPassword），均不再写 salt（PHP 清成 ”，
//     Go 侧 CheckUserPassword 对旧 md5+salt 走双轨兼容，等价）；
//   - status 取值 'enable'/'disable'（v2.3.9 的 ba_user.status）；
//   - money 库里存「分」，对外输出「元」字符串（PHP getMoneyAttr bcdiv / setMoneyAttr bcmul）；
//   - 空头像读出默认头像路径、提交默认头像存空串（PHP getAvatarAttr/setAvatarAttr，
//     full_url 的 domain=false 分支原样返回相对路径）；
//   - select=1 返回 nickname_text（PHP select()：username(ID:id)）；
//   - 列表响应带 remark（PHP get_route_remark），与通用 CRUD Index 同一取法。
//
// 与 go-yeast-admin 移植版的差别：删除了官网业务的 level/member_group 关联；
// UserDel 额外清理该会员的 token（PHP 不清，属安全兜底，见 DeleteUserTokens）。
package admin

import (
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// memberBean 仅满足 dbx.Delete 的 bean 形参（表名已由 XStmt 指定）。
type memberBean struct{}

// userHiddenColumns 对齐 PHP withoutField('password,salt') + preExcludeFields。
var userHiddenColumns = map[string]bool{
	"password": true,
	"salt":     true,
}

// UserIndex 会员列表（GET /admin/user.User/index，含 select=1 远程下拉模式）。
func UserIndex(c *xf.Context) error {
	page := atoiDef(c.QueryParam("page"), 1)
	limit := atoiDef(c.QueryParam("limit"), 10)

	where := []string{"1=1"}
	args := []interface{}{}

	// PHP quickSearchField = ['username','nickname','id']。
	if kw := strings.TrimSpace(c.QueryParam("quickSearch")); kw != "" {
		like := "%" + likeEsc(kw) + "%"
		where = append(where, "(u.username LIKE ? OR u.nickname LIKE ? OR u.id LIKE ?)")
		args = append(args, like, like, like)
	}
	conds, condArgs := userSearchConds(c)
	where = append(where, conds...)
	args = append(args, condArgs...)

	// PHP withJoin(['userGroup'])，join 类型 LEFT（withJoinType 默认）。
	from := ` FROM ` + db.T("user") + ` u
		LEFT JOIN ` + db.T("user_group") + ` g ON u.group_id = g.id
		WHERE `

	whereSQL := strings.Join(where, " AND ")
	var countRows []map[string]interface{}
	if err := queryRows(&countRows, "SELECT COUNT(*) AS c"+from+whereSQL, args...); err != nil {
		return response.Fail(c, err.Error())
	}
	total := int64(0)
	if len(countRows) > 0 {
		total = toI64(countRows[0]["c"])
	}

	order := "u.id DESC"
	if o := strings.TrimSpace(c.QueryParam("order")); o != "" {
		if col, desc, ok := userOrder(o); ok {
			if desc {
				order = col + " DESC"
			} else {
				order = col + " ASC"
			}
		}
	}

	sql := "SELECT u.*, g.id AS _g_id, g.name AS _g_name" + from + whereSQL +
		" ORDER BY " + order + " LIMIT ? OFFSET ?"
	listArgs := append(append([]interface{}{}, args...), limit, (page-1)*limit)

	rows := []map[string]interface{}{}
	if err := queryRows(&rows, sql, listArgs...); err != nil {
		return response.Fail(c, err.Error())
	}
	// PHP index 里 select=1 走 select() 分支后直接响应（success 抛异常），同样是 list/total/remark。
	isSelect := truthyParam(c.QueryParam("select"))
	for _, r := range rows {
		crud.NormalizeRow(r)
		shapeUserRow(r, isSelect)
	}
	return response.PageRemark(c, rows, total, authRemark(c))
}

// UserAdd 新增会员（POST /admin/user.User/add）。
// PHP 是「先插行、后 resetPassword」两步；Go 侧密码哈希在插入前算好，语义等价。
func UserAdd(c *xf.Context) error {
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

	username := strings.TrimSpace(cmsStr(item["username"]))
	if !auth.ValidUsername(username) {
		return response.Fail(c, "Please input correct username")
	}
	password := cmsStr(item["password"])
	if password == "" {
		return response.Fail(c, "Please input password")
	}
	if !auth.ValidUserPassword(password) {
		return response.Fail(c, "Please input correct password")
	}
	if userFieldUsed("username", username, 0) {
		return response.Fail(c, "username already exists")
	}
	email := strings.TrimSpace(cmsStr(item["email"]))
	if email != "" && userFieldUsed("email", email, 0) {
		return response.Fail(c, "email already exists")
	}
	mobile := strings.TrimSpace(cmsStr(item["mobile"]))
	if mobile != "" && userFieldUsed("mobile", mobile, 0) {
		return response.Fail(c, "mobile already exists")
	}
	groupID := toI64(item["group_id"])
	if groupID == 0 {
		return response.Fail(c, "Please select field group")
	}

	nickname := strings.TrimSpace(cmsStr(item["nickname"]))
	if nickname == "" {
		nickname = username
	}
	hash, err := auth.HashUserPassword(password)
	if err != nil {
		return response.Fail(c, err.Error())
	}
	now := time.Now().Unix()
	data := map[string]interface{}{
		"group_id":      groupID,
		"username":      username,
		"nickname":      nickname,
		"email":         email,
		"mobile":        mobile,
		"avatar":        clearDefaultAvatar(cmsStr(item["avatar"])),
		"gender":        toI64(item["gender"]),
		"motto":         cmsStr(item["motto"]),
		"password":      hash,
		"status":        defaultIfEmpty(cmsStr(item["status"]), "enable"),
		"money":         toI64(0), // 余额只能通过 user.MoneyLog 流水变更
		"score":         toI64(0),
		"login_failure": 0,
		"join_time":     now,
		"create_time":   now,
		"update_time":   now,
	}
	if bd := strings.TrimSpace(cmsStr(item["birthday"])); bd != "" {
		data["birthday"] = bd
	}
	if err := dbx.XStmt(db.T("user")).Insert(data); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Added successfully", nil)
}

// UserEdit 编辑回显与保存（GET/POST /admin/user.User/edit）。
// PHP：POST 且 password 非空时先 resetPassword，再走通用 edit（password/salt 在 preExcludeFields 里）。
// GET 回显是 plain 行（find，不 withJoin），password 输出空串、salt 删除。
func UserEdit(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		id := toI64(c.QueryParam("id"))
		if id == 0 {
			return response.Fail(c, "Record not found")
		}
		var rows []map[string]interface{}
		if err := queryRows(&rows, "SELECT * FROM "+db.T("user")+" WHERE id=? LIMIT 1", id); err != nil {
			return response.Fail(c, err.Error())
		}
		if len(rows) == 0 {
			return response.Fail(c, "Record not found")
		}
		row := rows[0]
		crud.NormalizeRow(row)
		delete(row, "salt")
		row["password"] = ""
		row["money"] = auth.CentsToYuan(toI64(row["money"]))
		row["avatar"] = defaultAvatar(row["avatar"])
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

	// PHP preExcludeFields：last_login_time/login_failure/password/salt 不接受表单直写；
	// money/score 经模型属性器（元↔分）换算，单独处理。
	updates := tableCols(db.T("user"), item,
		"last_login_time", "login_failure", "password", "salt", "money", "score", "create_time")
	if v, ok := updates["avatar"]; ok {
		updates["avatar"] = clearDefaultAvatar(v)
	}
	if bd, ok := updates["birthday"]; ok && strings.TrimSpace(cmsStr(bd)) == "" {
		updates["birthday"] = nil
	}
	if v, ok := updates["username"]; ok {
		un := strings.TrimSpace(cmsStr(v))
		if !auth.ValidUsername(un) {
			return response.Fail(c, "Please input correct username")
		}
		if userFieldUsed("username", un, saveID) {
			return response.Fail(c, "username already exists")
		}
		updates["username"] = un
	}
	if v, ok := updates["email"]; ok {
		em := strings.TrimSpace(cmsStr(v))
		if em != "" && userFieldUsed("email", em, saveID) {
			return response.Fail(c, "email already exists")
		}
		updates["email"] = em
	}
	if v, ok := updates["mobile"]; ok {
		mob := strings.TrimSpace(cmsStr(v))
		if mob != "" && userFieldUsed("mobile", mob, saveID) {
			return response.Fail(c, "mobile already exists")
		}
		updates["mobile"] = mob
	}
	if v, ok := updates["status"]; ok {
		updates["status"] = defaultIfEmpty(cmsStr(v), "enable")
	}
	// 表单回带的 money/score 原样写回（与 PHP 一致：money「元」→「分」），避免编辑其他字段时丢精度。
	if v, ok := item["money"]; ok {
		updates["money"] = auth.YuanToCents(v)
	}
	if v, ok := item["score"]; ok {
		updates["score"] = toI64(v)
	}

	// 密码非空才重置（PHP edit POST 开头先 resetPassword）。
	if pwd := cmsStr(item["password"]); pwd != "" {
		if !auth.ValidUserPassword(pwd) {
			return response.Fail(c, "Please input correct password")
		}
		if err := auth.ResetUserPassword(saveID, pwd); err != nil {
			return response.Fail(c, err.Error())
		}
	}
	updates["update_time"] = time.Now().Unix()

	if len(updates) == 1 { // 只有 update_time，等同 PHP 的 No rows updated 前置
		return response.SuccessMsg(c, "Update successful", nil)
	}
	if _, err := dbx.XStmt(db.T("user")).Where(dbx.Eq("id", saveID)).Update(updates); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Update successful", nil)
}

// UserDel 删除会员。PHP 用通用 trait del、不清 token；Go 侧顺手清掉该会员的
// 全部会员 token（type 限定 user/user-refresh，不误伤同 id 管理员）。
func UserDel(c *xf.Context) error {
	ids := queryIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "Parameter %s can not be empty")
	}
	if err := dbx.XStmt(db.T("user")).Where(dbx.In("id", ids...)).Delete(&memberBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	_ = auth.DeleteUserTokens(ids)
	return response.SuccessMsg(c, "Deleted successfully", nil)
}

// shapeUserRow 把列表查询的别名列折叠成前端需要的形态（编辑回显不走这里）。
func shapeUserRow(r map[string]interface{}, isSelect bool) {
	for k := range userHiddenColumns {
		delete(r, k)
	}
	// 余额：分 → 元（PHP getMoneyAttr）。
	r["money"] = auth.CentsToYuan(toI64(r["money"]))
	// 头像：空值读出默认头像路径（PHP getAvatarAttr，domain=false 原样返回相对路径）。
	r["avatar"] = defaultAvatar(r["avatar"])

	if gid := toI64(r["_g_id"]); gid > 0 {
		r["userGroup"] = map[string]interface{}{"id": gid, "name": cmsStr(r["_g_name"])}
	} else {
		r["userGroup"] = nil
	}
	delete(r, "_g_id")
	delete(r, "_g_name")

	if isSelect {
		// PHP select()：nickname_text = username(ID:id)。
		r["nickname_text"] = cmsStr(r["username"]) + "(ID:" + cmsStr(r["id"]) + ")"
	}
}

// userSearchConds 把前端搜索条件映射到 ba_user 关联查询（列名带 u./g. 前缀）。
func userSearchConds(c *xf.Context) ([]string, []interface{}) {
	var where []string
	var args []interface{}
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
			col = "u.id"
		case "username":
			col = "u.username"
		case "nickname":
			col = "u.nickname"
		case "email":
			col = "u.email"
		case "mobile":
			col = "u.mobile"
		case "gender":
			col = "u.gender"
		case "status":
			col = "u.status"
		case "group_id":
			col = "u.group_id"
		case "userGroup.name", "group.name":
			col = "g.name"
		case "birthday":
			col = "u.birthday"
		case "join_time":
			col = "u.join_time"
		case "last_login_time":
			col = "u.last_login_time"
		case "last_login_ip":
			col = "u.last_login_ip"
		case "create_time", "update_time":
			col = "u." + field
		default:
			continue
		}

		switch op {
		case "EQ", "=", "":
			where = append(where, col+" = ?")
			args = append(args, userSearchValue(field, val))
		case "NEQ", "!=", "<>":
			where = append(where, col+" <> ?")
			args = append(args, userSearchValue(field, val))
		case "LIKE":
			where = append(where, col+" LIKE ?")
			args = append(args, "%"+likeEsc(val)+"%")
		case "NOT LIKE":
			where = append(where, col+" NOT LIKE ?")
			args = append(args, "%"+likeEsc(val)+"%")
		case ">", ">=", "<", "<=":
			where = append(where, col+" "+op+" ?")
			args = append(args, userSearchValue(field, val))
		case "RANGE", "NOT RANGE":
			parts := strings.SplitN(val, ",", 2)
			if len(parts) != 2 {
				continue
			}
			start := strings.TrimSpace(parts[0])
			end := strings.TrimSpace(parts[1])
			neg := strings.HasPrefix(op, "NOT")
			var seg []string
			if start != "" {
				if neg {
					seg = append(seg, col+" < ?")
				} else {
					seg = append(seg, col+" >= ?")
				}
				args = append(args, userSearchValue(field, start))
			}
			if end != "" {
				if neg {
					seg = append(seg, col+" > ?")
				} else {
					seg = append(seg, col+" <= ?")
				}
				args = append(args, userSearchValue(field, end))
			}
			if len(seg) > 0 {
				where = append(where, "("+strings.Join(seg, negBool(neg))+")")
			}
		}
	}
	return where, args
}

// userSearchValue 把 datetime 字符串转成 Unix 时间戳（ba_user 的时间列是 bigint）。
func userSearchValue(field, val string) interface{} {
	switch field {
	case "join_time", "last_login_time", "create_time", "update_time":
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, val, time.Local); err == nil {
				return t.Unix()
			}
		}
	}
	return val
}

// userOrder 校验前端排序字段，只允许列表里出现过的可排序列。
func userOrder(order string) (string, bool, bool) {
	parts := strings.Split(order, ",")
	if len(parts) == 0 {
		return "", false, false
	}
	desc := len(parts) > 1 && strings.EqualFold(strings.TrimSpace(parts[1]), "descending")
	switch strings.TrimSpace(parts[0]) {
	case "id", "last_login_time", "create_time":
		return "u." + strings.TrimSpace(parts[0]), desc, true
	}
	return "", false, false
}

// userFieldUsed 判断 username/email/mobile 是否已被占用（selfID>0 排除自己）。
func userFieldUsed(field, value string, selfID int64) bool {
	if value == "" {
		return false
	}
	var rows []map[string]interface{}
	if err := queryRows(&rows, "SELECT id FROM "+db.T("user")+" WHERE `"+field+"`=? LIMIT 1", value); err != nil {
		return false
	}
	if len(rows) == 0 {
		return false
	}
	return selfID == 0 || toI64(rows[0]["id"]) != selfID
}
