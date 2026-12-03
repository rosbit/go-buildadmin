package db

import (
	"go-buildadmin/internal/config"
)

// defaultPrefix 与 config.applyDefaults / config.example.yaml 一致。
const defaultPrefix = "ba_"

// T 按配置的表前缀拼接业务表名（如 T("admin") → "ba_admin"）。
// 项目内所有表名一律经此函数，禁止再写死带前缀的字面量；
// 迁移 SQL 内则使用 __PREFIX__ 占位符。
// config.C 未初始化时（单测直接调用）回退默认前缀，避免空指针。
func T(name string) string {
	if config.C == nil {
		return defaultPrefix + name
	}
	p := config.C.Database.Prefix
	if p == "" {
		p = defaultPrefix
	}
	return p + name
}

// TokenTable 返回 token 表全名。配置项 token.table 存不带前缀的表名
// （对齐 PHP：Db::name('token') 自动加前缀），留空回退 "token"。
func TokenTable() string {
	if config.C != nil && config.C.Token.Table != "" {
		return T(config.C.Token.Table)
	}
	return T("token")
}

// Quote 用 MySQL 反引号包裹标识符（调用方须先过 isIdent 白名单）。
// PG 方言接入时在方言层切换为双引号（PLAN.md §4，P 后续）。
func Quote(ident string) string {
	return "`" + ident + "`"
}
