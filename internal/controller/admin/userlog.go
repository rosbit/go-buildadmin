// 会员余额 / 积分流水（user.MoneyLog、user.ScoreLog 控制器，
// /admin/user.MoneyLog/index|add|del、/admin/user.ScoreLog/index|add|del）。
//
// 对应 PHP app/admin/controller/user/{MoneyLog,ScoreLog}.php +
// app/admin/model/{UserMoneyLog,UserScoreLog}.php：
//   - 写入流水时自动完成会员余额/积分的增减（PHP onBeforeInsert）：
//     lock 会员行 → before = 当前值 → user.money/score += 变动值 → after = 新值，
//     全程同一事务；
//   - user_id / 变动值 / memo 必填（validate/UserMoneyLog.php、UserScoreLog.php）；
//     变动备注为空报「Change note cannot be blank」，会员不存在报 "The user can't find it"；
//   - 流水不允许删除（PHP onBeforeDelete 返回 false）；
//   - 列表 withJoin(['user'])：行内嵌套 user{username,nickname}（前端列 prop 是 user.username）；
//     quickSearch 命中 user.username / user.nickname；
//   - ba_user.money 与 user_money_log 的 money/before/after 均存「分」，
//     对外输出「元」、接口入参「元」（PHP getMoneyAttr/setMoneyAttr bcdiv/bcmul；
//     score_log 的 score 是整数原值）。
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

// userLogSpec 描述一种流水表的差异，MoneyLog 与 ScoreLog 共用同一套实现。
// table 存短表名（Config 同款约定），运行时经 db.T 拼前缀。
type userLogSpec struct {
	table   string // 流水表短名（user_money_log / user_score_log）
	column  string // 变动列（money / score）
	userCol string // ba_user 上的累计列（money / score）
	title   string // 提示语里的中文名
}

var (
	moneyLogSpec = userLogSpec{table: "user_money_log", column: "money", userCol: "money", title: "余额"}
	scoreLogSpec = userLogSpec{table: "user_score_log", column: "score", userCol: "score", title: "积分"}
)

func (s userLogSpec) fullTable() string { return db.T(s.table) }

// UserMoneyLogIndex 余额流水列表（GET /admin/user.MoneyLog/index）。
func UserMoneyLogIndex(c *xf.Context) error { return userLogIndex(c, moneyLogSpec) }

// UserScoreLogIndex 积分流水列表（GET /admin/user.ScoreLog/index）。
func UserScoreLogIndex(c *xf.Context) error { return userLogIndex(c, scoreLogSpec) }

func userLogIndex(c *xf.Context, spec userLogSpec) error {
	page := atoiDef(c.QueryParam("page"), 1)
	limit := atoiDef(c.QueryParam("limit"), 10)

	where := []string{"1=1"}
	args := []interface{}{}

	// PHP quickSearchField = ['user.username','user.nickname']。
	if kw := strings.TrimSpace(c.QueryParam("quickSearch")); kw != "" {
		like := "%" + likeEsc(kw) + "%"
		where = append(where, "(u.username LIKE ? OR u.nickname LIKE ?)")
		args = append(args, like, like)
	}
	conds, condArgs := userLogSearchConds(c, spec)
	where = append(where, conds...)
	args = append(args, condArgs...)

	// 索引前缀让 MySQL 走 l 表，避免 JOIN 后再全表排序。
	from := ` FROM ` + spec.fullTable() + ` l
		LEFT JOIN ` + db.T("user") + ` u ON l.user_id = u.id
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

	order := "l.id DESC"
	if o := strings.TrimSpace(c.QueryParam("order")); o != "" {
		if col, desc, ok := userLogOrder(o, spec); ok {
			if desc {
				order = col + " DESC"
			} else {
				order = col + " ASC"
			}
		}
	}

	sql := "SELECT l.*, u.username AS _u_username, u.nickname AS _u_nickname" + from + whereSQL +
		" ORDER BY " + order + " LIMIT ? OFFSET ?"
	listArgs := append(append([]interface{}{}, args...), limit, (page-1)*limit)

	rows := []map[string]interface{}{}
	if err := queryRows(&rows, sql, listArgs...); err != nil {
		return response.Fail(c, err.Error())
	}
	for _, r := range rows {
		crud.NormalizeRow(r)
		// 库里存「分」（余额）或整数（积分），余额对外统一成「元」。
		if spec.column == "money" {
			r["money"] = auth.CentsToYuan(toI64(r["money"]))
			r["before"] = auth.CentsToYuan(toI64(r["before"]))
			r["after"] = auth.CentsToYuan(toI64(r["after"]))
		}
		r["create_time"] = userLogTime(r["create_time"])
		r["user"] = map[string]interface{}{
			"id":       toI64(r["user_id"]),
			"username": cmsStr(r["_u_username"]),
			"nickname": cmsStr(r["_u_nickname"]),
		}
		delete(r, "_u_username")
		delete(r, "_u_nickname")
	}
	return response.PageRemark(c, rows, total, authRemark(c))
}

// UserMoneyLogAdd 余额调整（GET 回显待调整会员 / POST 写流水并同步余额）。
func UserMoneyLogAdd(c *xf.Context) error { return userLogAdd(c, moneyLogSpec) }

// UserScoreLogAdd 积分调整。
func UserScoreLogAdd(c *xf.Context) error { return userLogAdd(c, scoreLogSpec) }

func userLogAdd(c *xf.Context, spec userLogSpec) error {
	// GET：前端从会员详情点「调整余额/积分」跳转过来，用 userId 回显会员信息
	//（PHP MoneyLog::add 的 GET 分支：User::where('id',$userId)->find()）。
	if strings.EqualFold(c.Method(), "GET") {
		uid := toI64(c.QueryParam("userId"))
		if uid == 0 {
			uid = toI64(c.QueryParam("user_id"))
		}
		user, err := loadUserBrief(uid)
		if err != nil {
			return response.Fail(c, err.Error())
		}
		return response.Success(c, map[string]interface{}{"user": user})
	}

	var item map[string]interface{}
	if _, err := c.ReadJSON(&item); err != nil {
		return response.Fail(c, err.Error())
	}
	if item == nil {
		return response.Fail(c, "Parameter %s can not be empty")
	}

	uid := toI64(item["user_id"])
	if uid == 0 {
		uid = toI64(c.QueryParam("userId"))
	}
	if uid == 0 {
		return response.Fail(c, "The user can't find it")
	}
	if _, ok := item[spec.column]; !ok {
		return response.Fail(c, "Please input field "+spec.column)
	}
	memo := strings.TrimSpace(cmsStr(item["memo"]))
	if memo == "" {
		return response.Fail(c, "Change note cannot be blank")
	}

	delta := toI64(item[spec.column])
	if spec.column == "money" {
		// 前端提交的是「元」，库里存「分」（PHP setMoneyAttr bcmul）。
		delta = auth.YuanToCents(item["money"])
	}

	// 与 PHP 一致：事务中锁行 → 更新会员累计值 → 写流水（列名 money/before/after/memo/create_time，
	// 见 cmd/migrate/migration/000001_install.up.sql 与 app/admin/model/UserMoneyLog.php）。
	sess := dbx.DB.NewSession()
	defer sess.Close()
	if err := sess.Begin(); err != nil {
		return response.Fail(c, err.Error())
	}
	committed := false
	defer func() {
		if !committed {
			_ = sess.Rollback()
		}
	}()

	var locked []map[string]interface{}
	if err := sess.SQL(
		"SELECT `"+spec.userCol+"` AS v FROM "+db.T("user")+" WHERE id=? FOR UPDATE", uid,
	).Find(&locked); err != nil {
		return response.Fail(c, err.Error())
	}
	if len(locked) == 0 {
		return response.Fail(c, "The user can't find it")
	}
	crud.NormalizeRow(locked[0])
	before := toI64(locked[0]["v"])
	after := before + delta
	now := time.Now().Unix()

	if _, err := sess.Exec(
		"UPDATE "+db.T("user")+" SET `"+spec.userCol+"`=?, update_time=? WHERE id=?",
		after, now, uid,
	); err != nil {
		return response.Fail(c, err.Error())
	}
	if _, err := sess.Exec(
		"INSERT INTO "+spec.fullTable()+" (user_id,`"+spec.column+"`,`before`,`after`,memo,create_time) VALUES (?,?,?,?,?,?)",
		uid, delta, before, after, memo, now,
	); err != nil {
		return response.Fail(c, err.Error())
	}
	if err := sess.Commit(); err != nil {
		return response.Fail(c, err.Error())
	}
	committed = true
	return response.SuccessMsg(c, "Added successfully", nil)
}

// UserMoneyLogDel 流水禁止删除（PHP onBeforeDelete 返回 false，trait del 落到「未删除任何行」；
// 这里直接给明确提示）。
func UserMoneyLogDel(c *xf.Context) error { return userLogDel(c, moneyLogSpec) }

// UserScoreLogDel 流水禁止删除。
func UserScoreLogDel(c *xf.Context) error { return userLogDel(c, scoreLogSpec) }

func userLogDel(c *xf.Context, spec userLogSpec) error {
	return response.Fail(c, spec.title+"变动记录不允许删除")
}

// loadUserBrief 读取会员的余额/积分等信息（money 转元、头像走默认值，同 PHP 属性器）。
func loadUserBrief(uid int64) (map[string]interface{}, error) {
	var rows []map[string]interface{}
	if err := queryRows(&rows,
		"SELECT id,username,nickname,avatar,money,score FROM "+db.T("user")+" WHERE id=? LIMIT 1", uid); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errUserNotFound
	}
	r := rows[0]
	crud.NormalizeRow(r)
	r["money"] = auth.CentsToYuan(toI64(r["money"]))
	r["score"] = toI64(r["score"])
	r["avatar"] = defaultAvatar(r["avatar"])
	return r, nil
}

// userLogSearchConds 把通用搜索条件映射到流水表。
// 前端可能传 user.username / user.nickname（关联列）、memo、money/before/after（RANGE）。
func userLogSearchConds(c *xf.Context, spec userLogSpec) ([]string, []interface{}) {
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
		case "user.username":
			col = "u.username"
		case "user.nickname":
			col = "u.nickname"
		case "user_id":
			col = "l.user_id"
		case "memo":
			col = "l.memo"
		case spec.column, "before", "after":
			col = "l." + strings.TrimPrefix(field, "l.")
		case "create_time":
			col = "l.create_time"
		default:
			continue
		}

		switch op {
		case "EQ", "=", "":
			where = append(where, col+" = ?")
			args = append(args, userLogSearchValue(field, val, spec))
		case "NEQ", "!=", "<>":
			where = append(where, col+" <> ?")
			args = append(args, userLogSearchValue(field, val, spec))
		case "LIKE":
			where = append(where, col+" LIKE ?")
			args = append(args, "%"+likeEsc(val)+"%")
		case "NOT LIKE":
			where = append(where, col+" NOT LIKE ?")
			args = append(args, "%"+likeEsc(val)+"%")
		case ">", ">=", "<", "<=":
			where = append(where, col+" "+op+" ?")
			args = append(args, userLogSearchValue(field, val, spec))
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
				args = append(args, userLogSearchValue(field, start, spec))
			}
			if end != "" {
				if neg {
					seg = append(seg, col+" > ?")
				} else {
					seg = append(seg, col+" <= ?")
				}
				args = append(args, userLogSearchValue(field, end, spec))
			}
			if len(seg) > 0 {
				where = append(where, "("+strings.Join(seg, negBool(neg))+")")
			}
		}
	}
	return where, args
}

// userLogSearchValue 把「元」转「分」、把 datetime 字符串转 Unix 时间戳。
func userLogSearchValue(field, val string, spec userLogSpec) interface{} {
	switch field {
	case "create_time":
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, val, time.Local); err == nil {
				return t.Unix()
			}
		}
		return val
	case "money", "before", "after":
		if spec.column == "money" {
			return auth.YuanToCents(val)
		}
	}
	return val
}

// userLogOrder 把前端 order=field,descending 转成允许的列名，避免拼进 SQL 标识符。
func userLogOrder(order string, spec userLogSpec) (string, bool, bool) {
	parts := strings.Split(order, ",")
	if len(parts) == 0 {
		return "", false, false
	}
	field := strings.TrimSpace(parts[0])
	col := ""
	switch field {
	case "id":
		col = "l.id"
	case "user_id":
		col = "l.user_id"
	case "memo":
		col = "l.memo"
	case spec.column, "before", "after", "create_time":
		col = "l." + field
	default:
		return "", false, false
	}
	desc := len(parts) > 1 && strings.EqualFold(strings.TrimSpace(parts[1]), "descending")
	return col, desc, true
}

// userLogTime 把 bigint 时间戳格式化成 Y-m-d H:i:s（前端 render:'datetime' 直接用）。
func userLogTime(v interface{}) string {
	n := toI64(v)
	if n <= 0 {
		return ""
	}
	return time.Unix(n, 0).Format("2006-01-02 15:04:05")
}

// errUserNotFound 与 PHP 的 "The user can't find it" 对齐。
var errUserNotFound = &userErr{"The user can't find it"}

type userErr struct{ msg string }

func (e *userErr) Error() string { return e.msg }
