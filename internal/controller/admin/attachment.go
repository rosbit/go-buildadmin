package admin

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// attachCRUD 附件列表（PHP routine\Attachment：withJoinTable=['admin','user']，
// quickSearch 默认 name）。关联以内存并列实现（crud.Relation），编辑回显不带。
var attachCRUD = crud.New(crud.Config{
	Table:        "attachment",
	SearchFields: []string{"name", "url"},
	OrderBy:      "id DESC",
	Relations: []crud.Relation{
		{Key: "admin", Table: "admin", FK: "admin_id", Fields: []string{"id", "username", "nickname"}},
		{Key: "user", Table: "user", FK: "user_id", Fields: []string{"id", "username", "nickname"}},
	},
	AfterQuery: AttachmentAfterQuery,
})

// AttachmentIndex 附件列表（GET /admin/routine.Attachment/index）。
func AttachmentIndex(c *xf.Context) error { return attachCRUD.Index(c) }

// AttachmentEdit 附件编辑（GET 回显 / POST 保存，通用 CRUD 语义）。
func AttachmentEdit(c *xf.Context) error { return attachCRUD.Edit(c) }

// AttachmentDel 删除附件（POST/DELETE /admin/routine.Attachment/del?ids=...）。
// 复刻 PHP：逐行删记录后触发物理文件删除（local 驱动），
// 返回「%d records and files have been deleted」。
func AttachmentDel(c *xf.Context) error {
	ids := crud.ParseIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "No rows were deleted")
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("attachment")).Where(dbx.In("id", ids...)).List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	count := 0
	for _, r := range rows {
		normalizeRow(r)
		id := r["id"]
		if err := dbx.XStmt(db.T("attachment")).Where(dbx.Eq("id", id)).Delete(&dummyDelBean{}); err != nil {
			if count > 0 {
				return response.Fail(c, fmt.Sprintf("%d records and files have been deleted%s", count, err.Error()))
			}
			return response.Fail(c, err.Error())
		}
		count++
		// 物理文件仅在 local 存储且位于 upload.dir 内时删除（防路径逃逸）。
		if url := asStr(r["url"]); url != "" {
			file := filepath.Join(config.C.Upload.Dir, strings.TrimPrefix(strings.TrimPrefix(url, config.C.Upload.URLPrefix), "/"))
			absDir, _ := filepath.Abs(config.C.Upload.Dir)
			absFile, _ := filepath.Abs(file)
			if strings.HasPrefix(absFile, absDir+string(os.PathSeparator)) {
				_ = os.Remove(absFile)
			}
		}
	}
	if count == 0 {
		return response.Fail(c, "No rows were deleted")
	}
	return response.SuccessMsg(c, fmt.Sprintf("%d records and files have been deleted", count), nil)
}

// alnumSuffix 仅允许后缀为字母数字（对应 PHP 正则 ^[a-zA-Z0-9]+$）。
var alnumSuffix = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

// AttachmentAfterQuery 为附件行附加两个计算字段，复刻 PHP Attachment 模型的 append：
//   - suffix：从原始文件名 name 取小写扩展名，非字母数字则回退 "file"；
//   - full_url：local 存储下 = 协议相对域名 + "/" + 相对 url（如 //host/storage/default/...）。
//
// 前端预览列 formatter 依赖 row.suffix 判定是否显示缩略图（imgSuffix 列表命中即显示
// full_url 图片，否则显示 buildSuffixSvg 图标）。缺 suffix 会让所有文件都回退成图标，
// 这正是 golang 版「预览列没有缩略图」的根因。
func AttachmentAfterQuery(c *xf.Context, rows []map[string]interface{}) error {
	base := attachmentURLBase(c)
	for _, row := range rows {
		name := asStr(row["name"])
		suffix := "file"
		if name != "" {
			if ext := path.Ext(name); ext != "" {
				s := strings.ToLower(strings.TrimPrefix(ext, "."))
				if alnumSuffix.MatchString(s) {
					suffix = s
				}
			}
		}
		row["suffix"] = suffix

		rel := asStr(row["url"])
		row["full_url"] = base + "/" + strings.TrimLeft(rel, "/")
	}
	return nil
}

// attachmentURLBase 返回协议相对的域名前缀（//host），与上传时的 fullURLBase 同源。
// 优先用配置的 upload.base_url（如 CDN 域名），否则取请求 Host 头。
func attachmentURLBase(c *xf.Context) string {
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

// dummyDelBean 满足 dbx.Delete 的 bean 形参；表名已由 XStmt 指定。
type dummyDelBean struct{}
