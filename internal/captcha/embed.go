package captcha

import "embed"

// assetsFS 内嵌验证码所需的字体、背景图与图标。
// 这些资源在编译期打进二进制，运行时无需依赖外部文件。
//
//go:embed assets
var assetsFS embed.FS

// defaultCaptcha 是进程内唯一的点选验证码实例（解析字体/图标开销大，只建一次）。
var defaultCaptcha *Captcha

// Init 用配置构造单例；失败返回 error（字体/图标为内嵌资源，正常情况下不会失败）。
func Init(cfg Config) error {
	c, err := New(cfg)
	if err != nil {
		return err
	}
	defaultCaptcha = c
	return nil
}

// Default 返回单例；未初始化（或初始化失败）时返回 nil，调用方需判空。
func Default() *Captcha {
	return defaultCaptcha
}
