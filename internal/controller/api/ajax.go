package api

import (
	"strconv"
	"strings"

	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/upload"
)

// 前台 api Ajax（PHP app/api/controller/Ajax：area/buildSuffixSvg 免登录，upload 需登录免鉴权）。
// area/buildSuffixSvg 与后台实现完全一致，直接复用 controller/admin 的处理器。

// AjaxUpload 会员上传（POST /api/ajax/upload）。归属写 user_id（PHP api 侧语义）。
func AjaxUpload(c *xf.Context) error {
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return response.Fail(c, "No files were uploaded")
	}
	driver := strings.TrimSpace(c.FormValue("driver"))
	if driver == "" {
		driver = "local"
	}
	topic := strings.TrimSpace(c.FormValue("topic"))
	if topic == "" {
		topic = "default"
	}
	user, ok := auth.CurrentUserFromCtx(c)
	var uid int64
	if ok {
		uid = user.ID
	}
	file, err := upload.SaveUser(fh, topic, driver, uid, uploadBase(c))
	if err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "File uploaded successfully", map[string]interface{}{"file": file})
}

func uploadBase(c *xf.Context) string {
	if base := strings.TrimSpace(config.C.Upload.BaseURL); base != "" {
		return strings.TrimRight(base, "/")
	}
	host := strings.TrimSpace(c.Get("Host"))
	if host == "" {
		host = c.Hostname()
	}
	if host == "" {
		return ""
	}
	return "//" + host
}

func atoiParam(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return def
	}
	return n
}
