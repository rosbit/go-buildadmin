package admin

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
)

// Init 后台初始化请求（GET /admin/Index/index）。
// 复刻 PHP app/admin/controller/Index::index，一次下发：
//
//	{ adminInfo, menus, siteConfig:{siteName,version,apiUrl,upload,cdnUrl,cdnUrlParams}, terminal }
//
// 前端 stores/adminInfo、navTabs(handleAdminRoute)、siteConfig 与 layouts 依赖这些键。
func Init(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.FailCode(c, 303, "Please login first", map[string]interface{}{"type": "need login"})
	}

	menus := auth.Menus(admin.ID)
	if len(menus) == 0 {
		return response.Fail(c, "No background menu, please contact super administrator!")
	}

	// PHP getInfo() 的 allowFields + token（此处按 Index::index 再 unset 掉 token/refresh_token，
	// 并补 super 标记）。
	adminInfo := map[string]interface{}{
		"id":              admin.ID,
		"username":        admin.Username,
		"nickname":        admin.Nickname,
		"avatar":          defaultAvatar(admin.Avatar),
		"last_login_time": admin.LastLoginTime,
		"super":           admin.Super,
	}

	data := map[string]interface{}{
		"adminInfo":  adminInfo,
		"menus":      menus,
		"siteConfig": siteConfig(c),
		"terminal": map[string]interface{}{
			"phpDevelopmentServer": false,
			"npmPackageManager":    "pnpm",
		},
	}
	return response.Success(c, data)
}

// siteConfig 对齐 PHP：siteName/version 来自 config 表（get_sys_config），
// apiUrl/cdnUrl/cdnUrlParams 来自 PHP config/buildadmin.php（Go 放在 site 段），
// upload 为 keys_to_camel_case(get_upload_config(), [max_size,save_name,allowed_suffixes,allowed_mime_types])
// 的等价物——仅列出的键转驼峰，mode 恒为 local（一期只有本地存储驱动）。
func siteConfig(c *xf.Context) map[string]interface{} {
	up := config.C.Upload
	return map[string]interface{}{
		"siteName": sysconfig.Get("site_name", ""),
		"version":  sysconfig.Get("version", ""),
		"apiUrl":   config.C.Site.APIUrl,
		"upload": map[string]interface{}{
			"mode":             "local",
			"maxSize":          up.MaxSize,
			"saveName":         up.SaveName,
			"allowedSuffixes":  up.AllowedSuffixes,
			"allowedMimeTypes": []interface{}{},
		},
		"cdnUrl":       fullURLBase(c),
		"cdnUrlParams": config.C.Site.CDNUrlParams,
	}
}

// fullURLBase 复刻 PHP full_url() 的无参形态：配置了 site.cdn_url 用 CDN 地址
// （追加 cdn_url_params），否则回退请求的 scheme://host。
func fullURLBase(c *xf.Context) string {
	if cdn := strings.TrimRight(config.C.Site.CDNUrl, "/"); cdn != "" {
		if config.C.Site.CDNUrlParams != "" {
			return cdn + "?" + config.C.Site.CDNUrlParams
		}
		return cdn
	}
	scheme := "http"
	if c.Secure() || c.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + c.Get(fiber.HeaderHost)
}
