// Package genreg 提供 CRUD 生成模块的运行时注册表。
//
// Go 的路由树在启动时固定，而 PHP 的 crud 生成「即生成即生效」。
// 为对齐该体验：生成结果以配置行存 ba_crud_log（status=success），本包把每张
// 生成表映射为一个 crud 实例，由 router 末尾的 /admin/* 兜底 dispatcher 按
// URL 的 <Module>.<Controller> 段动态派发（显式注册的路由优先级更高，不受影响）。
package genreg

import (
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
)

// ModuleConfig 是一条生成模块的持久化配置（存 ba_crud_log.fields JSON）。
type ModuleConfig struct {
	// ControllerPath 为 URL 的模块.控制器段（原样大小写），如 "test/Build"。
	ControllerPath string `json:"controller_path"`
	// Table 为业务表名（不含 ba_ 前缀）。
	Table string `json:"table"`
	// SearchFields 为 quickSearch 覆盖列。
	SearchFields []string `json:"search_fields"`
	// OrderBy 默认排序（空则 id DESC）。
	OrderBy string `json:"order_by"`
	// HiddenFields 列表/回显剔除列。
	HiddenFields []string `json:"hidden_fields"`
	// SelectFields 远程下拉展示列（select 端点用）。
	SelectFields []string `json:"select_fields"`
}

// TTL 缓存：dispatcher 每请求查库不现实；生成/删除时主动刷新，
// 30s 兜底覆盖外部改库的场景（对齐 sysconfig 的口径）。
const cacheTTL = 30 * time.Second

var (
	mu          sync.RWMutex
	modules     map[string]*crud.CRUD // key: 小写 "test/build"
	loadedAt    time.Time
	tableByName = map[string]string{}
)

// Reload 重新加载生成模块表。
func Reload() {
	local, tmap, err := load()
	if err != nil {
		log.Printf("WARN: genreg reload: %v", err)
		return
	}
	mu.Lock()
	modules = local
	tableByName = tmap
	loadedAt = time.Now()
	mu.Unlock()
}

func load() (map[string]*crud.CRUD, map[string]string, error) {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("crud_log")).
		Where(dbx.Eq("status", "success")).
		Desc("id").
		List(&rows)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]*crud.CRUD{}
	tmap := map[string]string{}
	for _, r := range rows {
		if b, ok := r["fields"].([]byte); ok {
			r["fields"] = string(b)
		}
		raw, _ := r["fields"].(string)
		var mc ModuleConfig
		if err := json.Unmarshal([]byte(raw), &mc); err != nil || mc.Table == "" || mc.ControllerPath == "" {
			continue // 非本机制写入的历史行（PHP 时代的表元数据）跳过
		}
		key := strings.ToLower(mc.ControllerPath)
		if _, dup := out[key]; dup {
			continue // 同一控制器重复生成时以最新（id DESC）为准
		}
		out[key] = crud.New(crud.Config{
			Table:        mc.Table,
			SearchFields: mc.SearchFields,
			OrderBy:      mc.OrderBy,
			HiddenFields: mc.HiddenFields,
		})
		if _, dupT := tmap[mc.Table]; !dupT {
			tmap[mc.Table] = key
		}
	}
	return out, tmap, nil
}

func get(key string) (*crud.CRUD, bool) {
	mu.RLock()
	defer mu.RUnlock()
	if modules == nil || time.Since(loadedAt) > cacheTTL {
		mu.RUnlock()
		Reload()
		mu.RLock()
	}
	c, ok := modules[key]
	return c, ok
}

// TableHasModule 判断某表是否已被生成占用（生成前查重）。
func TableHasModule(table string) bool {
	mu.RLock()
	loaded := modules != nil && time.Since(loadedAt) <= cacheTTL
	mu.RUnlock()
	if !loaded {
		Reload()
	}
	mu.RLock()
	defer mu.RUnlock()
	_, ok := tableByName[table]
	return ok
}

// Dispatch 是 /admin/* 兜底 handler：URL 未命中显式路由时按生成模块表派发。
// 路径形如 /admin/test.Build/index → key "test/build"。
func Dispatch(c *xf.Context) error {
	path := strings.TrimPrefix(c.Path(), "/index.php")
	rest := strings.TrimPrefix(path, "/admin/")
	i := strings.LastIndexByte(rest, '/')
	if i <= 0 {
		return notFound(c)
	}
	controller, action := rest[:i], rest[i+1:]
	// URL 段是点分多级控制器 e2e.E2eBook，与 auth_rule.name / ModuleConfig 的斜杠形式统一。
	mod, ok := get(strings.ToLower(strings.ReplaceAll(controller, ".", "/")))
	if !ok {
		return notFound(c)
	}
	h := actionHandler(mod, action)
	if h == nil {
		return notFound(c)
	}
	return h(c)
}

func notFound(c *xf.Context) error {
	return response.Fail(c, "record not found (404)")
}

// actionHandler 对齐通用 CRUD trait 的动作集合（index/add/edit/del/sortable/select）。
func actionHandler(mod *crud.CRUD, action string) func(*xf.Context) error {
	switch strings.ToLower(action) {
	case "index":
		return mod.Index
	case "add":
		return mod.Add
	case "edit":
		return mod.Edit
	case "del":
		return mod.Del
	case "sortable":
		return mod.Sortable
	case "select":
		return mod.Index // 生成模块的 select 走 index 的 select=1 分支
	}
	return nil
}
