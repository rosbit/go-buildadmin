# go-buildadmin

用 Go 重写的 [BuildAdmin](https://github.com/buildadminphp/buildadmin)（原 PHP/ThinkPHP8 后台框架），
代码组织与工程惯例对齐 go-yeast-admin，前端直接复用 BuildAdmin 原版 Vue3 SPA（零改动）。

> 当前进度：**P2 会员体系**——核心后台（登录/菜单/RBAC/记账、通用 CRUD 库、auth 四件套、
> routine 站点配置/附件/个人资料、ajax 上传/地区）+ user 后台五件套 + api 会员端
> （注册/登录/资料/换绑/找回密码/余额积分流水）+ 邮件验证码（Ems）。
> 规划与契约见 [PLAN.md](./PLAN.md)；P3 数据安全 / P4 CRUD 生成器待做。

## 快速开始

```bash
# 1. 准备 MySQL 库（表前缀默认 ba_）并复制配置
cp config.example.yaml config.yaml   # 修改 database 段

# 2. 建表 + 种子数据（默认超管 admin / 123456，可用 --admin-pass 指定）
go run ./cmd/migrate -c config.yaml up
go run ./cmd/migrate -c config.yaml status

# 3. 启动
go run . -c config.yaml
```

前端产物按 BuildAdmin 约定构建后放入 `public/`（`admin_web.public_dir` 指向该目录），
浏览器访问 `http://localhost:8000/` 即进入后台登录页。

## 技术栈与结构

- Go 1.25 + Fiber v3（rosbit/x-fiber）+ dbx/xorm + 单 YAML 配置，无 Redis/ORM struct 层
- `internal/` 分包：`config` `db` `response` `middleware` `auth` `adminlog` `captcha` `sysconfig` `router` `controller/{admin,api,health}`
- 数据库一期仅 MySQL；PostgreSQL 方言层后置（PLAN.md §4）

## 与 PHP 版的差异（有意不移植项）

- Module 模块市场、`ba\Version` 升级检测：线上分发包内含 PHP 代码，Go 形态无法执行
- `ba\Terminal` WEB 终端与在线安装器：由 `cmd/migrate` CLI 与后续 CRUD 生成器直接写文件替代
- `test_build` 示例表

## 契约要点（前端零改动的前提）

- URL `/admin/<Module>.<Controller>/<action>`（点分原样），写操作同时注册 DELETE 与 POST
- 响应恒 HTTP 200：`{code, msg, data}`；1 成功、0 失败、303 需登录、409 token 过期、401 无权限
- 认证头 `batoken`（可配 `token.header`）；列表 `data.list / data.total / data.remark`
- 密码 bcrypt（兼容旧 `md5(md5+salt)` 自动升级）；token 明文不落库（hmac-ripemd160 哈希入 `ba_token`）

## 开发

```bash
go build ./... && go test ./...
```

种子 SQL 由 `tools/gen_seed.js` 从 PHP 源码迁移文件确定性生成（勿手改 `000002_seed.up.sql`）。
