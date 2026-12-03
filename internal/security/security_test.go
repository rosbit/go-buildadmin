package security

import "testing"

func TestLooseEqual(t *testing.T) {
	// PHP != 松散比较：数值等值即相同。触发/不触发两档都要钉住。
	cases := []struct {
		a, b string
		want bool
	}{
		{"enable", "enable", true},
		{"enable", "disable", false},
		{"1", "1.0", true},
		{"2", "3", false},
		{"", "0", false}, // PHP "" == "0" 在 8 以下字符串比较为 false（两串皆非数字走字符串比较）
		{"1abc", "1", false},
	}
	for _, c := range cases {
		if got := looseEqual(c.a, c.b); got != c.want {
			t.Errorf("looseEqual(%q,%q)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestIsIdent(t *testing.T) {
	if isIdent("a b") || isIdent("") || isIdent("t;DROP") {
		t.Error("ident whitelist must reject injections")
	}
	if !isIdent("user_money_log") {
		t.Error("normal column rejected")
	}
}

func TestJsonNoEscape(t *testing.T) {
	s, err := jsonNoEscape(map[string]interface{}{"k": "中文"})
	if err != nil || s != `{"k":"中文"}` {
		t.Fatalf("jsonNoEscape = %q err=%v", s, err)
	}
}
