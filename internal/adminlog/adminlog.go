// Package adminlog 复刻 PHP 的后台操作记账：
// app/common/middleware/AdminLog.php（POST/DELETE 且 buildadmin.auto_write_admin_log 时写一笔）
// + app/admin/model/AdminLog.php::record（忽略名单、参数脱敏、按规则表取标题）。
//
// Go 侧此前只注册了 auth.AdminLog 的只读列表（router.go），后台写操作一条都不落库，
// 「操作记录」页自迁移起就是空的——本包补上写入侧。
package adminlog

import (
	"bytes"
	"encoding/json"
	"log"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/rosbit/dbx"
	"github.com/valyala/fasthttp"

	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
)

// 文案取自 PHP 语言包（Go 无服务端多语言，按线上 zh-cn 写死，与 a7c60b1 同一口径）：
// app/admin/lang/zh-cn.php 的 'Unknown' => '未知'、zh-cn/index.php 的 'Login' => '登录'、
// zh-cn/ajax.php 的 'upload' => '上传文件'。
const (
	unknownText = "未知"

	// TitleLogin 供控制器 Login 指定标题，对应 PHP Index::login 的 setTitle(__('Login'))。
	// 线上 ba_admin_log 里 43 条登录记录的 title 就是「登录」（另有 3 条验证码/校验阶段就失败的
	// 「未知(login)」，因为 PHP 的 setTitle 在那两道检查之后）。
	TitleLogin = "登录"
	// TitleUpload 对应 PHP Ajax::upload 的 setTitle(__('upload'))。
	TitleUpload = "上传文件"
)

const (
	// 两处截断长度来自 PHP record()：url substr 1500、useragent substr 255。
	urlMax = 1500
	uaMax  = 255
)

// ignoreRe 是 PHP AdminLog::$urlIgnoreRegex 的唯一一项 '/^(.*)\/(select|index|logout)$/i'：
// select=远程下拉数据源、index=列表、logout=退出，PHP 认为它们不算「操作」。
var ignoreRe = regexp.MustCompile(`(?i)/(select|index|logout)$`)

// desensRe 对应 PHP AdminLog::$desensitizationRegex 的 '/(password|salt|token)/i'（按参数 key 命中，值换成 ***）。
var desensRe = regexp.MustCompile(`(?i)(password|salt|token)`)

// 请求上下文键：控制器自定义标题（对应 PHP AdminLog::$title）。
const titleKey = "admin_log_title"

// htmlEscaper = PHP htmlspecialchars（默认 ENT_QUOTES）的五项。
// Replacer 是同步替换，不会把 &lt; 里的 & 二次转义。
var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#039;")

// tagRe 近似 PHP strip_tags：丢掉 <...> 整段。
// 差异仅在「只有 < 没有 >」的病态输入（PHP 会把后面全吞掉，这里留下一个 <，随后转义成 &lt;），
// 对日志正文无害。
var tagRe = regexp.MustCompile(`<[^>]*>`)

// SetTitle 对应 PHP AdminLog::instance()->setTitle(...)：控制器指定本请求的日志标题。
// 必须在响应写出前调用（中间件在 c.Next() 之后记账）。
func SetTitle(c fiber.Ctx, title string) {
	if title == "" {
		return
	}
	c.Locals(titleKey, title)
}

// Middleware 返回记账中间件，需注册在鉴权中间件之后，否则取不到当前管理员。
// PHP 的 AdminLog 只挂在 admin 应用上，这里同样只认 /admin/ 前缀，前台 /api 不记。
func Middleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		// PHP 先 $next($request) 再 record()：业务失败（response.Fail 也是正常响应）照样记账；
		// 处理器抛错时（PHP 侧异常穿透中间件）不记。
		if err := c.Next(); err != nil {
			return err
		}
		if config.C.Admin.LogOff {
			return nil
		}
		if m := c.Method(); m != fiber.MethodPost && m != fiber.MethodDelete {
			return nil
		}
		rulePath, ok := rulePath(c.Path())
		if !ok || ignoreRe.MatchString(rulePath) {
			return nil
		}
		record(c, rulePath)
		return nil
	}
}

// rulePath 把后台 URL 换成规则名：/admin/auth.Admin/add → auth/Admin/add。
// ThinkPHP 的多级控制器 URL 用点号、ba_admin_rule.name 用斜杠，故只换第一个点；
// /index.php 变体（ueditor 兼容路由）先剥掉前缀。
func rulePath(path string) (string, bool) {
	p := strings.TrimPrefix(path, "/index.php")
	if !strings.HasPrefix(p, "/admin/") {
		return "", false
	}
	name := strings.TrimRight(strings.TrimPrefix(p, "/admin/"), "/")
	// 先按「有没有 action 段」判定，再做点号替换（替换后斜杠就不代表 action 了）。
	slash := strings.IndexByte(name, '/')
	if slash <= 0 {
		return "", false
	}
	if dot := strings.IndexByte(name[:slash], '.'); dot > 0 {
		name = name[:dot] + "/" + name[dot+1:]
	}
	return name, true
}

// record 写一行 ba_admin_log，字段与 PHP AdminLog::record 的 self::create 一一对应。
//
// 记账在响应写出之后跑，且每个后台写操作都会跑一次：这里 panic 会把整个进程带走，
// 而 PHP 侧最坏只是一条 insert 失败，所以兜住并打日志。
func record(c fiber.Ctx, rulePath string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("WARN: admin log panic %s: %v", rulePath, r)
		}
	}()
	raw := requestParams(c)

	// PHP：已登录取 auth 的 id/username；未登录（登录接口本身）id=0、username 取请求参数，
	// 参数里也没有才写「未知」。线上登录记录形如 (0, 'admin', '/admin/Index/login', '登录', ...)。
	var adminID int64
	username := ""
	if a, ok := auth.CurrentAdminFromCtx(c); ok {
		adminID = a.ID
		username = a.Username
	} else if u, _ := raw["username"].(string); u != "" {
		username = u
	}
	if username == "" {
		username = unknownText
	}

	data, err := jsonForLog(filterParams(raw))
	if err != nil {
		log.Printf("WARN: admin log encode params %s: %v", rulePath, err)
		return
	}
	row := map[string]interface{}{
		"admin_id":    adminID,
		"username":    username,
		"url":         cutBytes(c.OriginalURL(), urlMax),
		"title":       titleOf(c, rulePath),
		"data":        data,
		"ip":          auth.ClientIP(c),
		"useragent":   cutBytes(c.Get("User-Agent"), uaMax),
		"create_time": time.Now().Unix(),
	}
	if err := dbx.XStmt(db.T("admin_log")).Insert(row); err != nil {
		log.Printf("WARN: admin log insert %s: %v", rulePath, err)
	}
}

// titleOf 取标题：控制器自定义优先，否则查规则表（PHP 用 AdminRule::where('name', ...) 两次）。
func titleOf(c fiber.Ctx, rulePath string) string {
	if t, _ := c.Locals(titleKey).(string); t != "" {
		return t
	}
	i := strings.LastIndexByte(rulePath, '/')
	action := rulePath[i+1:]
	return buildTitle(ruleTitle(rulePath[:i]), ruleTitle(rulePath), action)
}

// buildTitle 把 PHP 那两行三元表达式写成纯函数：
//
//	$title = $title ?: __('Unknown') . '(' . $action . ')';
//	$title = $controllerTitle ? ($controllerTitle . '-' . $title) : $title;
//
// action 取小写：PHP 的 request()->action(true) 会小写化，线上日志里的
// 「未知(clearcache)」（URL 是 /admin/ajax/clearCache）与 475 条「未知(loadlang)」都是证据。
func buildTitle(controllerTitle, pathTitle, action string) string {
	title := pathTitle
	if title == "" {
		title = unknownText + "(" + strings.ToLower(action) + ")"
	}
	if controllerTitle != "" {
		title = controllerTitle + "-" + title
	}
	return title
}

// ruleTitle 按规则 name 取标题；查不到返回空串（name 列的 collation 不区分大小写，与 PHP 同一张表同一判法）。
func ruleTitle(name string) string {
	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("admin_rule")).Cols("title").Where(dbx.Eq("name", name)).Limit(1).List(&rows); err != nil || len(rows) == 0 {
		return ""
	}
	normalizeRow(rows[0])
	s, _ := rows[0]["title"].(string)
	return s
}

// normalizeRow 把 map 行内的 []byte 统一转成 string（xorm map 扫描行为，
// 与 internal/crud 移植后的 NormalizeRow 同一口径）。
func normalizeRow(row map[string]interface{}) {
	for k, v := range row {
		if b, ok := v.([]byte); ok {
			row[k] = string(b)
		}
	}
}

// requestParams 复刻 PHP request()->param()：route+GET+POST 合并、后写覆盖前写。
// Go 的后台路由没有动态 route 参数，所以只有 query + body。
// 只用 fiber.Ctx/fasthttp 原生 API（xf.Context 的便捷方法在这一层拿不到，
// 中间件注册的是 fiber.Handler，见 router.go）。
func requestParams(c fiber.Ctx) map[string]interface{} {
	out := map[string]interface{}{}
	req := c.Request()
	argsToMap(req.URI().QueryArgs(), out)
	switch ct := string(req.Header.ContentType()); {
	case strings.Contains(ct, "application/json"):
		var body map[string]interface{}
		dec := json.NewDecoder(bytes.NewReader(c.Body()))
		// UseNumber：整数不被换成 float64，序列化时不会冒出 1e+06 这种写法。
		dec.UseNumber()
		if err := dec.Decode(&body); err == nil {
			for k, v := range body {
				out[k] = v
			}
		}
	case strings.Contains(ct, "multipart/form-data"):
		// 只取表单字段；PHP 同样不会把上传的文件内容写进日志。
		if form, err := c.MultipartForm(); err == nil && form != nil {
			for key, vals := range form.Value {
				putParam(out, key, vals)
			}
		}
	default:
		// 表单编码（urlencoded 等）走 PostArgs；文件字段不在此列。
		argsToMap(req.PostArgs(), out)
	}
	return out
}

// argsToMap 把 fasthttp 的参数集合并进 map。
func argsToMap(args *fasthttp.Args, out map[string]interface{}) {
	grouped := map[string][]string{}
	args.VisitAll(func(k, v []byte) {
		grouped[string(k)] = append(grouped[string(k)], string(v))
	})
	for key, vals := range grouped {
		putParam(out, key, vals)
	}
}

// putParam 复刻 PHP 把 $_GET/$_POST 组进 param() 的形状：`ids[]=9&ids[]=8` 落成
// 键 ids（去掉方括号）+ 字符串数组，线上日志里的 {"ids":["9","8"]} 即此形状；
// 单个 `ids[]=1` 同样是数组，裸键的单值才是字符串。
// 差异：PHP 还会把 `a[b]=1` 解析成嵌套数组，后台前端不用这种传法（复杂参数走 JSON body），故不处理。
func putParam(out map[string]interface{}, rawKey string, values []string) {
	key := strings.TrimSuffix(rawKey, "[]")
	if !strings.HasSuffix(rawKey, "[]") && len(values) == 1 {
		out[key] = values[0]
		return
	}
	out[key] = append([]string(nil), values...)
}

// filterParams 复刻 PHP param(..., 'trim,strip_tags,htmlspecialchars') 加
// AdminLog::desensitization：key 命中 password|salt|token 的值换成 "***"，数组/对象递归。
func filterParams(in map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		if desensRe.MatchString(k) {
			out[k] = "***"
			continue
		}
		out[k] = filterValue(v)
	}
	return out
}

func filterValue(v interface{}) interface{} {
	switch x := v.(type) {
	case string:
		return phpFilterString(x)
	case []string:
		out := make([]interface{}, 0, len(x))
		for _, s := range x {
			out = append(out, phpFilterString(s))
		}
		return out
	case []interface{}:
		out := make([]interface{}, 0, len(x))
		for _, e := range x {
			out = append(out, filterValue(e))
		}
		return out
	case map[string]interface{}:
		return filterParams(x)
	default:
		// 数字/布尔/null：PHP 的字符串过滤函数不改它们。
		return v
	}
}

// phpFilterString = trim → strip_tags → htmlspecialchars。
func phpFilterString(s string) string {
	return htmlEscaper.Replace(string(tagRe.ReplaceAllString(strings.TrimSpace(s), "")))
}

// jsonForLog 对应 PHP 的 json_encode($data)（非标量才编码）。
// 与 PHP 的两处外观差异：SetEscapeHTML(false) 保留 <>& 与 / 原样（PHP 默认也不转义它们，
// 而 Go 默认会把它们写成 \u003c），中文按 UTF-8 原样存而非 \uXXXX；
// 前端 auth.adminLog 列表是 JSON.parse 之后再渲染的（index.vue:143），两种写法显示相同，
// 原样中文便于在库里直接 grep。
func jsonForLog(v interface{}) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

// cutBytes 按字节上限截断并退到完整 rune 边界。
// PHP 用 substr，正落在中文中间会截出半个字（写 utf8mb4 列可能整条失败），这里避免。
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
