package db

import (
	"go-buildadmin/internal/config"
)

// T 按配置的表前缀拼接业务表名（如 T("admin") → "ba_admin"）。
// 项目内所有表名一律经此函数，禁止再写死带前缀的字面量；
// 迁移 SQL 内则使用 __PREFIX__ 占位符。
func T(name string) string {
	return config.C.Database.Prefix + name
}

// TokenTable 返回 token 表全名。配置项 token.table 存不带前缀的表名
// （对齐 PHP：Db::name('token') 自动加前缀），留空回退 "token"。
func TokenTable() string {
	if config.C.Token.Table != "" {
		return T(config.C.Token.Table)
	}
	return T("token")
}
