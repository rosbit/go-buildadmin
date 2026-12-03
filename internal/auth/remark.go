// 列表页备注（前端表格上方的灰色 el-alert）。
//
// 对应 PHP 的 get_route_remark()：按当前请求的控制器路径去 ba_admin_rule 取 remark，
// 取到后再过一道 __()。默认安装把 remark 写成占位键 "Remark lang"，真实文案在各控制器的
// 语言包里，站点没人工改过备注时库里就是这个键，所以 Go 侧要内置这批译文。
package auth

import (
	"strings"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// RouteNameFromPath 把后台请求路径换算成规则 name：/admin/routine.Attachment/index → routine/Attachment。
// 与 PHP 的 request()->controller(true) + str_replace('.','/') 等价（Action 段丢弃）。
// 大小写不用管：MySQL 这库的排序规则不分大小写，PHP 拿 URL 原样的 auth/Group
// 也能命中库里的 auth/group（后台角色组页的横幅就是这么显示出来的）。
func RouteNameFromPath(path string) string {
	path = strings.TrimPrefix(path, "/admin/")
	if path == "" || strings.HasPrefix(path, "/") {
		return ""
	}
	name := strings.Split(path, "/")[0]
	return strings.ReplaceAll(name, ".", "/")
}

// RouteRemark 取该控制器的列表备注；未收录的占位键按 PHP __() 未命中一样原样返回。
func RouteRemark(name string) string {
	if name == "" {
		return ""
	}
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_rule")).Cols("id", "remark").
		Where(dbx.In("name", name, name+"/index")).
		Asc("id").Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return ""
	}
	normalizeRow(rows[0])
	remark, _ := rows[0]["remark"].(string)
	if remark == "Remark lang" {
		if t, ok := remarkLangKeys[strings.ToLower(name)]; ok {
			return t
		}
	}
	return remark
}

// remarkLangKeys 对应 PHP app/admin/lang/zh-cn/<控制器>.php 的 'Remark lang' 条目，
// 键一律小写（Go 的字符串比较分大小写，而上面的 name 来自 URL）。
// dashboard 在 PHP 的 zh-cn 包里就是空串，列在这里是为了不再回退成占位键。
var remarkLangKeys = map[string]string{
	"auth/group":             "为保障系统安全，角色组本身的上下级关系仅供参考，系统的实际上下级划分是根据`权限多寡`来确定的，两位管理员的权限节点：相同被认为是`同级`、包含且有额外权限才被认为是`上级`，同级不可管理同级，上级可为下级分配自己拥有的权限节点；若有特殊情况管理员需转`上级`，可建立一个虚拟权限节点",
	"routine/attachment":     "同一文件被多次上传时，只会保存一份至磁盘和增加一条附件记录；删除附件记录，将自动删除对应文件！",
	"security/datarecycle":   "在此定义需要回收的数据，实现数据自动统一回收",
	"security/sensitivedata": "在此定义需要保护的敏感字段，随后系统将自动监听该字段的修改操作，并提供了敏感字段的修改回滚功能",
	"dashboard":              "",
}
