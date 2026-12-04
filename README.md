# go-buildadmin

用 Go 重写的 [BuildAdmin](https://github.com/buildadminphp/buildadmin)（原 PHP/ThinkPHP8 后台框架），
代码组织与工程惯例对齐 go-yeast-admin。**项目自包含**：前端源码在本仓库 `web/`
（BuildAdmin 原版 Vue3 SPA，零改动复制），静态资源在 `public/static/`，运行不依赖 PHP 仓库。

> 状态：**P0–P5 全部完成**——核心后台、user 会员体系、数据安全、可视化 CRUD 生成器、
> 发布链与冒烟工具均已落地（MySQL）。PostgreSQL 方言层为后置项（见 PLAN.md §4/§2）。
> 完整规划、契约与坑位记录见 [PLAN.md](./PLAN.md)。

## 快速开始

```bash
# 1. 准备 MySQL 库（表前缀默认 ba_）并复制配置
cp config.example.yaml config.yaml   # 修改 database 段

# 2. 建表 + 种子数据（默认超管 admin / 123456，可用 --admin-pass 指定）
#    000001 install=表结构  000002 seed=原版种子(确定性生成)  000003 custom=本项目配置态固化
go run ./cmd/migrate -c config.yaml up
go run ./cmd/migrate -c config.yaml status

# 3. 启动（默认端口见 config server.port）
go run . -c config.yaml
```

### 前端（复用 BuildAdmin 原版 Vue3 SPA，零改动）

```bash
# 构建产物放入 public/（admin_web.public_dir 指向它）
cd web && pnpm install && pnpm build
rm -rf ../public/assets ../public/index.html && cp -R dist/. ../public/   # 先清旧 hash chunk，防堆积

# 开发模式（前端 1818，API 指向 Go 服务，见 web/.env.development）
cd web && pnpm dev
```

站点信息配置入口：**后台 → 常规管理 → 站点配置 → 基础配置 → 站点名称**
（存 `ba_config.site_name`，经 `sysconfig` 缓存下发到 `Index/index` 的 `siteConfig.siteName`）；
默认头像是静态文件 `public/static/images/avatar.png`（对齐 PHP `buildadmin.default_avatar`，
管理员未设置头像时后端输出该路径）。

浏览器访问 `http://<host>:<port>/` 即后台入口（hash 路由自动跳 `/#/admin/login`；
`/#/` 为会员中心前台）。生产模式 API 与页面同域，无需额外配置。

## 技术栈与结构

- Go 1.25 + Fiber v3（rosbit/x-fiber）+ dbx/xorm + 单 YAML 配置，无 Redis / 无 ORM struct 层
- 分层：`controller`（薄 handler 含业务）→ `crud` 通用库 / `db` 直查 → MySQL
- `internal/` 分包：`config` `db` `response` `middleware` `auth` `adminlog` `captcha`
  `sysconfig` `upload` `mail` `logiccaptcha` `crud` `security` `crudgen` `genreg` `router`
  `controller/{admin,api,health}`
- 数据库一期仅 MySQL；`database.type` 已预留 postgres，方言层后置（PLAN.md §4）

## 模块地图

| 模块 | 端点前缀 | 说明 |
|---|---|---|
| 认证/初始化 | `/admin/Index/*`、`/api/common/clickCaptcha` | 登录（点选码）、菜单下发、登出 |
| auth | `/admin/auth.{Admin,Group,Rule,AdminLog}/*` | 管理员/角色/菜单权限/操作日志 |
| user | `/admin/user.{User,Group,Rule,MoneyLog,ScoreLog}/*` | 会员后台五件套（余额/积分经流水联动） |
| api 会员端 | `/api/{user,account,common,ajax,ems,index}/*` | 注册/登录/资料/换绑/找回密码/上传 |
| routine | `/admin/routine.{Config,Attachment,AdminInfo}/*` | 站点配置/附件/个人资料 |
| security | `/admin/security.{DataRecycle,DataRecycleLog,SensitiveData,SensitiveDataLog}/*` | 回收站/敏感数据 + 删除快照/字段留痕拦截 |
| crud 生成器 | `/admin/crud.{Crud,Log}/*` | 表设计→建表 + 菜单 + Vue/语言包 + 运行时动态模块 |
| ajax | `/admin/ajax/*` | 上传/地区/后缀图标/清缓存/表元信息 |

## 契约要点（前端零改动的前提）

- URL `/admin/<Module>.<Controller>/<action>`（点分原样），写操作同时注册 DELETE 与 POST
- 响应恒 HTTP 200：`{code, msg, time, data}`；1 成功、0 失败、303 需登录、409 token 过期、401 无权限
- 后台认证头 `batoken`（可配 `token.header`）、会员 `ba-user-token`；列表键 `data.list / data.total / data.remark`
- 密码 bcrypt（兼容旧 `md5(md5+salt)` 自动升级）；token 明文不落库（hmac-ripemd160 哈希入 `ba_token`）
- CRUD 生成的模块**运行时注册**（`genreg` 读 `ba_crud_log`），生成即生效、无需重编译；
  生成前端文件后仍需重新 `pnpm build` 前端产物

## 与 PHP 版的差异（有意不移植 / 降级项）

- Module 模块市场、`ba\Version` 升级检测：线上分发包内含 PHP 代码，Go 形态无法执行
- `ba\Terminal` WEB 终端与在线安装器：由 `cmd/migrate` CLI 与 CRUD 生成器直接写文件替代
- CRUD 生成器：AI 辅助建表已实现（`aiConfig` 读系统配置 ai 组、`aiStream` 对
  OpenAI Responses 兼容上游做 SSE 透传，权限 `crud/crud/generate` 由 handler 手工校验，
  对齐 PHP noNeedPermission+check 模式）；云端历史同步（api.buildadmin.com）不做；
  生成模块走运行时注册而非产出 Go 源码（自定义业务需手写控制器并改显式路由）
- `test_build` 示例表不移植
- **Dashboard 工作台已升级为真实统计**（偏离原版，原版为纯演示 mock）：
  新增 `GET /admin/Dashboard/statistic`（登录即可、免权限节点），
  卡片计数/环比、近7天序列、附件类型雷达、会员分组饼图、后缀 Top5、最近加入会员
  全部来自真实表聚合；「已装插件数」卡改为「CRUD 生成数」。
  前端 `web/src/views/backend/dashboard.vue`、`src/api/backend/dashboard.ts`、
  dashboard 语言包为**本项目定制**，升级原版前端时需保留这些改动
- **CRUD 起始页站点端口动态化**（原版语言包写死 1818）：开发态取 `VITE_PORT`，
  生产态取实际访问端口；定制文件 `web/src/views/backend/crud/start.vue` +
  zh-cn/en `crud/crud.ts` 语言包，同样需在升级前端时保留

## 部署

见 `docker-compose.yml`（scratch 单二进制镜像 + volume 挂载 `config.compose.yaml`/public）。
compose 本地验证要点：

- MySQL 8.4 **已移除** `--default-authentication-plugin` 选项（加了会启动失败）；Go 驱动原生支持 caching_sha2，无需配置
- `config.compose.yaml` 的 `database.host: mysql`，与本地开发 `config.yaml`（127.0.0.1:13306）分开
- app 服务需 `TZ=Asia/Shanghai`（scratch 无系统 tzdata，靠 timetzdata + TZ 变量）
- compose 示例默认 `captcha.enable: false` 便于 CLI/冒烟登录，生产置 true
- 首次起库若卷残留半初始化数据（`Table 'mysql.user' doesn't exist`），`docker compose down && docker volume rm <proj>_dbdata` 重来
- 迁移在宿主机跑（compose 已映射 mysql 到 13307）：`go run ./cmd/migrate -c <指向127.0.0.1:13307的配置> up`

```bash
# ① OrbStack alpine 虚拟机内静态编译（make 默认 static 分支，无 glibc 依赖）
orb -m alpine
cd /Users/lubing/work/jiaomu/services/go-buildadmin && make clean && make

# ② 宿主机打镜像 + 导出（build.sh 读 build.params.inc：
#    cp ./go-buildadmin → contents/bin → docker build --platform linux/amd64
#    → docker save | gzip → go-buildadmin.tar.gz → 清旧镜像）
build.sh
```

- scratch 镜像无系统 CA：需要发信/外呼 TLS 时按 compose 挂载宿主 `/etc/ssl/certs`
- 首次部署在容器/宿主机跑一次 `./go-buildadmin` 同目录下的 `cmd/migrate up`（或复用镜像内二进制 `docker run --rm -v $PWD:/x jm/go-buildadmin /x/cmd/migrate`，实际以你的编排为准）

### CRUD 生成的表发布到 docker/生产（无需重打镜像）

生成物三层分放，镜像二进制**永不变**：

| 生成物 | 位置 | 发布动作 |
|---|---|---|
| 数据表 + 菜单节点 + 模块配置(ba_crud_log) | 数据库 | 开发库与生产库同一实例则零操作；分离则同步三件套：`mysqldump` 业务表 DDL + `ba_admin_rule`（name LIKE '<模块>%'）+ `ba_crud_log`（success 行）导入生产库 |
| 前端页面 | dist 产物 | 开发侧生成时已写 `web/` 源码 → `pnpm build` → 先清 `public/assets` 再拷 dist（防旧 hash chunk 堆积） |
| 后端 CRUD 能力 | genreg 运行时注册 | 生产 app **无需重启**：30s TTL 自动装载新 crud_log 行；重启则立即 |

注意：生产容器（scratch）没有前端源码，`config.compose.yaml` 的 `crud.web_dir` 建议留空
（生成器自动跳过前端文件产出，只写库）；前端文件在开发环境生成。
- 升级：替换二进制 + `go run ./cmd/migrate -c config.yaml up`

## 开发

```bash
go build ./... && go vet ./... && go test ./...

# 端到端冒烟（28 端点骨架断言，可跑本地/线上）
go build -o /tmp/goba . && (/tmp/goba -c config.yaml &)
go run ./tools/smoke -base http://127.0.0.1:8000 -user admin -pass 123456
# 记录结构基线 / 与 PHP 双跑比对（只比键集与类型，不比具体值）
go run ./tools/smoke -base <go> -record baseline.json
go run ./tools/smoke -base <php> -compare baseline.json
```

- **配置态固化（000003_custom）**：把运行期用 CRUD 生成器建的表/菜单/crud_log 导出为版本化迁移，
  新环境 `migrate up` 即完整复刻当前后台形态（含 demo_note 样例）；id 用 `LAST_INSERT_ID()` 变量
  维持层级，可在任意干净库重放，down/up 已验证往返。以后新增生成表时按同法追加/重导出。
- 种子 SQL 由 `tools/gen_seed.js` 从 PHP 源码迁移文件确定性生成（勿手改 `000002_seed.up.sql`）。
  注：PHP 参考库 `buildadmin/` 已删除，脚本输入源不再存在，脚本保留作生成逻辑存档；如需改种子请直接改 SQL 并同步迁移版本号
- `tools/probe` 生成逻辑验证码（仅测试用，绕过 SMTP）

## 已知坑（改 CRUD 生成器前必读）

- **语言包命名空间是两层拼合，不是键前缀**：生成的包内键必须是**裸字段名**
  （`'title': '标题'`、`'status 0': '隐藏'`），命名空间由前端加载器按**文件路径**
  自动嵌套（`backend/zh-cn/demo/demonote.ts` → `messages.demo.demonote.*`，
  见 `web/src/lang/merge.ts handleMsglist`）；页面引用必须用**点分**路径
  （`t('demo.demonote.title')`，对应 PHP `Crud.php` 的 `webTranslate = implode('.', lang) + '.'`）。
  把 `demo/demonote.` 写进键里 = 页面显示原始键（API 冒烟发现不了，必须浏览器实跑）。
- 未注册的 `/admin/**` 端点会落到 genreg 兜底派发，统一返回文案
  `record not found (404)`——原版组件「挂载即请求」的端点（如 `aiConfig`）必须存在，
  哪怕返回空配置。
- `dbx` 的 `List(&map)` 对「表达式列 + 别名 / JOIN 聚合」扫描不可靠（静默丢值），
  聚合查询一律走 `queryRows` 原生 SQL。

- **unsigned 列经 map 扫描是 `uint64`**：所有 map→int 转换必须带 `uint64` 分支
  （`toI64`/`int64From`/`num` 已统一补上）。曾因 `toI64` 漏 uint64 把
  `insertRule` 回读的自增 id 当 0，导致 CRUD 生成的菜单 **pid 全 0 平铺**——
  表现为「页面能打开、列表正常，但添加/编辑/删除按钮全部消失」
  （前端权限按钮靠 menus 树里 menu 节点 children 中的 button 收集）。
- 取自增 id 一律用 `Exec(INSERT...) → res.LastInsertId()`：
  `ORDER BY id DESC LIMIT 1` 回读并发下会拿错行；`SELECT LAST_INSERT_ID()`
  单独回查是会话级函数，连接池下落到别的连接返回 0。
