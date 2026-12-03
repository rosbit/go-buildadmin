package auth

import "testing"

// withSelf 是 PHP `$adminIds[] = $this->auth->id; array_unique(...)` 的直译。
// 关键在于「自己恒在范围里」：管不住任何分组时，数据范围不等于空，而是等于自己那一行。
func TestWithSelf(t *testing.T) {
	cases := []struct {
		name string
		ids  []int64
		self int64
		want []int64
	}{
		{"无管得着的分组=只剩自己", nil, 7, []int64{7}},
		{"自己不在分组里=追加到末尾", []int64{3, 4}, 7, []int64{3, 4, 7}},
		{"自己已在分组里=去重", []int64{3, 7, 4}, 7, []int64{3, 7, 4}},
		{"分组内重复 uid 也去重", []int64{3, 3, 4}, 7, []int64{3, 4, 7}},
	}
	for _, c := range cases {
		got := withSelf(c.ids, c.self)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: got %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}

// 超管拿到 nil=「不加限制」，非超管哪怕什么都没有也拿到含自己的非空集合。
// 这两个分支在调用点分别是「不拼 WHERE」和「只看得见自己」，不能混。
func TestDataLimitAdminIDsSuperAdminUnrestricted(t *testing.T) {
	if got := DataLimitAdminIDs(&CurrentAdmin{ID: 1, Super: true}, GroupAuthMethod); got != nil {
		t.Errorf("超管应不加限制，got %v", got)
	}
	if got := DataLimitAdminIDs(nil, GroupAuthMethod); got != nil {
		t.Errorf("未登录应不加限制(由调用层拦下)，got %v", got)
	}
}
