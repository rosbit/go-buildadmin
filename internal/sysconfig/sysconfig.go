// Package sysconfig 提供 ba_config（系统配置）的读取缓存。
//
// 复刻 PHP app\admin\model\Config 的 cacheTag 机制：配置写入后清缓存，
// 读取走内存缓存，避免每次请求都全表扫描。PHP 侧改配置不会通知 Go，
// 因此额外保留一个较短的 TTL 作为兜底。
package sysconfig

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// Item 是 ba_config 的一行（字段名与前端/DB 列一致）。
type Item struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Title    string `json:"title"`
	Tip      string `json:"tip"`
	Type     string `json:"type"`
	Value    string `json:"value"`
	Content  string `json:"content"`
	Rule     string `json:"rule"`
	Extend   string `json:"extend"`
	AllowDel int64  `json:"allow_del"`
	Weigh    int64  `json:"weigh"`
}

const cacheTTL = 30 * time.Second

var (
	mu       sync.RWMutex
	items    []Item
	byName   map[string]Item
	cachedAt time.Time
)

// All 返回全部配置项（按 weigh 倒序，与 PHP get_sys_config 的默认排序一致）。
func All() ([]Item, error) {
	mu.RLock()
	if items != nil && time.Since(cachedAt) < cacheTTL {
		out := items
		mu.RUnlock()
		return out, nil
	}
	mu.RUnlock()

	mu.Lock()
	defer mu.Unlock()
	if items != nil && time.Since(cachedAt) < cacheTTL {
		return items, nil
	}

	var rows []map[string]interface{}
	if err := dbx.XStmt(db.T("config")).Desc("weigh").Asc("id").List(&rows); err != nil {
		return nil, err
	}
	list := make([]Item, 0, len(rows))
	index := make(map[string]Item, len(rows))
	for _, r := range rows {
		it := Item{
			ID:       num(r["id"]),
			Name:     str(r["name"]),
			Group:    str(r["group"]),
			Title:    str(r["title"]),
			Tip:      str(r["tip"]),
			Type:     str(r["type"]),
			Value:    str(r["value"]),
			Content:  str(r["content"]),
			Rule:     str(r["rule"]),
			Extend:   str(r["extend"]),
			AllowDel: num(r["allow_del"]),
			Weigh:    num(r["weigh"]),
		}
		list = append(list, it)
		index[it.Name] = it
	}
	items = list
	byName = index
	cachedAt = time.Now()
	return list, nil
}

// ByName 返回 name→配置项 的映射（带缓存）。
func ByName() (map[string]Item, error) {
	if _, err := All(); err != nil {
		return nil, err
	}
	mu.RLock()
	defer mu.RUnlock()
	return byName, nil
}

// Get 返回指定配置项的原始 value；不存在时返回 def。
func Get(name, def string) string {
	m, err := ByName()
	if err != nil {
		return def
	}
	if it, ok := m[name]; ok {
		return it.Value
	}
	return def
}

// GetItem 返回指定配置项。
func GetItem(name string) (Item, bool) {
	m, err := ByName()
	if err != nil {
		return Item{}, false
	}
	it, ok := m[name]
	return it, ok
}

// Invalidate 清空缓存（配置写入后调用）。
func Invalidate() {
	mu.Lock()
	items = nil
	byName = nil
	cachedAt = time.Time{}
	mu.Unlock()
}

// str 把 xorm map 扫描出的 []byte 转成 string。
func str(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

// num 把数值列统一成 int64。
func num(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}
