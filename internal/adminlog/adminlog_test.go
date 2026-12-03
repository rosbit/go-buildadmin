package adminlog

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"go-buildadmin/internal/config"
)

// TestRulePath 覆盖 URL → 规则名的换算。规则名同时决定「忽略名单」判定与标题查库的 key，
// 期望值全部取自线上 ba_admin_log 的 url 列形态。
func TestRulePath(t *testing.T) {
	cases := []struct {
		path   string
		want   string
		wantOK bool
	}{
		{"/admin/auth.Admin/add", "auth/Admin/add", true},
		{"/admin/cms.Content/del", "cms/Content/del", true},
		{"/admin/Index/login", "Index/login", true},
		{"/admin/cms.Common/loadlang", "cms/Common/loadlang", true},
		// ueditor 兼容前缀（router.go 注册的 /index.php 变体）
		{"/index.php/admin/ueditor/init", "ueditor/init", true},
		// 首段没有点号：单级控制器
		{"/admin/Dashboard/index", "Dashboard/index", true},
		// 非后台路径一律不记（前台 api、静态资源、健康检查）
		{"/api/website.Site/index", "", false},
		{"/storage/cms/2026/a.png", "", false},
		{"/health", "", false},
		// 没有 action 段不是合法后台路由
		{"/admin/cms.Content", "", false},
		{"/admin/", "", false},
		// 尾斜杠不影响判定
		{"/admin/cms.Content/edit/", "cms/Content/edit", true},
	}
	for _, tc := range cases {
		got, ok := rulePath(tc.path)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("rulePath(%q) = (%q, %v), want (%q, %v)", tc.path, got, ok, tc.want, tc.wantOK)
		}
	}
}

// TestIgnored 对应 PHP AdminLog::$urlIgnoreRegex 那一项 '/^(.*)\/(select|index|logout)$/i'。
func TestIgnored(t *testing.T) {
	ignored := []string{"auth.AdminLog/index", "user.Rule/select", "Index/logout", "auth.Admin/index"}
	recorded := []string{"auth.Admin/add", "auth.Admin/edit", "cms.Content/del", "Index/login", "Ajax/upload"}
	for _, p := range ignored {
		if !ignoreRe.MatchString(p) {
			t.Errorf("%s 应被 PHP 的忽略名单挡掉", p)
		}
	}
	for _, p := range recorded {
		if ignoreRe.MatchString(p) {
			t.Errorf("%s 不该被忽略（PHP 会记这笔）", p)
		}
	}
}

// TestBuildTitle 期望值取自线上 ba_admin_log 的真实行：
// 栏目管理-编辑 / 未知(loadlang) / 未知(clearcache)。
func TestBuildTitle(t *testing.T) {
	cases := []struct {
		name            string
		controllerTitle string
		pathTitle       string
		action          string
		want            string
	}{
		{"控制器+动作", "栏目管理", "编辑", "edit", "栏目管理-编辑"},
		{"只有动作", "", "删除", "del", "删除"},
		{"都没有→未知(小写动作)", "", "", "loadlang", "未知(loadlang)"},
		{"动作大写也小写化", "", "", "clearCache", "未知(clearcache)"},
		{"控制器有动作无", "文章内容", "", "copy", "文章内容-未知(copy)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildTitle(tc.controllerTitle, tc.pathTitle, tc.action); got != tc.want {
				t.Errorf("buildTitle(%q,%q,%q) = %q, want %q", tc.controllerTitle, tc.pathTitle, tc.action, got, tc.want)
			}
		})
	}
}

// TestPhpFilterString = trim → strip_tags → htmlspecialchars（默认 ENT_QUOTES）。
func TestPhpFilterString(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  abc ", "abc"},
		{"a<b>c", "ac"},       // strip_tags 吃掉 <b>
		{"1 < 2", "1 &lt; 2"}, // 无配对的 < 留下后转义（PHP 会吞掉，日志无害）
		{`say "hi" & 'ok'`, "say &quot;hi&quot; &amp; &#039;ok&#039;"},
		{"&lt;script&gt;", "&amp;lt;script&amp;gt;"}, // 已转义的值再转一次，与 PHP 一致
		{"中文 名字", "中文 名字"},
	}
	for _, tc := range cases {
		if got := phpFilterString(tc.in); got != tc.want {
			t.Errorf("phpFilterString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestFilterParams 覆盖脱敏键与递归：线上登录行的 data 形如
// {"username":"admin","password":"***","keep":"1","captchaId":"...","captchaInfo":"..."}。
func TestFilterParams(t *testing.T) {
	in := map[string]interface{}{
		"username":      " admin ",
		"password":      "secret",
		"salt":          "abc",
		"token":         "uuid-here",
		"refresh_token": "x",
		"keep":          "",
		"nums":          []string{"60", "61"},
		"nested": map[string]interface{}{
			"password": "inner",
			"name":     "n<b>m",
		},
	}
	got := filterParams(in)
	if got["password"] != "***" || got["salt"] != "***" || got["token"] != "***" || got["refresh_token"] != "***" {
		t.Fatalf("password/salt/token 命中的 key 都应脱敏: %v", got)
	}
	if got["username"] != "admin" {
		t.Errorf("username 应被 trim: %v", got["username"])
	}
	if got["keep"] != "" {
		t.Errorf("空值应保持空串: %q", got["keep"])
	}
	if arr, ok := got["nums"].([]interface{}); !ok || len(arr) != 2 || arr[0] != "60" {
		t.Errorf("数组值应逐项过滤: %#v", got["nums"])
	}
	nested, ok := got["nested"].(map[string]interface{})
	if !ok || nested["password"] != "***" || nested["name"] != "nm" {
		t.Errorf("嵌套对象应递归脱敏+过滤: %#v", got["nested"])
	}
}

// TestPutParam 对齐 PHP 的 ids[] 形状（线上行：{"ids":["9","8"]}，单个也是数组）。
func TestPutParam(t *testing.T) {
	cases := []struct {
		name  string
		calls [][]string // {rawKey, v1, v2...} 模拟同一请求里的多个参数
		want  string
	}{
		{"裸键单值", [][]string{{"username", "admin"}}, `"username":"admin"`},
		{"带括号单值仍是数组", [][]string{{"ids[]", "1"}}, `"ids":["1"]`},
		{"带括号多值", [][]string{{"ids[]", "9", "8"}}, `"ids":["9","8"]`},
		{"裸键重复", [][]string{{"tag", "a", "b"}}, `"tag":["a","b"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := map[string]interface{}{}
			for _, call := range tc.calls {
				putParam(out, call[0], call[1:])
			}
			data, err := jsonForLog(out)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(data, tc.want) {
				t.Errorf("json = %s, 期望包含 %s", data, tc.want)
			}
		})
	}
}

// TestJsonForLog 验证与 PHP json_encode 的两处口径：不转义 <>& 与 /，中文按原样存。
func TestJsonForLog(t *testing.T) {
	got, err := jsonForLog(map[string]interface{}{"html": "<p>a&b</p>", "name": "新闻", "n": 3})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "\\u003c") || strings.Contains(got, "\\u65b0") {
		t.Errorf("不应出现 Go 默认的 HTML/unicode 转义: %s", got)
	}
	if !strings.Contains(got, `"n":3`) {
		t.Errorf("数字不应带引号或小数点: %s", got)
	}
	if !strings.Contains(got, "新闻") {
		t.Errorf("中文应原样存: %s", got)
	}
}

func TestCutBytes(t *testing.T) {
	if got := cutBytes("abc", 10); got != "abc" {
		t.Errorf("短于上限应原样: %q", got)
	}
	// 中文按 3 字节：「ab字」的第 4 字节落在「字」中间，应退到边界只剩 "ab"。
	s := "ab字"
	if got := cutBytes(s, 4); got != "ab" {
		t.Errorf("应退到完整 rune 边界: %q len=%d", got, len(got))
	}
	if got := cutBytes(s, 5); got != s {
		t.Errorf("恰好到上限应完整保留: %q", got)
	}
}

// TestMiddlewarePassesThrough 回归中间件不改写正常响应：PHP 的 AdminLog 在 $next() 之后记账，
// 业务响应必须先原样产出。「该不该记」由 TestRulePath / TestIgnored 分别把住。
func TestMiddlewarePassesThrough(t *testing.T) {
	old := config.C
	config.C = &config.Config{}
	defer func() { config.C = old }()

	app := fiber.New()
	var hits int
	app.Use(Middleware())
	handler := func(c fiber.Ctx) error {
		hits++
		return c.SendString("ok")
	}
	app.Add([]string{fiber.MethodGet, fiber.MethodPost, fiber.MethodDelete}, "/*", handler)

	skipped := [][2]string{
		{fiber.MethodGet, "/admin/cms.Content/del"},    // 只记 POST/DELETE
		{fiber.MethodPost, "/api/website.Site/index"},  // 前台 api 不在 admin 应用
		{fiber.MethodDelete, "/health"},                // 同上
		{fiber.MethodPost, "/admin/cms.Content/index"}, // PHP 忽略名单：index
		{fiber.MethodPost, "/admin/user.Rule/select"},  // PHP 忽略名单：select
		{fiber.MethodPost, "/admin/Index/logout"},      // PHP 忽略名单：logout
		{fiber.MethodPost, "/admin/cms.ContentSort"},   // 没有 action 段
	}
	for _, tc := range skipped {
		req := httptest.NewRequest(tc[0], tc[1], nil)
		resp, err := app.Test(req)
		if err != nil || resp.StatusCode != 200 {
			t.Errorf("%s %s 应直达处理器且不被记账: err=%v status=%d", tc[0], tc[1], err, resp.StatusCode)
		}
	}
	if hits != len(skipped) {
		t.Errorf("处理器应每个用例执行一次，got %d want %d", hits, len(skipped))
	}
}
