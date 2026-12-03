package api

import (
	"strings"

	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
)

// Index 前台/会员中心初始化（GET /api/index/index，免登录）。
// 复刻 PHP app/api/controller/Index::index：
//   - 已登录：下发会员中心规则（去掉 type=menu 的页面菜单本身，保留目录/路由/按钮）；
//   - 未登录且 requiredLogin=1：走登录拦截（303/409）；
//   - 未登录：下发 no_login_valid=1 的 route/nav/button 规则。
func Index(c *xf.Context) error {
	user, logged := auth.CurrentUserFromCtx(c)

	var menus []map[string]interface{}
	var rules []map[string]interface{}

	if logged {
		userMenus := auth.UserMenus(user.ID)
		for _, item := range userMenus {
			t := asStringX(item["type"])
			if t == "menu_dir" {
				menus = append(menus, item)
			} else if t != "menu" {
				rules = append(rules, item)
			}
		}
	} else if isTrueParam(c.QueryParam("requiredLogin")) {
		return response.FailCode(c, 303, "Please login first", map[string]interface{}{"type": "need login"})
	} else {
		rules = auth.UserNoLoginRules()
	}
	if menus == nil {
		menus = []map[string]interface{}{}
	}
	if rules == nil {
		rules = []map[string]interface{}{}
	}

	data := map[string]interface{}{
		"site": map[string]interface{}{
			"siteName":     sysconfig.Get("site_name", ""),
			"version":      sysconfig.Get("version", ""),
			"cdnUrl":       cdnURL(c),
			"upload":       uploadSiteConfig(),
			"recordNumber": sysconfig.Get("record_number", ""),
			"cdnUrlParams": config.C.Site.CDNUrlParams,
		},
		"openMemberCenter": config.C.Member.Open,
		"userInfo":         memberInfoOrNil(user),
		"rules":            rules,
		"menus":            menus,
	}
	return response.Success(c, data)
}

func cdnURL(c *xf.Context) string {
	if cdn := strings.TrimSpace(config.C.Site.CDNUrl); cdn != "" {
		return strings.TrimRight(cdn, "/")
	}
	return uploadBase(c)
}

func uploadSiteConfig() map[string]interface{} {
	up := config.C.Upload
	return map[string]interface{}{
		"mode":             "local",
		"maxSize":          up.MaxSize,
		"saveName":         up.SaveName,
		"allowedSuffixes":  up.AllowedSuffixes,
		"allowedMimeTypes": []interface{}{},
	}
}

func memberInfoOrNil(u *auth.CurrentUser) map[string]interface{} {
	if u == nil {
		return map[string]interface{}{}
	}
	// PHP getUserInfo 未登录时返回 []（json 序列化为空对象，前端用 !!userInfo.token 判断）。
	return memberUserInfo(u, "", "")
}

func isTrueParam(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "0", "false":
		return false
	}
	return true
}

func asStringX(v interface{}) string {
	s, _ := v.(string)
	return s
}
