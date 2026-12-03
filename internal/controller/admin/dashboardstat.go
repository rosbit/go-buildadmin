package admin

import (
	"fmt"
	"log"
	"path"
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// DashboardStatistic 工作台真实统计（GET/POST /admin/Dashboard/statistic）。
//
// 原版 BuildAdmin 的 Dashboard 是纯演示页（数字/图表全部前端写死）；
// 本项目应用户要求升级为真实聚合统计，数据全部来自既有表：
//   - 卡片：注册量（user 总数与近7天）、附件上传量（sum quote）、会员总数、
//     CRUD 生成数（crud_log success，替代原版「已装插件数」——Go 无插件市场）
//   - 会员增长折线：近 7 天每日新增会员 / 每日附件上传
//   - 附件增长雷达：按 mimetype 大类分布
//   - 会员来源饼图：按会员分组分布
//   - 后缀分布条形：附件扩展名 Top5（替代原版「会员姓氏」演示图，无对应真实数据）
//   - 最近加入会员：join_time 倒序 5 条
//
// 环比 growth 为百分数（上周为 0 时：本周>0 记 100，否则 0）。
// 挂「登录即可、免权限节点」：dashboard 菜单只有 dashboard/index 一个查看节点，
// 统计数据非敏感且仅工作台自用（见 middleware noPermissionPaths）。
func DashboardStatistic(c *xf.Context) error {
	now := time.Now().Unix()
	weekAgo := now - 7*86400
	twoWeekAgo := now - 14*86400

	userTotal := countRows(db.T("user"), "")
	userThisWeek := countRows(db.T("user"), fmt.Sprintf("WHERE join_time >= %d", weekAgo))
	userLastWeek := countRangeCount(db.T("user"), "join_time", weekAgo, twoWeekAgo)

	fileTotal := sumColumn(db.T("attachment"), "quote", "")
	fileThisWeek := countRows(db.T("attachment"), fmt.Sprintf("WHERE last_upload_time >= %d", weekAgo))
	fileLastWeek := countRangeCount(db.T("attachment"), "last_upload_time", weekAgo, twoWeekAgo)

	crudTotal := countRows(db.T("crud_log"), "WHERE status = 'success'")
	crudThisWeek := countRows(db.T("crud_log"), fmt.Sprintf("WHERE status = 'success' AND create_time >= %d", weekAgo))
	crudLastWeek := countRangeWhere(db.T("crud_log"), "create_time", weekAgo, twoWeekAgo, "status = 'success'")

	// 近 7 天序列（含今日），按本地日界。
	days := make([]string, 7)
	newUsers := make([]int64, 7)
	uploads := make([]int64, 7)
	start := dayStart(now - 6*86400)
	for i := 0; i < 7; i++ {
		s := start + int64(i)*86400
		e := s + 86399
		days[i] = time.Unix(s, 0).Format("01-02")
		newUsers[i] = countRangeCount(db.T("user"), "join_time", s, e)
		uploads[i] = countRangeCount(db.T("attachment"), "last_upload_time", s, e)
	}

	// 附件大类分布（雷达五轴）。
	typeCounts := map[string]int64{"图片": 0, "文档": 0, "表格": 0, "压缩包": 0, "其它": 0}
	mimetypeToType := map[string]string{
		"image": "图片", "video": "图片", "audio": "图片",
		"application/msword": "文档", "application/pdf": "文档",
		"application/vnd.ms-excel": "表格", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": "表格",
		"application/zip": "压缩包", "application/x-rar-compressed": "压缩包", "application/x-7z-compressed": "压缩包",
	}
	// dbx 的 List(&map) 在「表达式列 + 别名」下扫描不可靠（键缺失），
	// 聚合查询统一走 queryRows 原生 SQL（与 countRows 同路径，已验证）。
	var mtRows []map[string]interface{}
	if err := queryRows(&mtRows, "SELECT SUBSTRING_INDEX(mimetype,'/',1) AS fam, SUBSTRING_INDEX(mimetype,'/',-1) AS sub, COUNT(*) AS n FROM "+
		db.Quote(db.T("attachment"))+" GROUP BY fam, sub"); err != nil {
		log.Printf("WARN: dashboard attach types query: %v", err)
	}
	{
		for _, r := range mtRows {
			n := toI64(r["n"])
			sub := strings.ToLower(asStr(r["sub"]))
			t, ok := mimetypeToType[strings.ToLower(asStr(r["fam"]))]
			if !ok {
				t = mimetypeToType[sub]
			}
			if t == "" {
				if fam := strings.ToLower(asStr(r["fam"])); fam == "text" || fam == "application" {
					t = "文档"
				} else {
					t = "其它"
				}
			}
			typeCounts[t] += n
		}
	}
	radarTypes := []string{"图片", "文档", "表格", "压缩包", "其它"}
	radarCounts := make([]int64, 0, len(radarTypes))
	for _, k := range radarTypes {
		radarCounts = append(radarCounts, typeCounts[k])
	}

	// 会员来源饼图：按分组。
	var groupRows []map[string]interface{}
	userGroups := []map[string]interface{}{}
	if err := queryRows(&groupRows, "SELECT g.name AS name, COUNT(*) AS n FROM "+db.Quote(db.T("user"))+
		" u LEFT JOIN "+db.Quote(db.T("user_group"))+" g ON u.group_id = g.id GROUP BY g.name"); err == nil {
		for _, g := range groupRows {
			userGroups = append(userGroups, map[string]interface{}{
				"name":  asStr(g["name"]),
				"value": toI64(g["n"]),
			})
		}
	}

	// 附件后缀 Top5（替代原版姓氏图）。
	suffixTop := []map[string]interface{}{}
	var sfxRows []map[string]interface{}
	if err := dbx.XStmt(db.T("attachment")).Cols("name").Limit(2000).List(&sfxRows); err == nil {
		cnt := map[string]int64{}
		for _, r := range sfxRows {
			ext := strings.ToLower(strings.TrimPrefix(path.Ext(asStr(r["name"])), "."))
			if ext == "" {
				ext = "无后缀"
			}
			cnt[ext]++
		}
		// 取前 5（按计数降序，同计数按名字典序保证确定性）。
		for pass := 0; pass < 5; pass++ {
			best, bestN := "", int64(-1)
			for k, v := range cnt {
				if v > bestN || (v == bestN && k < best) {
					best, bestN = k, v
				}
			}
			if bestN <= 0 {
				break
			}
			suffixTop = append(suffixTop, map[string]interface{}{"name": best, "value": bestN})
			delete(cnt, best)
		}
	}

	// 最近加入会员。
	recent := []map[string]interface{}{}
	var uRows []map[string]interface{}
	if err := dbx.XStmt(db.T("user")).Cols("id", "nickname", "avatar", "join_time").
		Desc("join_time").Desc("id").Limit(5).List(&uRows); err == nil {
		for _, r := range uRows {
			normalizeRow(r)
			av := asStr(r["avatar"])
			if strings.TrimSpace(av) == "" {
				av = "/static/images/avatar.png"
			}
			recent = append(recent, map[string]interface{}{
				"nickname":  asStr(r["nickname"]),
				"avatar":    av,
				"join_time": toI64(r["join_time"]),
			})
		}
	}

	return response.Success(c, map[string]interface{}{
		"cards": map[string]interface{}{
			"userReg": map[string]interface{}{"value": userTotal, "growth": growth(userThisWeek, userLastWeek)},
			"file":    map[string]interface{}{"value": fileTotal, "growth": growth(fileThisWeek, fileLastWeek)},
			"users":   map[string]interface{}{"value": userTotal, "growth": growth(userThisWeek, userLastWeek)},
			"crud":    map[string]interface{}{"value": crudTotal, "growth": growth(crudThisWeek, crudLastWeek)},
		},
		"userGrowth":  map[string]interface{}{"days": days, "newUsers": newUsers, "uploads": uploads},
		"attachTypes": map[string]interface{}{"types": radarTypes, "counts": radarCounts},
		"userGroups":  userGroups,
		"suffixTop":   suffixTop,
		"recentUsers": recent,
	})
}

// growth 环比百分数：上周为 0 时本周>0 记 100，否则 0。
func growth(thisWeek, lastWeek int64) int64 {
	if lastWeek == 0 {
		if thisWeek > 0 {
			return 100
		}
		return 0
	}
	return (thisWeek - lastWeek) * 100 / lastWeek
}

func countRows(table, whereSuffix string) int64 {
	var rows []map[string]interface{}
	sql := "SELECT COUNT(*) AS n FROM " + db.Quote(table) + " " + whereSuffix
	if err := queryRows(&rows, sql); err != nil || len(rows) == 0 {
		return 0
	}
	return toI64(rows[0]["n"])
}

func countRangeCount(table, col string, from, to int64) int64 {
	var rows []map[string]interface{}
	sql := fmt.Sprintf("SELECT COUNT(*) AS n FROM %s WHERE %s >= ? AND %s <= ?", db.Quote(table), db.Quote(col), db.Quote(col))
	if err := queryRows(&rows, sql, from, to); err != nil || len(rows) == 0 {
		return 0
	}
	return toI64(rows[0]["n"])
}

func countRangeWhere(table, col string, from, to int64, extra string) int64 {
	var rows []map[string]interface{}
	sql := fmt.Sprintf("SELECT COUNT(*) AS n FROM %s WHERE %s >= ? AND %s <= ? AND %s", db.Quote(table), db.Quote(col), db.Quote(col), extra)
	if err := queryRows(&rows, sql, from, to); err != nil || len(rows) == 0 {
		return 0
	}
	return toI64(rows[0]["n"])
}

func sumColumn(table, col, whereSuffix string) int64 {
	var rows []map[string]interface{}
	sql := "SELECT COALESCE(SUM(" + db.Quote(col) + "),0) AS s FROM " + db.Quote(table) + " " + whereSuffix
	if err := queryRows(&rows, sql); err != nil || len(rows) == 0 {
		return 0
	}
	return toI64(rows[0]["s"])
}

// dayStart 本地时区当天零点 unix 秒。
func dayStart(ts int64) int64 {
	t := time.Unix(ts, 0)
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location()).Unix()
}
