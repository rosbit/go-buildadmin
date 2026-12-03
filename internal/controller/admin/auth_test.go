package admin

import (
	"encoding/json"
	"reflect"
	"testing"
)

// ruleIDList 的输入形态以 SPA 真实提交为准：web/src/views/backend/auth/group/popupForm.vue
// 交的是 getCheckedKeys()+getHalfCheckedKeys() 的数组，而 x-fiber 的 ReadJSON 开了
// UseNumber，所以数组元素是 json.Number；接口直连调用方也可能交逗号串。
func TestRuleIDList(t *testing.T) {
	cases := []struct {
		name string
		in   interface{}
		want []string
	}{
		{"json.Number 数组", []interface{}{json.Number("1"), json.Number("44")}, []string{"1", "44"}},
		{"字符串数组带空格", []interface{}{" 44 ", "45"}, []string{"44", "45"}},
		{"逗号串", "1,89,77,47", []string{"1", "89", "77", "47"}},
		{"星号", "*", []string{"*"}},
		{"补零归一", []interface{}{json.Number("044")}, []string{"44"}},
		{"非数字丢弃", []interface{}{"abc", ""}, []string{}},
		{"空数组", []interface{}{}, []string{}},
		{"不支持的类型", float64(44), []string{}},
	}
	for _, tc := range cases {
		got := ruleIDList(tc.in)
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// toI64 只按十进制解析。json.Number.Int64() 与 fmt.Sscan 都是 base 0，
// 前导零会走八进制（"044"→36）、"0x10" 会走十六进制（→16），而 PHP 的
// in_array/array_diff 对数字串一律按十进制比较，权限 id 拼错就是配错权限。
func TestToI64DecimalOnly(t *testing.T) {
	cases := []struct {
		in   interface{}
		want int64
	}{
		{json.Number("044"), 44},
		{json.Number("0x10"), 0},
		{json.Number("44"), 44},
		{" 44 ", 44},
		{"44abc", 0},
		{"*", 0},
		{float64(44.9), 44},
	}
	for _, tc := range cases {
		if got := toI64(tc.in); got != tc.want {
			t.Errorf("toI64(%#v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// diffIDs 对应 PHP 的 array_diff：保留 a 的顺序与重复项，只按值比较。
func TestDiffIDs(t *testing.T) {
	if got := diffIDs([]string{"*", "1"}, []string{"1"}); !reflect.DeepEqual(got, []string{"*"}) {
		t.Errorf("超管的 owned 是 [\"*\"]，不该被 checked 抵掉: %q", got)
	}
	if got := diffIDs([]string{"1", "2", "2"}, []string{}); !reflect.DeepEqual(got, []string{"1", "2", "2"}) {
		t.Errorf("空 b 应原样返回: %q", got)
	}
	if got := diffIDs([]string{"1", "2"}, []string{"1", "2"}); len(got) != 0 {
		t.Errorf("完全相同时应为空: %q", got)
	}
}
