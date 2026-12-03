package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"go-buildadmin/internal/captcha"
)

// Config 是全局配置根结构，对应 config.yaml。
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Token    TokenConfig    `yaml:"token"`
	Admin    AdminConfig    `yaml:"admin"`
	Member   MemberConfig   `yaml:"member"`
	Upload   UploadConfig   `yaml:"upload"`
	Site     SiteConfig     `yaml:"site"`
	Crud     CrudConfig     `yaml:"crud"`
	AdminWeb AdminWebConfig `yaml:"admin_web"`
	Captcha  captcha.Config `yaml:"captcha"`
}

// SiteConfig 对应 PHP config/buildadmin.php 的站点级输出项：
// Index/index 下发给前端的 siteConfig.apiUrl / cdnUrl / cdnUrlParams 取自这里
// （站点名、上传配置等其余项来自数据库 config 表，见 internal/sysconfig）。
type SiteConfig struct {
	// APIUrl 对应 buildadmin.api_url，留空则前端按当前域名推导。
	APIUrl string `yaml:"api_url"`
	// CDNUrl 对应 buildadmin.cdn_url，用于附件等资源的 full_url 拼接。
	CDNUrl string `yaml:"cdn_url"`
	// CDNUrlParams 对应 buildadmin.cdn_url_params。
	CDNUrlParams string `yaml:"cdn_url_params"`
}

// MemberConfig 是前台会员（ba_user）相关配置，对应 PHP config/buildadmin.php 的
// open_member_center / user_login_captcha / user_sso / user_login_retry /
// user_token_keep_time 等项。
type MemberConfig struct {
	// Open 对应 open_member_center：关闭后 /api/user/checkIn 直接报「会员中心未开启」。
	Open bool `yaml:"open"`
	// LoginCaptcha 对应 user_login_captcha（前台会员登录点选验证码）。
	// 注意：后台管理员登录点选验证码已迁移，由根级的 captcha.enable 控制
	//（见 internal/captcha 与 admin.Login）；本项仅作用于前台会员登录，
	// Go 侧会员登录验证码尚未接入，目前恒为 false。
	LoginCaptcha bool `yaml:"login_captcha"`
	// RegisterCaptcha 控制注册是否校验邮箱/短信验证码（Go 侧暂无邮件通道，默认 false）。
	RegisterCaptcha bool `yaml:"register_captcha"`
	// SSO 对应 user_sso：开启后每次登录清理该会员的全部旧 token。
	SSO bool `yaml:"sso"`
	// LoginRetry 对应 user_login_retry：失败次数上限，0 表示不限制。
	LoginRetry int `yaml:"login_retry"`
	// TokenExpire 对应 user_token_keep_time（access token 有效期，秒）。
	TokenExpire int `yaml:"token_expire"`
	// RefreshExpire 是会员 refresh token 有效期（秒），PHP 固定 2592000。
	RefreshExpire int `yaml:"refresh_expire"`
}

// CrudConfig 对应 PHP 可视化 CRUD 生成器的 Go 侧运行参数。
type CrudConfig struct {
	// WebDir 前端源码目录（生成 index.vue/popupForm.vue/语言包的位置）。
	// 留空 = 只建表/写菜单/注册模块，不产出前端文件（生产部署可无源码目录）。
	// 生成后需要重新 pnpm build 前端才能在产物中看到新页面（PHP 版靠 WEB 终端+dev 热更）。
	WebDir string `yaml:"web_dir"`
}

// AdminWebConfig 是后台前端（Vue 构建产物）的托管配置。
// 指向原 PHP 项目的 public/ 目录后，Go 直接托管后台页面：
// /web/ = SPA 入口（index.html），/assets、/static = 构建产物与编辑器资源，
// /favicon.ico = 图标。浏览器访问 http://<host>:<port>/web/ 进入登录页。
// 留空则不托管（由外部 nginx 等自行处理）。
type AdminWebConfig struct {
	PublicDir string `yaml:"public_dir"`
}

// UploadConfig 对应 PHP config/upload.php，并补充 Go 侧需要的落盘目录/URL 前缀。
type UploadConfig struct {
	Dir             string `yaml:"dir"`              // 物理存储根目录（相对工作目录）
	URLPrefix       string `yaml:"url_prefix"`       // 对外访问前缀，如 /storage
	MaxSize         int64  `yaml:"max_size"`         // 单文件上限（字节）
	AllowedSuffixes string `yaml:"allowed_suffixes"` // 逗号分隔的后缀白名单
	SaveName        string `yaml:"save_name"`        // 保存路径模板
	BaseURL         string `yaml:"base_url"`         // 可选：CDN/对外域名（空则用请求 Host）
}

// TokenConfig 是鉴权 token 配置，复刻 PHP config/buildadmin.php 的 token 段。
type TokenConfig struct {
	Key           string `yaml:"key"`
	Algo          string `yaml:"algo"`
	Table         string `yaml:"table"`
	Type          string `yaml:"type"`
	Expire        int    `yaml:"expire"`
	RefreshExpire int    `yaml:"refresh_expire"`
	Header        string `yaml:"header"`
	// SSO 对应 PHP buildadmin.admin_sso（单处登录它处失效）：
	// 开启后每次管理员登录先清除该管理员全部旧 access/refresh token。
	SSO bool `yaml:"sso"`
}

// AdminConfig 是后台管理员（ba_admin）相关配置，对应 PHP config/buildadmin.php 的
// admin_login_retry / auto_write_admin_log 等项。
type AdminConfig struct {
	// LoginRetry 对应 PHP admin_login_retry（PHP 里写死 10）：
	// 连续登录失败到达上限后，该管理员一天内不再接受密码校验（防后台登录爆破）。
	// 留空按 10 处理——线上那份 config.yaml 是服务器上的独立拷贝，漏配不该把闸门关掉；
	// 要真正不限制请置为负数（PHP 用 false 表达这个语义）。
	LoginRetry int `yaml:"login_retry"`
	// LogOff 关闭 POST/DELETE 自动记账，对应 PHP buildadmin.auto_write_admin_log（PHP 默认 true）。
	// 口径写成「关掉」而不是「打开」：bool 零值必须代表「按 PHP 行事」——
	// 线上那份 config.yaml 是服务器上的独立拷贝，漏配时不该静默停止记操作日志。
	LogOff bool `yaml:"log_off"`
}

type ServerConfig struct {
	Port      int    `yaml:"port"`
	Mode      string `yaml:"mode"`
	BodyLimit int    `yaml:"body_limit"`
	// LogStatic 控制是否把 /storage 静态资源请求写进访问日志。
	// 默认 false：官网首页一次访问会拉几十张图，逐条记录会把接口日志淹没；
	// 排查静态资源问题时再置 true。
	LogStatic bool `yaml:"log_static"`
}

type DatabaseConfig struct {
	// Type 是数据库选型：mysql | postgres（一期仅实现 mysql，留字段占位）。
	Type     string `yaml:"type"`
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	DBName   string `yaml:"dbname"`
	Charset  string `yaml:"charset"`
	Prefix   string `yaml:"prefix"`
	Debug    bool   `yaml:"debug"`
	// TimeZone 是连接建立后显式设置的会话时区，形如 "+08:00"。
	// 必须写进 DSN 而不是 SET 一次：连接池里其它连接仍是 UTC（见 internal/db）。
	TimeZone string `yaml:"timezone"`
}

// C 是加载后的全局配置实例。
var C *Config

// Load 读取并解析 YAML 配置文件；path 为空时默认 "config.yaml"。
func Load(path string) (*Config, error) {
	if path == "" {
		path = "config.yaml"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	applyDefaults(&c)
	C = &c
	return &c, nil
}

func applyDefaults(c *Config) {
	if c.Server.Port == 0 {
		c.Server.Port = 9527
	}
	if c.Server.BodyLimit == 0 {
		c.Server.BodyLimit = 100 << 20
	}
	if c.Database.Type == "" {
		c.Database.Type = "mysql"
	}
	if c.Database.Prefix == "" {
		c.Database.Prefix = "ba_"
	}
	if c.Database.Charset == "" {
		c.Database.Charset = "utf8mb4"
	}
	if c.Database.TimeZone == "" {
		c.Database.TimeZone = "+08:00"
	}
	// 验证码表全名依赖表前缀（captcha 包不能 import db，见其 TableName 注释）。
	if c.Captcha.TableName == "" {
		c.Captcha.TableName = c.Database.Prefix + "captcha"
	}
	if c.Upload.Dir == "" {
		c.Upload.Dir = "public/storage"
	}
	if c.Upload.URLPrefix == "" {
		c.Upload.URLPrefix = "/storage"
	}
	if c.Upload.MaxSize == 0 {
		c.Upload.MaxSize = 100 << 20
	}
	if c.Upload.AllowedSuffixes == "" {
		c.Upload.AllowedSuffixes = "jpg,png,bmp,jpeg,gif,webp,zip,rar,wav,mp4,mp3"
	}
	if c.Upload.SaveName == "" {
		// 相对 upload.dir 的落盘子路径；对外 URL = url_prefix + "/" + 本模板渲染结果。
		// 不再像 PHP 那样含 /storage 段——因为 upload.dir 已是 public/storage、
		// url_prefix 已是 /storage，重复会拼出 /storage/storage。
		c.Upload.SaveName = "{topic}/{year}{mon}{day}/{fileName}{fileSha1}{.suffix}"
	}
	// 会员默认值与 PHP config/buildadmin.php 对齐：
	// user_token_keep_time = 3 天，refresh = 30 天，user_login_retry = 10。
	if c.Member.TokenExpire == 0 {
		c.Member.TokenExpire = 60 * 60 * 24 * 3
	}
	if c.Member.RefreshExpire == 0 {
		c.Member.RefreshExpire = 60 * 60 * 24 * 30
	}
	// 后台 token 默认值对齐 PHP：type=admin、header=batoken、
	// access=admin_token_keep_time(3 天)，refresh=AdminAuth.refreshTokenKeepTime(30 天，PHP 硬编码)。
	if c.Token.Type == "" {
		c.Token.Type = "admin"
	}
	if c.Token.Header == "" {
		c.Token.Header = "batoken"
	}
	if c.Token.Expire == 0 {
		c.Token.Expire = 60 * 60 * 24 * 3
	}
	if c.Token.RefreshExpire == 0 {
		c.Token.RefreshExpire = 60 * 60 * 24 * 30
	}
	// 后台登录失败上限对齐 PHP admin_login_retry=10。
	if c.Admin.LoginRetry == 0 {
		c.Admin.LoginRetry = 10
	}
}
