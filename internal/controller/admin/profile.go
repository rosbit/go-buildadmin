package admin

import (
	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// MyInfo 个人资料（GET /admin/routine.AdminInfo/index）。
func MyInfo(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	return response.Success(c, map[string]interface{}{
		"info": map[string]interface{}{
			"id":              admin.ID,
			"username":        admin.Username,
			"nickname":        admin.Nickname,
			"avatar":          defaultAvatar(admin.Avatar),
			"email":           admin.Email,
			"mobile":          admin.Mobile,
			"motto":           admin.Motto,
			"last_login_time": admin.LastLoginTime,
		},
	})
}

// MyInfoEdit 修改个人资料（POST /admin/routine.AdminInfo/edit）。
// 只允许改自己的昵称/头像/邮箱/手机/签名与密码，禁止改用户名与状态。
func MyInfoEdit(c *xf.Context) error {
	admin, ok := auth.CurrentAdminFromCtx(c)
	if !ok {
		return response.Fail(c, "not logged in")
	}
	var p map[string]interface{}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	item := map[string]interface{}{}
	for _, k := range []string{"nickname", "avatar", "email", "mobile", "motto"} {
		if v, ok := p[k]; ok {
			item[k] = v
		}
	}
	if pwd, _ := p["password"].(string); pwd != "" {
		// PHP AdminInfo::edit → Admin::resetPassword：直接 bcrypt 重置，不要求旧密码
		// （前端资料页也只有「新密码」字段）。
		hash, err := auth.HashPassword(pwd)
		if err != nil {
			return response.Fail(c, err.Error())
		}
		item["password"] = hash
		delete(item, "salt")
	}
	if len(item) == 0 {
		return response.Fail(c, "nothing to update")
	}
	if _, err := dbx.XStmt(db.T("admin")).Where(dbx.Eq("id", admin.ID)).Update(item); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Update successful", nil)
}
