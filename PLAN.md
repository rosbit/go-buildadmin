# go-buildadmin 重写设计文档

> 状态：P0–P5 实施完毕（v2，2026-12-03）。落地差异与定稿见 §10。
> 目标：用 Go 重写 BuildAdmin v2.3.9（PHP/ThinkPHP8），组织方式对齐 go-yeast-admin，前端直接复用 BuildAdmin 原版 Vue3 SPA。

## 1. 参考项目定位

| 项目 | 路径 | 角色 |
|---|---|---|
| buildadmin (PHP) | `./buildadmin` | 功能基准。控制器/表结构/queryBuilder 协议/RBAC/安全机制以此为准 |
| ai-go-admin | `./ai-go-admin`（已于 2026-12-04 删除，借鉴价值耗尽） | 部分思路参考（四层泛型基类、迁移多集合、CRUD 生成器），不照搬（深绑 PostgreSQL + gin/GORM 风格不同） |
| go-yeast-admin | `../go-yeast-admin` | **架构模板**。包组织、配置格式、crud 通用库、鉴权链、发布链均从其移植 |

## 2. 已确认决策

1. **技术栈**：Go 1.25 + Fiber v3（rosbit/x-fiber）+ dbx/xorm + 单 YAML 配置（无 viper）。
2. **数据库可配置**：`database.type` 预留字段；**P0–P1 先只做 MySQL（用户 2026-12-03 决定，PG 延后）**。
   - dbx 的 `CreateDBDriverConnection(driverName, dsn)` 支持通用驱动，但条件 builder 的 `getQuote()` 硬编码反引号（`db-conds.go:213`），PG 下非法；
     且经核实的 xorm 分叉（rosbit/xorm@v0.8.2）只对个别代码路径做 `?`→`$n` 重绑。
   - 后续做 PG 时约定：**dbx 只用于连接管理与不加引号的简单语句；所有带引号/方言敏感的 SQL 收敛到 `internal/db` 方言层**。
   - 表名已全部走 `db.T()`（前缀可配），为方言层预留。
3. **前端**：零改动复用 `buildadmin/web/` 构建产物，后端严格对齐 PHP 契约（见 §5）。
4. **范围**：全量对齐 PHP 版，除以下三项（Go 形态本质限制，README 中注明）：
   - Module 模块市场 / `ba\Version` 升级检测（线上模块包含 PHP 代码，Go 无法执行）；
   - `ba\Terminal` WEB 终端（安装器与 CRUD 生成依赖；由 CLI 迁移 + 生成器直接写文件替代）；
   - 在线 Install 安装器（由 `migrate up` 命令 + 种子 SQL 替代）。

## 3. 项目结构（目标形态）

```
go-buildadmin/
├── main.go                  # 启动链：配置→captcha→db→静态托管→路由→listen
├── config.example.yaml      # 配置模板（config.yaml 不入库）
├── Makefile / make.inc / build.params.inc
├── contents/                # scratch 镜像配方（Dockerfile + bin）
├── cmd/
│   └── migrate/             # 迁移 CLI：up/down/status/create，SQL go:embed
│       └── migration/*.sql  # __PREFIX__ 占位符 + 方言目录（mysql/ postgres/）
├── web/                     # BuildAdmin 原版前端（或其 dist 挂载约定）
├── public/                  # 部署挂载：SPA 产物 + storage 附件
├── tools/                   # api_health_check.py 双跑比对（P5）
└── internal/
    ├── config/              # Config 结构体 + Load + applyDefaults，全局单例 C
    ├── db/                  # ★ 多方言连接 + 表自省（TableExists/Columns 缓存）+ Quote/Like
    ├── response/            # {code,msg,time,data}：1 成功/0 失败/303/409/401
    ├── middleware/          # AuthMiddleware（batoken+RBAC）、AccessLog、CORs、Throttle
    ├── auth/                # token 生成哈希入库、登录锁定、SSO、rbac、datalimit
    ├── adminlog/            # POST/DELETE 记账中间件（脱敏、忽略名单）
    ├── crud/                # ★ 通用 CRUD：queryBuilder 协议、relation、sortable、export
    ├── captcha/             # 点选验证码（go:embed 素材）+ 字符验证码
    ├── upload/              # 上传链路（校验→sha1→落盘→attachment 表）
    ├── sysconfig/           # config 表读取缓存（RWMutex+TTL）
    ├── security/            # 数据回收/敏感数据拦截事件与还原/回滚（P3）
    ├── ems/                 # 邮件发信 + 验证码（P2）
    ├── area/                # 省市区数据（P1）
    ├── lang/                # 后端语言包 go:embed
    ├── controller/
    │   ├── admin/           # 后台：index/login/ajax/dashboard/auth/*/user/*/security/*/routine/*/crud/*
    │   └── api/             # 会员端：user/account/common/ajax/ems
    └── router/              # 路由注册：显式逐条 + 通用 CRUD 模块表
```

分层沿用 yeast 风格：**controller（薄 handler 含业务）→ crud 通用库 / db 直查 → DB**，无 service/repository 层。

## 4. 数据库方言层设计（核心新增点）

`internal/db` 在 yeast 版基础上增加：

| 能力 | MySQL | PostgreSQL |
|---|---|---|
| DSN 拼装 | 现有 `dbx.GenerateMysqlDSN`，time_zone 必须进 DSN（连接池坑） | libpq keyword DSN，`TimeZone=Asia/Shanghai` |
| 标识符引号 | `` ` `` | `"` （`db.Quote(ident)`） |
| 大小写不敏感 LIKE | `LIKE`（默认 collation CI） | `ILIKE`（`db.LikeOp()`） |
| 占位符 | `?` | `?`（xorm 对 PG 自动 rebind 为 `$n`，统一用 dbx/xorm 出口） |
| 表自省 | information_schema（两库通用，可共用 SQL） | 同左 |
| 时间列 | datetime / int 时间戳 | 同左（BuildAdmin schema 时间字段为 int 时间戳，风险小） |
| 迁移 SQL | 双目录维护 | 一期迁移由 PHP install migration 人工翻译，双写 mysql/postgres 两套 |

约定：业务代码不得手写引号；所有裸 SQL 经 `db.Quote` / `db.LikeOp` 组装；列名一律过 `isIdent` 白名单。

## 5. 前后端契约（对齐 PHP，前端零改动）

- URL：`/admin/<Module>.<Controller>/<action>`（点分原样保留）；GET/POST 双注册（CDN 对 PUT/DELETE 兼容差）。
- 认证头：后台 `batoken`、会员 `ba-user-token`；query `ba-token`/`batoken` 回退。
- 响应：HTTP 恒 200，`{code, msg, time, data}`；**code=1 成功、0 失败（msg 即 toast）、303 需登录、409 token 过期（前端自动 refreshToken 重放）、401 无权限**。
- 列表：`data: { list: [...], total, remark }` ——已核实 v2.3.9 原版即此键
  （`app/admin/library/traits/Backend.php:53` 返回 `'list' => $res->items()`，
  `web/src/utils/baTable.ts:115` 读 `res.data.list`），yeast 口径一致。
- 分页/搜索参数：`page`、`limit`、`order`（`field,desc`）、`quickSearch`、`search[]`（`{field, operator, val, render}`；操作符含 `= <> > < >= <= LIKE %LIKE% LIKE% RANGE IN NOT IN FIND_IN_SET IS NULL` 及别名 `eq/ne/gt/egt/lt/elt`，datetime 自动转时间戳）、`initKey/initValue/initOperator`（远程下拉）。
- 登录：`POST /admin/Index/login`（username/password/keep/captchaId/captchaInfo）；`GET /admin/Index/index` 一次性下发 `siteConfig + menus + auth + userInfo`。
- 密码：兼容 PHP `password_hash`（bcrypt）与旧 `md5(md5(pwd).salt)` 双轨，校验成功自动升级。
- 表前缀：默认 `ba_`，`database.prefix` 可配。

## 6. 功能移植清单

### 必做

| 模块 | 内容 | 复杂度 |
|---|---|---|
| 框架层 | 响应/token 表登录态+续签/点选+字符验证码/CORS/限流/adminlog/多语言下发 | 中 |
| auth | Admin（超管保护、分组绑定）、Group（树形+rules 勾选）、Rule（菜单树+拖拽）、AdminLog（列表/详情/清理） | 中 |
| Index/Ajax | 登录/登出/菜单下发；上传、地区、后缀 SVG、清缓存、统计卡片 | 中 |
| Dashboard | 路由 remark 下发（数据卡片前端渲染） | 简 |
| routine | Config（分组读写+测试邮件）、Attachment（删除+quote 计数）、AdminInfo | 中 |
| user 后台 | User（余额/积分变动）、Group、Rule、MoneyLog、ScoreLog | 中 |
| api 会员端 | checkIn（登录/注册合一+验证码+锁定）、logout、Account 全套、Common（验证码/refreshToken）、Ajax、Ems | 中 |
| security | DataRecycle(+Log/restore)、SensitiveData(+Log/rollback) + edit/del 拦截事件 | 中 |
| CRUD 生成器 | 表设计（建表/改表，方言化 introspection）→ 生成 Go 控制器+模块注册项+模型+Vue 页面+语言包+admin_rule 种子；crud_log 与反向删除；AI 辅助建表为可选项 | 复杂 |
| 迁移/安装 | `cmd/migrate` CLI + install 表结构 + 种子数据（菜单、默认超管、默认配置） | 中 |

### 砍掉

Module 市场、Version 升级检测、Terminal、在线安装器、`test_build` 示例表、跨库 connection 列（一期仅单库；表结构保留该列以兼容前端表单，逻辑不实现）。

## 7. 阶段计划与验收

| 阶段 | 内容 | 估算 | 验收标准 |
|---|---|---|---|
| P0 底座 | 骨架/config/response/**db 方言层**/token+RBAC+dataLimit/中间件链/登录+验证码/菜单下发/adminlog | 5–7d | MySQL+PG 双库下：原版前端可登录、拉菜单、错误码流转（303/409）正确 |
| P1 核心后台 | crud 库协议全量对齐/auth 四件套/routine 三件套/upload/area | 5–7d | 管理员、角色、菜单、日志、站点配置、附件六页在原版前端全流程可用 |
| P2 会员体系 | user 五件套 + api 应用 + Ems 邮件 | 5–6d | 会员中心前端页面（frontend 布局）注册/登录/改密/余额积分流水可用 |
| P3 数据安全 | security 四件套 + 拦截事件 + restore/rollback | 3–4d | 删除快照→回收站还原、敏感字段留痕→回滚闭环 |
| P4 CRUD 生成器 | 表设计+代码生成+crud_log+删除 | 7–10d | 拖拽设计一张表→生成模块→前端出现菜单并可 CRUD |
| P5 收尾 | 迁移 CLI 完善/双跑比对工具/发布链/文档 | 2–3d | 对 PHP 版逐端点结构比对脚本通过；scratch 镜像可部署 |

合计约 **27–37 人日**。P0+P1 完成即得到"可用后台"，可先上线核心管理面。

## 8. 移植映射（从 go-yeast-admin 复制改造清单）

直接移植改名即用：
`main.go`、`internal/config/config.go`、`internal/response/*`、`internal/middleware/*`、`internal/auth/{auth,rbac,datalimit}.go`、`internal/adminlog/`、`internal/crud/`（整包）、`internal/upload/`、`internal/captcha/`、`internal/sysconfig/`、`Makefile/make.inc/build.params.inc/contents/`。

需要重点改造：
- `internal/db/`：加方言层（§4）；
- `internal/crud/` 裸 SQL：过一遍 Quote/LikeOp；（已核实原版列表键就是 `list`，无需改键名）
- `internal/auth/`：表名前缀 `ba_`、header 名、密码双轨校验按 PHP 补 bcrypt 分支；
- 不移植：`cms/`、`controller/site`、`controller/api` 中官网业务。

从零新写：user/security/api/Ems/CRUD 生成器/迁移 SQL。

## 9. 已知坑位（带出处）

1. **时区必须进 DSN**，只 `SET time_zone` 对连接池其他连接无效（yeast `db.go` 注释）。
2. **map 扫描出 `[]byte` 必须 Normalize**，否则 JSON base64（yeast `crud.NormalizeRow`）。
3. **dbx getQuote 反引号**对 PG 非法，见 §2。
4. **del 同时注册 DELETE+POST**、GET/POST 双注册（CDN 兼容）。
5. **列表 data 键名**：已核实 BuildAdmin v2.3.9 原版与 yeast 同为 `list`+`total`+`remark`，直接沿用。
6. **409 续签排队重放**由前端 axios 完成，后端只需在 `Common/refreshToken` 保持 PHP 语义（过期 token 才能换、SSO 时清旧 token）。
7. **adminlog 必须在鉴权之后注册**（响应写出后取当前管理员）。
8. **sortable 是 weigh 增量重排法**，非简单交换，需事务。

## 10. 开放问题定稿（实施结果）

- [x] 原版入口托管：Go 以 `admin_web.public_dir` 托管 SPA（根路径 index.html + assets），已实现。
- [x] 后台入口自定义路径：一期固定 `/admin`；`routine.Config` 的 backend_entrance 保存时
      仅允许保持 /admin（改路由会 404），配置文件驱动方案留待需要时做。
- [x] AI 辅助建表（crud/aiConfig、aiStream）：**P4 暂缓**（SSE 代理，端点未注册）。
- [x] 多语言：Go 沿用 yeast `lang/` go:embed 方案的思路，但 BuildAdmin 原版前端语言包
      随前端构建产出，后端未内置 loadlang（与 v2.3.9 前端实况一致，无调用方）。
- [x] Redis：一期进程内缓存 + token 入库（与 PHP mysql 驱动等价），Redis 驱动未接。
- [x] 前端产物：CRUD 生成写 `crud.web_dir` 指定的前端源码目录，需重新 pnpm build；
      未配置 web_dir 时只建表/菜单/运行时模块（生产可无前端源码）。

## 11. 冒烟与验收基线

- `tools/smoke`：28 个端点骨架断言（登录/菜单/各模块 index·select/错误码 303），
  支持 -record/-compare 结构级双跑比对（只比键集与类型，不比值）。
- 提交链：P0 底座 → P1 核心后台 → P2 会员 → P3 数据安全 → P4 CRUD 生成 → P5 收尾。


- [ ] 原版 `public/index.php` 入口区分静态页/API 的托管方式，Go 侧用 `admin_web.public_dir` 托管即可？（倾向是）
- [ ] 后台入口路径自定义（非 `/admin`）是否一期支持？（前端有 `{path}.php/...` 重写逻辑）
- [ ] AI 辅助建表（crud/aiConfig、aiStream）是否纳入 P4 范围。
- [ ] 多语言：PHP 按控制器加载语言包，Go 沿用 yeast `lang/` go:embed JSON 方案即可。
- [ ] Redis 缓存层：PHP Token/验证码/captcha 支持 Redis 驱动，Go 一期进程内+入库，二期视部署形态决定。
