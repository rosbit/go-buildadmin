package admin

import "testing"

// ajax 的表名助手是纯函数（前缀作参数传入），测试不依赖 config.C。
const testPrefix = "ba_"

func TestAjaxFullTableName(t *testing.T) {
	// getTableList 回传的是剥掉前缀的短名，下拉再按当前前缀补回全名。
	for in, want := range map[string]string{
		"user":      testPrefix + "user",
		"ba_user":   "ba_user", // 已是全名（当前前缀）不重复加
		" BA_user ": "ba_user", // 前缀大小写无关地剥掉后再补（同 PHP preg_replace('/^ba_/i')）
		"other_tbl": "ba_other_tbl",
	} {
		if got := ajaxFullTableName(in, testPrefix); got != want {
			t.Errorf("ajaxFullTableName(%q) = %q, want %q", in, got, want)
		}
	}

	if got := ajaxFullTableName("ba_user", ""); got != "ba_user" {
		t.Errorf("empty prefix must keep name: %q", got)
	}
}

func TestAjaxMaskDBName(t *testing.T) {
	// 期望值按 PHP substr_replace($db, '****', 1, strlen($db) > 4 ? 2 : 1) 手算。
	cases := map[string]string{
		"":           "",
		"a":          "a****",
		"ab":         "a****",
		"abc":        "a****c",
		"1234":       "1****34",
		"12345":      "1****45",
		"cyjm_admin": "c****m_admin",
	}
	for in, want := range cases {
		if got := ajaxMaskDBName(in); got != want {
			t.Errorf("ajaxMaskDBName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAjaxPrefixHelpers(t *testing.T) {
	if got := ajaxStripPrefix("ba_admin_group", testPrefix); got != "admin_group" {
		t.Errorf("strip = %q", got)
	}
	if got := ajaxStripPrefix("other_table", testPrefix); got != "other_table" {
		t.Errorf("non-prefixed table changed: %q", got)
	}
	if got := ajaxStripPrefix("ba_x", ""); got != "ba_x" {
		t.Errorf("empty prefix should not strip: %q", got)
	}
	if !ajaxHasPrefix("anything", "") {
		t.Error("empty prefix must match every table (PHP /^/i)")
	}
	if ajaxHasPrefix("other", testPrefix) {
		t.Error("other must not match ba_ prefix")
	}
}

func TestAjaxQuickMatch(t *testing.T) {
	if !ajaxQuickMatch("CMS", "ba_cms_content") {
		t.Error("match must be case-insensitive")
	}
	if ajaxQuickMatch("nomatch", "ba_cms_content") {
		t.Error("unexpected match")
	}
	// 半个正则不能 panic，退回子串匹配后与 PHP 的 preg_match 失败一样判否。
	if ajaxQuickMatch("cms(", "ba_cms_content") {
		t.Error("invalid pattern should not match")
	}
}
