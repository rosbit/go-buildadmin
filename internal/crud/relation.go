// PHP 的后台列表把 belongsTo 关联用 withJoin 并进每一行（前端列 prop 就是 cmsCustype.name
// 这种点号路径），联表同时让「按关联列搜索」生效。Go 的通用 CRUD 不拼 JOIN SQL，
// 这里用「批量取关联行 + 内存并列」复刻同样的响应形状，搜索条件改写成
// 「本表外键 IN (关联表里匹配到的键)」，与 PHP 联表 WHERE 等价。
package crud

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/db"
)

// Relation 声明一条 belongsTo 关联，取值来自 PHP 模型的关系方法与控制器里的
// withJoinTable / visible（或关联查询闭包里的 field）。
type Relation struct {
	Key      string   // 响应里的键，等于 PHP 的关系方法名，如 cmsCustype
	Table    string   // 关联表，如 ba_cms_custype
	FK       string   // 本表的外键列，如 cms_custype_id
	OwnerKey string   // 关联表被引用的列，留空为 id（PHP belongsTo 的第三个参数）
	Fields   []string // 带出的列，即 PHP visible 的那几项
}

func (rel Relation) ownerKey() string {
	if rel.OwnerKey == "" {
		return "id"
	}
	return rel.OwnerKey
}

// searchConds 生成列表 WHERE。关联列条件（cmsCustype.name 这种）先在关联表上跑同样的条件
// 拿到键集合，再落到本表外键的 IN 上。noMatch=true 表示某个关联条件在关联表里一行都没匹配上，
// 此时 PHP 的 LEFT JOIN + WHERE 同样筛不出任何行，列表必为空。
func (crud *CRUD) searchConds(filters []searchCond) (conds []dbx.Cond, noMatch bool, err error) {
	plain, groups := splitSearchFilters(crud.cfg.Relations, filters)
	conds = buildSearchConds(plain)
	for _, rel := range crud.cfg.Relations {
		fs, ok := groups[rel.Key]
		if !ok {
			continue
		}
		ids, err := relationKeys(rel, fs)
		if err != nil {
			return nil, false, err
		}
		if len(ids) == 0 {
			return nil, true, nil
		}
		conds = append(conds, dbx.In(rel.FK, ids...))
	}
	return conds, false, nil
}

// splitSearchFilters 把条件分成「本表列」与「按关联列」两堆，关联条件按 Relation.Key 分组：
// 同一关联的多个条件必须落在同一行关联数据上，这才与 PHP 的单次联表 WHERE 同义。
// 点号前不是已声明关联的字段（如脏数据里的 a.b）留在 plain 里，行为与没有关联时一致。
func splitSearchFilters(relations []Relation, filters []searchCond) (plain []searchCond, groups map[string][]searchCond) {
	groups = map[string][]searchCond{}
	byKey := make(map[string]Relation, len(relations))
	for _, rel := range relations {
		byKey[rel.Key] = rel
	}
	for _, f := range filters {
		key, sub, hasDot := strings.Cut(f.Field, ".")
		rel, isRel := byKey[key]
		if !hasDot || !isRel || sub == "" {
			plain = append(plain, f)
			continue
		}
		f.Field = sub
		groups[rel.Key] = append(groups[rel.Key], f)
	}
	return plain, groups
}

// relationKeys 在关联表上跑条件，返回被引用列的值集合。
func relationKeys(rel Relation, filters []searchCond) ([]interface{}, error) {
	stmt := dbx.XStmt(db.T(rel.Table))
	for _, cond := range buildSearchConds(filters) {
		stmt = stmt.Where(cond)
	}
	var rows []map[string]interface{}
	if err := stmt.Cols(rel.ownerKey()).List(&rows); err != nil {
		return nil, err
	}
	out := make([]interface{}, 0, len(rows))
	for _, r := range rows {
		normalizeRow(r)
		v := r[rel.ownerKey()]
		if relKey(v) == "" {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// attachRelations 按外键批量取关联行并进每一行，形状与 PHP withJoin 一致：
// {"cmsCustype":{"name":"大科技领域"}}。外键为空或关联行不存在时给空对象——
// PHP 的 LEFT JOIN 在这些列上是 NULL，前端 tags 渲染成空白，显示一致。
// 只带 Fields 声明的列（PHP 的 visible/field 闭包），不把关联表整行下发。
func (crud *CRUD) attachRelations(rows []map[string]interface{}) error {
	for _, rel := range crud.cfg.Relations {
		byKey, err := fetchRelationRows(rel, rows)
		if err != nil {
			return err
		}
		for _, r := range rows {
			obj := map[string]interface{}{}
			if src, ok := byKey[relKey(r[rel.FK])]; ok {
				for _, f := range rel.Fields {
					obj[f] = src[f]
				}
			}
			r[rel.Key] = obj
		}
	}
	return nil
}

func fetchRelationRows(rel Relation, rows []map[string]interface{}) (map[string]map[string]interface{}, error) {
	vals := make([]interface{}, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		k := relKey(r[rel.FK])
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		vals = append(vals, r[rel.FK])
	}
	out := make(map[string]map[string]interface{}, len(vals))
	if len(vals) == 0 {
		return out, nil
	}
	var relRows []map[string]interface{}
	if err := dbx.XStmt(db.T(rel.Table)).Where(dbx.In(rel.ownerKey(), vals...)).List(&relRows); err != nil {
		return nil, err
	}
	for _, r := range relRows {
		normalizeRow(r)
		out[relKey(r[rel.ownerKey()])] = r
	}
	return out, nil
}

// relKey 把外键/被引用列归一成字符串做内存等值匹配：
// map 扫描出来的数字列可能是 int64，URL 传回的键是字符串，两者要能对上。
func relKey(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []byte:
		return string(x)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}
