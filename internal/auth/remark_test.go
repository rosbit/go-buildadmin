package auth

import (
	"strings"
	"testing"
)

// 输入一律取 SPA 真实请求路径（web/src/api/backend/**.ts 里的 /admin/<Module>.<Controller>/），
// 大小写保持 URL 原样：命中库靠的是 MySQL 不分大小写的排序规则，与 PHP 同一条路。
func TestRouteNameFromPath(t *testing.T) {
	cases := []struct{ path, want string }{
		{"/admin/routine.Attachment/index", "routine/Attachment"},
		{"/admin/security.DataRecycle/index", "security/DataRecycle"},
		{"/admin/security.SensitiveData/index", "security/SensitiveData"},
		{"/admin/auth.Group/index", "auth/Group"},
		{"/admin/cms.Wiki/index", "cms/Wiki"},
		{"/admin/cms.ContentSort/edit", "cms/ContentSort"},
		{"/admin/Index/index", "Index"},
		{"/health", ""},
		{"/admin/", ""},
	}
	for _, tc := range cases {
		if got := RouteNameFromPath(tc.path); got != tc.want {
			t.Errorf("RouteNameFromPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// remarkLangKeys 的键必须小写：name 来自 URL（大小写随前端），查表前会 ToLower，
// 写成 camelCase 的键永远查不到，横幅会退回成占位键。
func TestRemarkLangKeysAreLowercase(t *testing.T) {
	for k := range remarkLangKeys {
		if k != strings.ToLower(k) {
			t.Errorf("remarkLangKeys 的键 %q 不是小写，查表会落空", k)
		}
	}
}
