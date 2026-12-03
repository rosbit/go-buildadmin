package admin

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rosbit/x-fiber"
)

// 数据安全规则页（security.DataRecycle / SensitiveData）的 PHP 对齐件：
//   - 「控制器」下拉数据源：PHP get_controller_list() 扫描 app/admin/controller 目录，
//     键值均为「相对路径.php」（Filesystem::getDirFiles）；Go 镜像无 PHP 源码树，
//     清单按 v2.3.9 源码目录固化于此（tools/gen_seed.js 同期核对）。
//   - controller_as：PHP 在 add/edit 写库前由 controller 派生（表单没有该字段）。
//   - data_fields：敏感规则把字段名数组 + fields([{name,value}]) 重建为 JSON 对象存储，
//     读出时列表拍平、编辑回显保序对象（见 sensitiveData 的 AfterQuery 区分）。

// adminControllerFiles 对应 buildadmin v2.3.9 app/admin/controller 下的全部 .php。
var adminControllerFiles = []string{
	"Ajax.php",
	"Dashboard.php",
	"Index.php",
	"Module.php",
	"auth/Admin.php",
	"auth/AdminLog.php",
	"auth/Group.php",
	"auth/Rule.php",
	"crud/Crud.php",
	"crud/Log.php",
	"routine/AdminInfo.php",
	"routine/Attachment.php",
	"routine/Config.php",
	"security/DataRecycle.php",
	"security/DataRecycleLog.php",
	"security/SensitiveData.php",
	"security/SensitiveDataLog.php",
	"user/Group.php",
	"user/MoneyLog.php",
	"user/Rule.php",
	"user/ScoreLog.php",
	"user/User.php",
}

// 两个规则页各自的排除清单（PHP $outExcludeController，Addon/Terminal 为历史保留项）。
var dataRecycleExclude = []string{
	"Addon.php", "Ajax.php", "Module.php", "Terminal.php", "Dashboard.php", "Index.php",
	"routine/AdminInfo.php", "user/MoneyLog.php", "user/ScoreLog.php",
}

var sensitiveDataExclude = []string{
	"Addon.php", "Ajax.php", "Dashboard.php", "Index.php", "Module.php", "Terminal.php",
	"auth/AdminLog.php", "routine/AdminInfo.php", "routine/Config.php",
	"user/MoneyLog.php", "user/ScoreLog.php",
}

// controllerOptions 返回 PHP $fileList[$name]=$name 形状（JSON 出去是对象，前端 select 直接消费）。
func controllerOptions(exclude []string) map[string]string {
	skip := make(map[string]bool, len(exclude))
	for _, e := range exclude {
		skip[e] = true
	}
	out := make(map[string]string, len(adminControllerFiles))
	for _, name := range adminControllerFiles {
		if !skip[name] {
			out[name] = name
		}
	}
	return out
}

// controllerAs 复刻 PHP DataRecycle::add 的派生链：
// str_ireplace('.php',”) → str_ireplace(['\\','.'],'/') → strtolower。
func controllerAs(controller string) string {
	s := strings.ReplaceAll(strings.ToLower(controller), ".php", "")
	s = strings.ReplaceAll(s, "\\", "/")
	return strings.ReplaceAll(s, ".", "/")
}

// applyControllerAs 写库前补 controller_as；表单没有 controller 时不动。
func applyControllerAs(item map[string]interface{}) {
	v, ok := item["controller"]
	if !ok {
		return
	}
	item["controller_as"] = controllerAs(asStr(v))
}

// SecurityRuleBeforeSave 两个规则表共用（DataRecycle/SensitiveData）的写前钩子。
func SecurityRuleBeforeSave(item map[string]interface{}) error {
	applyControllerAs(item)
	return sensitiveDataBeforeSave(item)
}

// ── SensitiveData.data_fields 处理（PHP 模型 type=array + 控制器拍平/重建）──

type dfPair struct {
	key string
	val string
}

func decodeDataFields(raw string) ([]dfPair, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not an object")
	}
	var out []dfPair
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return nil, err
		}
		var v string
		if err := json.Unmarshal(rawVal, &v); err != nil {
			v = strings.TrimSpace(string(rawVal))
		}
		out = append(out, dfPair{key: key, val: v})
	}
	return out, nil
}

// shapeDataFields：编辑回显保留关联数组；列表拍平为「值优先、空值回退键」的字符串数组。
func shapeDataFields(raw string, isEdit bool) interface{} {
	pairs, err := decodeDataFields(raw)
	if err != nil || len(pairs) == 0 {
		if isEdit {
			// 解析失败也回对象，前端 for...in 不炸。
			return map[string]interface{}{}
		}
		return []string{}
	}
	if isEdit {
		// map 序列化丢字段顺序，编辑回显改为 [{key,value}]？——不能改契约：
		// 前端 requestEdit 用 for...in 重建，顺序影响展示但功能正确，维持对象。
		obj := make(map[string]interface{}, len(pairs))
		for _, p := range pairs {
			obj[p.key] = p.val
		}
		return obj
	}
	arr := make([]string, 0, len(pairs))
	for _, p := range pairs {
		if p.val != "" {
			arr = append(arr, p.val)
		} else {
			arr = append(arr, p.key)
		}
	}
	return arr
}

// SensitiveDataAfterQuery 区分列表/编辑回显两种形状（编辑 GET 路由尾段为 edit）。
func SensitiveDataAfterQuery(c *xf.Context, rows []map[string]interface{}) error {
	isEdit := strings.HasSuffix(c.Path(), "/edit")
	for _, r := range rows {
		if v, ok := r["data_fields"]; ok {
			r["data_fields"] = shapeDataFields(asStr(v), isEdit)
		}
	}
	return nil
}

// sensitiveDataBeforeSave 用 fields（[{name,value}]）重建 data_fields JSON 对象。
// 前端同时提交 data_fields=字段名数组 与 fields=键值对，PHP 以 fields 为准。
func sensitiveDataBeforeSave(item map[string]interface{}) error {
	fieldsRaw, ok := item["fields"]
	if !ok {
		return nil
	}
	delete(item, "fields")
	list, ok := fieldsRaw.([]interface{})
	if !ok {
		return nil
	}
	pairs := make([]dfPair, 0, len(list))
	for _, f := range list {
		m, ok := f.(map[string]interface{})
		if !ok {
			continue
		}
		key := asStr(m["name"])
		if key == "" {
			continue
		}
		pairs = append(pairs, dfPair{key: key, val: asStr(m["value"])})
	}
	if len(pairs) == 0 {
		// PHP 校验过 data_fields require，这里保底不覆盖原值。
		delete(item, "data_fields")
		return nil
	}
	var sb strings.Builder
	sb.WriteByte('{')
	for i, p := range pairs {
		if i > 0 {
			sb.WriteByte(',')
		}
		k, _ := json.Marshal(p.key)
		v, _ := json.Marshal(p.val)
		sb.Write(k)
		sb.WriteByte(':')
		sb.Write(v)
	}
	sb.WriteByte('}')
	item["data_fields"] = sb.String()
	return nil
}

// DataRecycleExtendGET / SensitiveDataExtendGET：GET add/edit 带「控制器」清单（PHP 放在 add 内省权限节点）。
func DataRecycleExtendGET(_ *xf.Context) map[string]interface{} {
	return map[string]interface{}{"controllers": controllerOptions(dataRecycleExclude)}
}

func SensitiveDataExtendGET(_ *xf.Context) map[string]interface{} {
	return map[string]interface{}{"controllers": controllerOptions(sensitiveDataExclude)}
}
