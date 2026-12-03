// Command smoke 是 go-buildadmin 的接口冒烟与结构基线比对工具。
//
// 思路来自 go-yeast-admin/tools/api_health_check.py：只比「结构」（键集/类型/条数），
// 不比具体值——时间戳、ID、URL 天然不同，比值只会产生噪声。
//
// 用法：
//
//	# 1) 冒烟：跑全部关键端点并断言骨架（本地或线上 Go）
//	go run ./tools/smoke -base http://127.0.0.1:8100 -user admin -pass 123456
//
//	# 2) 记录基线（PHP 双跑时指向 PHP 端，注意 PHP 需 /index.php 前缀自行拼进 -base）
//	go run ./tools/smoke -base http://php-host -user admin -pass xxx -record php_baseline.json
//
//	# 3) 拿基线比对（返回 MISSING/EXTRA/TYPE_MISMATCH 报告）
//	go run ./tools/smoke -base http://127.0.0.1:8100 ... -compare php_baseline.json
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type check struct {
	name   string                 // 报告名
	method string                 // GET/POST
	path   string                 // 相对 base 的路径
	body   map[string]interface{} // POST JSON（nil=无体）
	token  string                 // 需要的登录态（admin/member，空=匿名）
	// 断言：响应 JSON 点路径必须存在且等于给定值（"" 仅断言存在）
	assert map[string]string
	// 断言顶层业务码（默认 1）
	code int
}

func main() {
	base := flag.String("base", "http://127.0.0.1:8100", "目标服务地址")
	user := flag.String("user", "admin", "后台管理员账号")
	pass := flag.String("pass", "123456", "后台管理员密码")
	record := flag.String("record", "", "把各端点响应结构写入该 JSON 基线文件")
	compare := flag.String("compare", "", "与该基线 JSON 比对")
	flag.Parse()

	client := &http.Client{Timeout: 15 * time.Second}
	adminTok := login(client, *base, *user, *pass)
	if adminTok == "" {
		fmt.Println("FAIL: 后台登录失败，无法继续")
		os.Exit(1)
	}
	fmt.Printf("登录成功，token=%s...\n", adminTok[:8])

	checks := buildChecks(adminTok)
	failed := 0
	structs := map[string]interface{}{}
	baseline := loadBaseline(*compare)

	for _, ck := range checks {
		code, body := do(client, ck, *base)
		var parsed interface{}
		if err := json.Unmarshal(body, &parsed); err != nil {
			fmt.Printf("FAIL %-34s 非 JSON 响应 (HTTP %d)\n", ck.name, code)
			failed++
			continue
		}
		structs[ck.name] = shape(parsed)
		if ck.code != 0 && !codeIs(parsed, ck.code) {
			fmt.Printf("FAIL %-34s 业务码非 %d: %s\n", ck.name, ck.code, trim(body))
			failed++
			continue
		}
		bad := false
		for p, want := range ck.assert {
			got, ok := dig(parsed, p)
			if !ok {
				fmt.Printf("FAIL %-34s 缺路径 %s\n", ck.name, p)
				bad = true
				continue
			}
			if want != "" && got != want {
				fmt.Printf("FAIL %-34s %s=%v 期望 %s\n", ck.name, p, got, want)
				bad = true
			}
		}
		if bad {
			failed++
			continue
		}
		if *compare != "" {
			if diffs := diffShape(baseline[ck.name], structs[ck.name], ""); len(diffs) > 0 && !okDiff(diffs, ck.name) {
				continue // okDiff 已打印
			}
		}
		fmt.Printf("PASS %-34s\n", ck.name)
	}

	if *record != "" {
		b, _ := json.MarshalIndent(structs, "", "  ")
		if err := os.WriteFile(*record, b, 0o644); err != nil {
			fmt.Println("写基线失败:", err)
			os.Exit(1)
		}
		fmt.Printf("\n基线已写入 %s（%d 个端点）\n", *record, len(structs))
	}
	fmt.Printf("\n== 冒烟完成：%d 个端点，失败 %d ==\n", len(checks), failed)
	if failed > 0 {
		os.Exit(1)
	}
}

// okDiff 打印结构差异并返回是否“无差异”。
func okDiff(diffs []string, name string) bool {
	for _, d := range diffs {
		fmt.Printf("DIFF %-34s %s\n", name, d)
	}
	return false
}

func buildChecks(tok string) []check {
	mustList := map[string]string{"data.list": "", "data.total": "", "code": "1"}
	return []check{
		{name: "health", method: "GET", path: "/health", assert: map[string]string{"data.status": "ok"}},
		{name: "admin.init", method: "GET", path: "/admin/Index/index", token: tok,
			assert: map[string]string{"data.adminInfo.id": "", "data.menus": "", "data.siteConfig.siteName": "", "data.terminal": ""}},
		{name: "admin.init.303", method: "GET", path: "/admin/Index/index", code: 303,
			assert: map[string]string{"data.type": "need login"}},
		{name: "auth.admin.index", method: "GET", path: "/admin/auth.Admin/index", token: tok, assert: mustList},
		{name: "auth.group.index", method: "GET", path: "/admin/auth.Group/index", token: tok, assert: map[string]string{"data.list": "", "data.group": ""}},
		{name: "auth.group.select", method: "GET", path: "/admin/auth.Group/select", token: tok, assert: map[string]string{"data.options": ""}},
		{name: "auth.rule.index", method: "GET", path: "/admin/auth.Rule/index", token: tok, assert: mustList},
		{name: "auth.rule.select", method: "GET", path: "/admin/auth.Rule/select", token: tok, assert: map[string]string{"data.options": ""}},
		{name: "auth.adminlog.index", method: "GET", path: "/admin/auth.AdminLog/index", token: tok, assert: mustList},
		{name: "routine.config.index", method: "GET", path: "/admin/routine.Config/index", token: tok,
			assert: map[string]string{"data.list": "", "data.configGroup": "", "data.quickEntrance": ""}},
		{name: "routine.attachment.index", method: "GET", path: "/admin/routine.Attachment/index", token: tok, assert: mustList},
		{name: "routine.admininfo.index", method: "GET", path: "/admin/routine.AdminInfo/index", token: tok, assert: map[string]string{"data.info": ""}},
		{name: "user.user.index", method: "GET", path: "/admin/user.User/index", token: tok, assert: mustList},
		{name: "user.group.index", method: "GET", path: "/admin/user.Group/index", token: tok, assert: mustList},
		{name: "user.rule.index", method: "GET", path: "/admin/user.Rule/index", token: tok, assert: map[string]string{"data.list": "", "data.remark": ""}}, // PHP 原版此页无 total（树全量返回）
		{name: "user.moneylog.index", method: "GET", path: "/admin/user.MoneyLog/index", token: tok, assert: mustList},
		{name: "user.scorelog.index", method: "GET", path: "/admin/user.ScoreLog/index", token: tok, assert: mustList},
		{name: "security.datarecycle.index", method: "GET", path: "/admin/security.DataRecycle/index", token: tok, assert: mustList},
		{name: "security.recyclelog.index", method: "GET", path: "/admin/security.DataRecycleLog/index", token: tok, assert: mustList},
		{name: "security.sensitive.index", method: "GET", path: "/admin/security.SensitiveData/index", token: tok, assert: mustList},
		{name: "security.sensitivedatalog.index", method: "GET", path: "/admin/security.SensitiveDataLog/index", token: tok, assert: mustList},
		{name: "crud.log.index", method: "GET", path: "/admin/crud.Log/index", token: tok, assert: mustList},
		{name: "dashboard.index", method: "GET", path: "/admin/Dashboard/index", token: tok, assert: map[string]string{"data.remark": ""}},
		{name: "ajax.area", method: "GET", path: "/admin/ajax/area", token: tok, assert: map[string]string{"data": ""}},
		{name: "ajax.tablelist", method: "GET", path: "/admin/ajax/getTableList", token: tok, assert: map[string]string{"data": ""}},
		{name: "api.index", method: "GET", path: "/api/index/index", assert: map[string]string{"data.site": "", "data.openMemberCenter": ""}},
		{name: "api.checkin.get", method: "GET", path: "/api/user/checkIn", assert: map[string]string{"data": ""}},
		{name: "api.common.click", method: "GET", path: "/api/common/clickCaptcha?id=smoke-1", assert: map[string]string{"data.base64": ""}},
	}
}

// login 失败时把服务端 msg 透出（常见：captcha.enable=true 需先在配置关闭或走前端登录）。
func login(client *http.Client, base, user, pass string) string {
	body, _ := json.Marshal(map[string]interface{}{"username": user, "password": pass, "keep": true})
	resp, err := client.Post(base+"/admin/Index/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out struct {
		Code int `json:"code"`
		Data struct {
			UserInfo struct {
				Token string `json:"token"`
			} `json:"userInfo"`
		} `json:"data"`
	}
	var probe struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(b, &out) != nil || out.Code != 1 {
		if json.Unmarshal(b, &probe) == nil && probe.Msg != "" {
			fmt.Println("登录失败原因:", probe.Msg)
		}
		return ""
	}
	return out.Data.UserInfo.Token
}

func do(client *http.Client, ck check, base string) (int, []byte) {
	var rd io.Reader
	if ck.body != nil {
		b, _ := json.Marshal(ck.body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(ck.method, base+ck.path, rd)
	if ck.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if ck.token != "" {
		req.Header.Set("batoken", ck.token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func codeIs(v interface{}, want int) bool {
	c, ok := dig(v, "code")
	return ok && fmt.Sprint(c) == fmt.Sprint(want)
}

// dig 按 "data.list" 点路径取值（对象键名含 . 时不保证，本项目键名不含点）。
func dig(v interface{}, path string) (string, bool) {
	cur := v
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]interface{})
		if !ok {
			return "", false
		}
		cur, ok = m[seg]
		if !ok {
			return "", false
		}
	}
	if cur == nil {
		return "", true
	}
	return fmt.Sprint(cur), true
}

// ── 结构提取与比对 ──

// shape 把 JSON 值转结构签名：对象→{k:shape}, 数组→[shape(first)], 标量→类型名。
func shape(v interface{}) interface{} {
	switch x := v.(type) {
	case map[string]interface{}:
		out := map[string]interface{}{}
		for k, val := range x {
			out[k] = shape(val)
		}
		return out
	case []interface{}:
		if len(x) == 0 {
			return "[]empty"
		}
		return []interface{}{shape(x[0])}
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "bool"
	case json.Number:
		return "number"
	case float64:
		return "number"
	}
	return "unknown"
}

func diffShape(a, b interface{}, pfx string) []string {
	am, aok := a.(map[string]interface{})
	bm, bok := b.(map[string]interface{})
	if !aok || !bok {
		if fmt.Sprint(a) != fmt.Sprint(b) {
			return []string{pfx + ": " + fmt.Sprint(a) + " vs " + fmt.Sprint(b)}
		}
		return nil
	}
	var out []string
	keys := map[string]bool{}
	for k := range am {
		keys[k] = true
	}
	for k := range bm {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		av, aok := am[k]
		bv, bok := bm[k]
		switch {
		case !bok:
			out = append(out, fmt.Sprintf("MISSING_KEY %s%s (基线有, 当前无)", pfx, k))
		case !aok:
			out = append(out, fmt.Sprintf("EXTRA_KEY   %s%s", pfx, k))
		default:
			out = append(out, diffShape(av, bv, pfx+k+".")...)
		}
	}
	return out
}

func loadBaseline(path string) map[string]interface{} {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Println("读基线失败:", err)
		os.Exit(1)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(b, &out); err != nil {
		fmt.Println("基线 JSON 损坏:", err)
		os.Exit(1)
	}
	return out
}

func trim(b []byte) string {
	s := string(b)
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}
