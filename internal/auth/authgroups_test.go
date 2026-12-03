package auth

import "testing"

// hasExtraAuth 就是 PHP 的 array_diff($rules, $groupRules) 非空：
// 权限相同算同级（管不住），是自己的真子集才算下级（有额外权限才管得住）。
func TestHasExtraAuth(t *testing.T) {
	cases := []struct {
		name       string
		owned      []string
		groupRules []string
		want       bool
	}{
		{"权限完全相同=同级", []string{"1", "2", "3"}, []string{"1", "2", "3"}, false},
		{"分组是自己子集=下级", []string{"1", "2", "3"}, []string{"1", "2"}, true},
		{"分组含自己没有的节点(真实链路上由子集检查先拦下)", []string{"1", "2"}, []string{"1", "9"}, true},
		{"自己无额外节点", []string{"1"}, []string{"1"}, false},
		{"空分组", []string{"1"}, []string{}, true},
	}
	for _, c := range cases {
		if got := hasExtraAuth(c.owned, c.groupRules); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
