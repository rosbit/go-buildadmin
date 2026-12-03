package auth

import (
	"fmt"
	"reflect"
	"testing"
)

// 入参形状取 VisibleRules 的实际出口：MySQL 驱动 tinyint 扫成 int64、varchar 扫成 string/[]byte，
// 两种形态都要按 PHP !empty() 判定（未命中时保持原类型原值，JSON 输出 0/1）。
func TestApplyMenuKeepalive(t *testing.T) {
	cases := []struct {
		name string
		rows []map[string]interface{}
		want []string
	}{
		{"开启缓存换成规则 name",
			[]map[string]interface{}{{"keepalive": "1", "name": "cms/Content"}},
			[]string{"cms/Content"}},
		{"关闭缓存保持原值（SPA 的 typeof string 判定不成立）",
			[]map[string]interface{}{{"keepalive": "0", "name": "cms/Content"}},
			[]string{"0"}},
		{"空值同样保持原样",
			[]map[string]interface{}{{"keepalive": "", "name": "cms/Content"}},
			[]string{""}},
		// MySQL tinyint 经 map 扫描是 int64（normalizeRow 只处理 []byte），必须覆盖数字形态。
		{"数字 1 换成 name",
			[]map[string]interface{}{{"keepalive": int64(1), "name": "cms/Content"}},
			[]string{"cms/Content"}},
		{"数字 0 保持原值",
			[]map[string]interface{}{{"keepalive": int64(0), "name": "cms/Content"}},
			[]string{"0"}},
	}
	for _, c := range cases {
		got := applyMenuKeepalive(c.rows)
		var out []string
		for _, r := range got {
			out = append(out, fmt.Sprint(r["keepalive"]))
		}
		if !reflect.DeepEqual(out, c.want) {
			t.Errorf("%s: got %v want %v", c.name, out, c.want)
		}
	}
}

// 注意：这个替换只能待在 Menus 里。权限规则列表（auth.Rule/index）走 VisibleRules 的原始行，
// keepalive 要保持 0/1 才能喂给列表那一列的 switch 渲染。
