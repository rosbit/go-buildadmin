package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/static"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/captcha"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/middleware"
	"go-buildadmin/internal/router"
)

// configPath 解析启动参数中的配置文件名，未指定时回退 config.yaml。
//
// 支持三种写法（等价）：
//
//	go-buildadmin -c config.prod.yaml
//	go-buildadmin --config=config.prod.yaml
//	go-buildadmin config.prod.yaml
func configPath() string {
	fs := flag.NewFlagSet(filepath.Base(os.Args[0]), flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var path string
	fs.StringVar(&path, "c", "", "配置文件路径（默认 config.yaml）")
	fs.StringVar(&path, "config", "", "配置文件路径（默认 config.yaml）")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "用法: %s [-c 配置文件名] [配置文件名]\n", fs.Name())
		fs.PrintDefaults()
	}
	if err := fs.Parse(os.Args[1:]); err != nil {
		// -h/--help 属于正常请求；其余参数错误退出，避免带着错配置继续启动。
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		os.Exit(2)
	}
	if path == "" && fs.NArg() > 0 {
		path = fs.Arg(0)
	}
	if path == "" {
		path = "config.yaml"
	}
	return path
}

// defaultRobots 是找不到静态文件时的兜底内容（与 PHP 版 public/robots.txt 一致：全站放开）。
const defaultRobots = "User-agent: *\nDisallow:\n"

// loadRobots 读取 robots.txt：先 admin_web.public_dir，再 upload.dir 的同级目录，
// 都取不到就用内置默认内容（启动时读一次，改文件需重启）。
func loadRobots(cfg *config.Config) []byte {
	var candidates []string
	if dir := cfg.AdminWeb.PublicDir; dir != "" {
		candidates = append(candidates, filepath.Join(dir, "robots.txt"))
	}
	if dir := filepath.Dir(filepath.Clean(cfg.Upload.Dir)); dir != "" && dir != "." {
		candidates = append(candidates, filepath.Join(dir, "robots.txt"))
	}
	for _, p := range candidates {
		if b, err := os.ReadFile(p); err == nil && len(bytes.TrimSpace(b)) > 0 {
			log.Printf("robots.txt served from %s", p)
			return b
		}
	}
	log.Printf("robots.txt not found in %v, using built-in default", candidates)
	return []byte(defaultRobots)
}

// 注入自 -ldflags（见 make.inc），用于版本自查。
var (
	buildTime = "unknown"
	osInfo    = "unknown"
	goInfo    = "unknown"
)

func main() {
	cfgFile := configPath()
	cfg, err := config.Load(cfgFile)
	if err != nil {
		log.Fatalf("load config %s failed: %v", cfgFile, err)
	}
	log.Printf("config loaded from %s", cfgFile)
	log.Printf("build: %s (%s, %s)", buildTime, osInfo, goInfo)

	// 点选验证码：解析内嵌字体与图标，失败仅告警（关闭验证码时不影响其他功能）。
	if err := captcha.Init(cfg.Captcha); err != nil {
		log.Printf("WARN: captcha init failed: %v", err)
	}

	if err := db.Init(cfg.Database); err != nil {
		// xorm 不在 NewEngine 时立即 ping，这里通常返回 nil；仅作记录。
		log.Printf("WARN: db init: %v", err)
	}
	// 打印实际连接的库（不含密码）：与 PHP 双跑排错时，靠这一行确认两边是否同一个库。
	log.Printf("database: %s %s:%d/%s (prefix %s)", cfg.Database.Type, cfg.Database.Host,
		cfg.Database.Port, cfg.Database.DBName, cfg.Database.Prefix)

	// 上传目录必须在启动时存在，否则静态文件服务会判定为未知路由。
	if err := os.MkdirAll(cfg.Upload.Dir, 0o755); err != nil {
		log.Printf("WARN: create upload dir %s: %v", cfg.Upload.Dir, err)
	}
	// scratch 镜像没有 /tmp，任何依赖 os.TempDir() 的库都会 ENOENT；这里顺手建一个。
	if err := os.MkdirAll(os.TempDir(), 0o777); err != nil {
		log.Printf("WARN: create temp dir %s: %v", os.TempDir(), err)
	}

	// 静态资源前缀：默认由配置的 upload.url_prefix 推导（如 /storage/）。
	var staticPrefixes []string
	if p := strings.TrimSuffix(cfg.Upload.URLPrefix, "/"); p != "" {
		staticPrefixes = append(staticPrefixes, p+"/")
	}

	app := xf.NewFiberAppWithConfig(
		fiber.Config{BodyLimit: cfg.Server.BodyLimit},
		middleware.AccessLog("go-buildadmin", cfg.Server.LogStatic, staticPrefixes...),
	)

	// 附件静态访问：/storage/xxx 直接映射到 upload.dir。
	// MaxAge 30 天强缓存：上传文件名含 sha1、内容不可变；对齐 PHP nginx 的
	// cache-control: public, max-age=2592000。
	if cfg.Upload.URLPrefix != "" {
		app.Use(cfg.Upload.URLPrefix, static.New(cfg.Upload.Dir, static.Config{MaxAge: 2592000}))
	}

	// 后台路由先注册，SPA 兜底（Get "/*"）必须在其后，否则吞掉 API 请求。
	router.Register(app)

	// 后台前端托管（原 PHP nginx 的职责）。BuildAdmin 的产物布局：
	// public/index.html（SPA 入口，hash 路由）+ public/assets/*（构建 chunk）+ favicon/static。
	// 生产模式前端 API 请求同域，浏览器直接访问 http://<host>:<port>/ 即进入登录页。
	if dir := cfg.AdminWeb.PublicDir; dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			app.Use("/assets", static.New(filepath.Join(dir, "assets")))
			app.Use("/static", static.New(filepath.Join(dir, "static")))
			for _, name := range []string{"favicon.ico", "index.html"} {
				file := filepath.Join(dir, name)
				app.Get("/"+name, func(c fiber.Ctx) error {
					return c.SendFile(file)
				})
			}
			// hash 路由下 "/" 即 SPA 入口；深层路径刷新同样回 index.html。
			app.Get("/*", func(c fiber.Ctx) error {
				return c.SendFile(filepath.Join(dir, "index.html"))
			})
			log.Printf("admin web served from %s at /", dir)
		} else {
			log.Printf("WARN: admin_web.public_dir %s not found, admin UI not served", dir)
		}
	}

	// robots.txt 挂在站点根（爬虫只认根路径），优先用 public_dir 下的实体文件。
	robots := loadRobots(cfg)
	app.Add([]string{fiber.MethodGet, fiber.MethodHead}, "/robots.txt", func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, "text/plain; charset=utf-8")
		c.Set(fiber.HeaderCacheControl, "public, max-age=3600")
		return c.Send(robots)
	})

	addr := ":" + strconv.Itoa(cfg.Server.Port)
	log.Printf("go-buildadmin listening on %s", addr)
	if err := app.Listen(addr); err != nil {
		log.Fatalf("server exit: %v", err)
	}
}
