package middleware

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/logger"
)

// AccessLog 生成访问日志中间件，输出格式与 x-fiber 的 WithLogger 完全一致，
// 额外支持按路径前缀过滤。
//
// 背景：/storage 下是上传的图片/视频。官网首页一次访问就会拉几十个资源
// （实测线上首页 HTML 引用了 69 个唯一的 /storage 文件），全部由 Go 静态服务
// 承接并逐条打日志，docker logs 会被这些静态资源刷满，真正的接口/错误日志被淹没。
// 静态资源属噪声（状态码分布可从 nginx 或 CDN 侧观察），默认不记录；
// 需要排查静态资源时可把 server.log_static 设为 true。
func AccessLog(name string, logStatic bool, staticPrefixes ...string) fiber.Handler {
	prefixes := staticPrefixes
	if len(prefixes) == 0 {
		prefixes = []string{"/storage/"}
	}
	cfg := logger.Config{
		TimeFormat: time.RFC3339,
		CustomTags: map[string]logger.LogFunc{
			"logger_name": func(output logger.Buffer, c fiber.Ctx, data *logger.Data, extraParam string) (int, error) {
				return output.WriteString(name)
			},
			"host_name": func(output logger.Buffer, c fiber.Ctx, data *logger.Data, extraParam string) (int, error) {
				return output.WriteString(c.Host())
			},
		},
		// 与 x-fiber.WithLogger 保持同样的格式，便于已有日志检索习惯不变。
		Format:      "[${logger_name}] ${time} ${ip} | ${status} | \t ${latency} | ${host_name} | ${method} ${url} | ${ua}\n",
		ForceColors: true,
	}
	if !logStatic {
		cfg.Next = func(c fiber.Ctx) bool {
			p := c.Path()
			for _, prefix := range prefixes {
				if prefix != "" && strings.HasPrefix(p, prefix) {
					return true
				}
			}
			return false
		}
	}
	return logger.New(cfg)
}
