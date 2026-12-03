package admin

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/mail"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
)

// 复刻 PHP app\admin\model\Config 的类型分组。
var (
	jsonDecodeTypes = map[string]bool{"checkbox": true, "array": true, "selects": true}
	needContentType = map[string]bool{"radio": true, "checkbox": true, "select": true, "selects": true}
)

// kvItem 是 array 类型配置（如 config_group / config_quick_entrance）的元素。
type kvItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ConfigIndex 系统配置页（GET /admin/routine.Config/index）。
// 返回按分组聚合的配置项，前端用 group.list 渲染表单、group.title 渲染标签页。
func ConfigIndex(c *xf.Context) error {
	items, err := sysconfig.All()
	if err != nil {
		return response.Fail(c, err.Error())
	}

	groups := parseKVList(sysconfig.Get("config_group", ""))
	list := make(map[string]interface{}, len(groups))
	configGroup := make(map[string]string, len(groups))
	for _, g := range groups {
		list[g.Key] = map[string]interface{}{
			"name":  g.Key,
			"title": g.Value,
			"list":  []interface{}{},
		}
		configGroup[g.Key] = g.Value
	}

	for _, it := range items {
		entry, ok := list[it.Group]
		if !ok {
			continue // 分组已被删除的遗留配置项，PHP 同样忽略
		}
		m := entry.(map[string]interface{})
		m["list"] = append(m["list"].([]interface{}), configItemView(it))
	}

	return response.Success(c, map[string]interface{}{
		"list":          list,
		"remark":        routeRemark("routine/config"),
		"configGroup":   configGroup,
		"quickEntrance": decodeJSONValue(sysconfig.Get("config_quick_entrance", "")),
	})
}

// configItemView 把一行 bd_config 转成前端需要的结构（值/字典/扩展属性按 type 解码）。
func configItemView(it sysconfig.Item) map[string]interface{} {
	return map[string]interface{}{
		"id":           it.ID,
		"name":         it.Name,
		"group":        it.Group,
		"title":        it.Title,
		"tip":          it.Tip,
		"type":         it.Type,
		"value":        decodeConfigValue(it),
		"content":      decodeConfigContent(it),
		"rule":         it.Rule,
		"extend":       decodeExtend(it.Extend),
		"input_extend": decodeInputExtend(it.Extend),
		"allow_del":    it.AllowDel,
		"weigh":        it.Weigh,
	}
}

// ConfigEdit 保存当前分组下的配置项（POST /admin/routine.Config/edit）。
//
// 前端只提交当前 tab 的 name→value；这里只处理 payload 中出现的 name，
// 并按 type 编码后逐行更新（复刻 PHP setValueAttr）。
func ConfigEdit(c *xf.Context) error {
	if strings.EqualFold(c.Method(), "GET") {
		return response.Success(c, nil)
	}
	var payload map[string]interface{}
	if _, err := c.ReadJSON(&payload); err != nil {
		return response.Fail(c, err.Error())
	}
	if len(payload) == 0 {
		return response.Fail(c, "Parameter can not be empty")
	}

	items, err := sysconfig.All()
	if err != nil {
		return response.Fail(c, err.Error())
	}

	for _, it := range items {
		v, ok := payload[it.Name]
		if !ok {
			continue
		}
		// 后台入口由 Go 路由固定为 /admin，改了会导致前端跳 404；仅允许保持原值。
		if it.Name == "backend_entrance" {
			newVal := strings.TrimSpace(asStr(v))
			if newVal != it.Value {
				if !isBackendEntrance(newVal) {
					return response.Fail(c, "Backend entrance rule")
				}
				return response.Fail(c, "Go 版本暂不支持修改后台入口（当前固定为 "+it.Value+"）")
			}
			continue
		}
		if _, err := dbx.XStmt(db.T("config")).Where(dbx.Eq("id", it.ID)).
			Update(map[string]interface{}{"value": encodeConfigValue(it, v)}); err != nil {
			return response.Fail(c, err.Error())
		}
	}

	sysconfig.Invalidate()
	return response.SuccessMsg(c, "The current page configuration item was updated successfully", nil)
}

// ConfigAdd 新增配置项（POST /admin/routine.Config/add）。
func ConfigAdd(c *xf.Context) error {
	var p map[string]interface{}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	name := strings.TrimSpace(asStr(p["name"]))
	if name == "" {
		return response.Fail(c, "name required")
	}
	typ := strings.TrimSpace(asStr(p["type"]))
	if typ == "" {
		return response.Fail(c, "type required")
	}
	group := strings.TrimSpace(asStr(p["group"]))
	if group == "" {
		return response.Fail(c, "group required")
	}

	item := map[string]interface{}{
		"name":      name,
		"group":     group,
		"title":     asStr(p["title"]),
		"tip":       asStr(p["tip"]),
		"type":      typ,
		"value":     "",
		"rule":      "",
		"extend":    "",
		"allow_del": 1,
		"weigh":     toI64(p["weigh"]),
	}

	// rule：前端是多选数组，DB 里是逗号分隔串。
	switch rv := p["rule"].(type) {
	case []interface{}:
		parts := make([]string, 0, len(rv))
		for _, r := range rv {
			if s := strings.TrimSpace(asStr(r)); s != "" {
				parts = append(parts, s)
			}
		}
		item["rule"] = strings.Join(parts, ",")
	case string:
		item["rule"] = rv
	}

	// content：select/radio/checkbox/selects 的字典数据，前端一行一个 key=value。
	if needContentType[typ] {
		dict := asStr(p["content"])
		if dict == "" {
			dict = asStr(p["dict"])
		}
		if dict == "" {
			item["content"] = nil
		} else if b, err := json.Marshal(parseAttrLines(dict)); err == nil {
			item["content"] = string(b)
		}
	} else {
		item["content"] = nil
	}

	// extend / input_extend：前端一行一个属性，inputExtend 存入 extend.baInputExtend。
	extend := map[string]interface{}{}
	for k, v := range parseAttrLines(asStr(p["extend"])) {
		extend[k] = v
	}
	if ie := parseAttrLines(asStr(p["inputExtend"])); len(ie) > 0 {
		extend["baInputExtend"] = ie
	}
	if len(extend) > 0 {
		if b, err := json.Marshal(extend); err == nil {
			item["extend"] = string(b)
		}
	}

	if err := dbx.XStmt(db.T("config")).Insert(item); err != nil {
		return response.Fail(c, err.Error())
	}
	sysconfig.Invalidate()
	return response.SuccessMsg(c, "Added successfully", nil)
}

// ConfigDel 删除配置项（DELETE /admin/routine.Config/del）。
func ConfigDel(c *xf.Context) error {
	ids := queryIDs(c)
	if len(ids) == 0 {
		return response.Fail(c, "id required")
	}
	if err := dbx.XStmt(db.T("config")).Where(dbx.In("id", ids...)).Delete(&configBean{}); err != nil {
		return response.Fail(c, err.Error())
	}
	sysconfig.Invalidate()
	return response.SuccessMsg(c, "Delete successful", nil)
}

// configBean 仅用于满足 dbx.Delete 的 bean 参数。
type configBean struct{}

// ConfigSendTestMail 发送测试邮件（POST /admin/routine.Config/sendTestMail）。
// 优先用前端提交的表单值（用户可能改了还没保存），缺省回落到库里。
func ConfigSendTestMail(c *xf.Context) error {
	var p map[string]interface{}
	if _, err := c.ReadJSON(&p); err != nil {
		return response.Fail(c, err.Error())
	}
	val := func(name string) string {
		if v, ok := p[name]; ok {
			if s := strings.TrimSpace(asStr(v)); s != "" {
				return s
			}
		}
		return sysconfig.Get(name, "")
	}

	port, _ := strconv.Atoi(val("smtp_port"))
	to := strings.TrimSpace(asStr(p["testMail"]))
	if to == "" {
		return response.Fail(c, "收件邮箱不能为空")
	}

	cfg := mail.Config{
		Host:       val("smtp_server"),
		Port:       port,
		User:       val("smtp_user"),
		Pass:       val("smtp_pass"),
		Encryption: val("smtp_verification"),
		From:       val("smtp_sender_mail"),
		FromName:   val("site_name"),
	}
	subject := "This is a test email-" + sysconfig.Get("site_name", "")
	body := "Congratulations, receiving this email means that your email service has been configured correctly"
	if err := mail.Send(cfg, to, subject, body); err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "Test mail sent successfully~", nil)
}

// ---- 配置值编解码 ----

// decodeConfigValue 复刻 PHP Config::getValueAttr。
func decodeConfigValue(it sysconfig.Item) interface{} {
	if jsonDecodeTypes[it.Type] {
		if it.Value == "" {
			return []interface{}{}
		}
		return decodeJSONValue(it.Value)
	}
	switch it.Type {
	case "switch":
		return it.Value == "1"
	case "editor":
		return htmlDecode(it.Value)
	case "city", "remoteSelects":
		if it.Value == "" {
			return []interface{}{}
		}
		parts := strings.Split(it.Value, ",")
		out := make([]interface{}, 0, len(parts))
		for _, s := range parts {
			out = append(out, s)
		}
		return out
	}
	return it.Value
}

// decodeConfigContent 复刻 PHP Config::getContentAttr：仅字典类配置返回解析后的对象。
func decodeConfigContent(it sysconfig.Item) interface{} {
	if !needContentType[it.Type] || it.Content == "" {
		return map[string]interface{}{}
	}
	v := decodeJSONValue(it.Content)
	if v == nil {
		return map[string]interface{}{}
	}
	return v
}

func decodeExtend(raw string) interface{} {
	m := map[string]interface{}{}
	if raw == "" {
		return m
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m == nil {
		return map[string]interface{}{}
	}
	delete(m, "baInputExtend")
	return m
}

func decodeInputExtend(raw string) interface{} {
	all := map[string]interface{}{}
	if raw == "" {
		return map[string]interface{}{}
	}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		return map[string]interface{}{}
	}
	if v, ok := all["baInputExtend"]; ok {
		return v
	}
	return map[string]interface{}{}
}

// encodeConfigValue 复刻 PHP Config::setValueAttr：把前端值编码成入库字符串。
func encodeConfigValue(it sysconfig.Item, v interface{}) string {
	if jsonDecodeTypes[it.Type] {
		if isEmptyValue(v) {
			return ""
		}
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
		return ""
	}
	switch it.Type {
	case "switch":
		if truthy(v) {
			return "1"
		}
		return "0"
	case "time":
		return asStr(v)
	case "city":
		if arr, ok := v.([]interface{}); ok {
			return joinValues(arr)
		}
		return asStr(v)
	}
	if arr, ok := v.([]interface{}); ok {
		return joinValues(arr)
	}
	return asStr(v)
}

func isEmptyValue(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []interface{}:
		return len(x) == 0
	case map[string]interface{}:
		return len(x) == 0
	}
	return false
}

func truthy(v interface{}) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != "" && x != "0" && !strings.EqualFold(x, "false")
	case json.Number:
		f, _ := x.Float64()
		return f != 0
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	}
	return false
}

func joinValues(arr []interface{}) string {
	parts := make([]string, 0, len(arr))
	for _, v := range arr {
		if s := asStr(v); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ",")
}

func decodeJSONValue(raw string) interface{} {
	if strings.TrimSpace(raw) == "" {
		return []interface{}{}
	}
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	return v
}

// parseKVList 解析 config_group / config_quick_entrance 这种 [{key,value}] 结构。
func parseKVList(raw string) []kvItem {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []kvItem
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// parseAttrLines 复刻 PHP str_attr_to_array：一行一个 attr=value，支持 a.b 嵌套。
func parseAttrLines(s string) map[string]interface{} {
	out := map[string]interface{}{}
	if strings.TrimSpace(s) == "" {
		return out
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		kv := strings.Split(line, "=")
		if len(kv) < 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		raw := strings.TrimSpace(kv[1])
		if key == "" {
			continue
		}
		var val interface{} = raw
		switch {
		case raw == "true":
			val = true
		case raw == "false":
			val = false
		default:
			if f, err := strconv.ParseFloat(raw, 64); err == nil {
				val = f
			}
		}
		if idx := strings.Index(key, "."); idx > 0 && idx < len(key)-1 {
			parent, child := key[:idx], key[idx+1:]
			sub, ok := out[parent].(map[string]interface{})
			if !ok {
				sub = map[string]interface{}{}
				out[parent] = sub
			}
			sub[child] = val
			continue
		}
		out[key] = val
	}
	return out
}

func isBackendEntrance(s string) bool {
	if len(s) < 2 || s[0] != '/' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// routeRemark 复刻 PHP get_route_remark：取 bd_admin_rule 上该控制器的备注。
// 换算与译文表在 auth.RouteRemark（通用 CRUD 列表也用它）。
func routeRemark(name string) string {
	return auth.RouteRemark(name)
}

// htmlDecode 复刻 PHP htmlspecialchars_decode 的常用实体。
func htmlDecode(s string) string {
	if s == "" {
		return ""
	}
	r := strings.NewReplacer(
		"&quot;", `"`,
		"&#039;", "'",
		"&#39;", "'",
		"&lt;", "<",
		"&gt;", ">",
		"&amp;", "&",
	)
	return r.Replace(s)
}
