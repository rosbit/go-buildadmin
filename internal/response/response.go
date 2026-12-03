package response

import (
	"time"

	"github.com/rosbit/x-fiber"
)

// Success 返回业务成功（BuildAdmin 约定 code=1）。
func Success(c *xf.Context, data interface{}) error {
	return c.JSON2(200, body(1, "ok", data))
}

// SuccessMsg 返回带提示语的业务成功。
func SuccessMsg(c *xf.Context, msg string, data interface{}) error {
	return c.JSON2(200, body(1, msg, data))
}

// Fail 返回业务失败（code=0）。
func Fail(c *xf.Context, msg string) error {
	return c.JSON2(200, body(0, msg, nil))
}

// FailCode 返回指定业务码的失败（如 401 无权限 / 409 token 过期）。
func FailCode(c *xf.Context, code int, msg string, data interface{}) error {
	return c.JSON2(200, body(code, msg, data))
}

// Page 返回分页列表。
// 本前端（web/src/utils/baTable.ts）读取的是 data.list / data.total / data.remark，
// 不是 BuildAdmin 原版的 data.rows，这里按实际契约输出。
func Page(c *xf.Context, list interface{}, total int64) error {
	return PageRemark(c, list, total, "")
}

// PageRemark 同 Page，额外带上列表页备注（前端表格上方的灰色提示）。
func PageRemark(c *xf.Context, list interface{}, total int64, remark string) error {
	return c.JSON2(200, body(1, "ok", map[string]interface{}{"list": list, "total": total, "remark": remark}))
}

// List 返回不分页列表（树形数据等），仍保持 {list,total,remark} 结构。
func List(c *xf.Context, list interface{}) error {
	total := int64(0)
	switch v := list.(type) {
	case []interface{}:
		total = int64(len(v))
	case []map[string]interface{}:
		total = int64(len(v))
	}
	return Page(c, list, total)
}

// body 统一响应骨架，对齐 PHP app/common/controller/Api::result()：
// {code, msg, time, data}（HTTP 恒 200，业务码 1/0/303/409/401）。
func body(code int, msg string, data interface{}) map[string]interface{} {
	return map[string]interface{}{"code": code, "msg": msg, "time": time.Now().Unix(), "data": data}
}
