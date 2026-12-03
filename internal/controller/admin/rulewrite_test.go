package admin

import "testing"

// appendRuleToRulesStr 对应 PHP Rule::add 里的
// `if (in_array($data['pid'], $rules) && !in_array($this->model->id, $rules))`。
// 传值取自 bd_admin_group.rules 的真实形态：逗号串、BuildAdmin 会写成带尾逗号的形式。
// rules='*' 的超管分组由 SQL 条件排除，不会走到这里。
func TestAppendRuleToRulesStr(t *testing.T) {
	cases := []struct {
		name   string
		rules  string
		pid    int64
		newID  int64
		want   string
		wantOK bool
	}{
		{"已拥有父级=追加", "138,139,140,", 139, 709, "138,139,140,709", true},
		{"没有父级=不动", "138,139,", 999, 709, "138,139", false},
		{"已有这条节点=不重复追加", "138,139,709,", 139, 709, "138,139,709", false},
		{"空分组=不动", "", 139, 709, "", false},
		{"父级是首项=追加", "138,139,", 138, 709, "138,139,709", true},
		{"父级是末项=追加", "138,139,", 139, 709, "138,139,709", true},
	}
	for _, c := range cases {
		got, ok := appendRuleToRulesStr(c.rules, c.pid, c.newID)
		if got != c.want || ok != c.wantOK {
			t.Errorf("%s: got (%q,%v), want (%q,%v)", c.name, got, ok, c.want, c.wantOK)
		}
	}
}
