package crudgen

import (
	"fmt"
	"regexp"
	"strings"
)

// FieldItem 是设计器/自省共用的字段结构（对齐 PHP parseTableColumns 输出与
// 前端 web/src/views/backend/crud/index.ts 的 FieldItem）。
type FieldItem struct {
	Name          string                 `json:"name"`
	Title         string                 `json:"title"`
	Type          string                 `json:"type"`     // SQL 基础类型：int/varchar/enum…
	DataType      string                 `json:"dataType"` // 完整定义：enum('a','b') / decimal(5,2)
	Length        int                    `json:"length"`
	Precision     int                    `json:"precision"`
	Scale         int                    `json:"scale"`
	Default       interface{}            `json:"default"`
	DefaultType   string                 `json:"defaultType"` // INPUT/EMPTY STRING/NULL/NONE
	Null          bool                   `json:"null"`
	PrimaryKey    bool                   `json:"primaryKey"`
	Unsigned      bool                   `json:"unsigned"`
	AutoIncrement bool                   `json:"autoIncrement"`
	Comment       string                 `json:"comment"`
	DesignType    string                 `json:"designType"`
	Table         map[string]interface{} `json:"table"`
	Form          map[string]interface{} `json:"form"`
}

// inputRule 条目：复刻 Helper::$inputTypeRule（命中顺序即优先级）。
type inputRule struct {
	types      []string
	columnType []string
	suffix     []string
	value      string
}

var inputTypeRule = []inputRule{
	{types: []string{"tinyint", "int", "enum"}, suffix: []string{"switch", "toggle"}, value: "switch"},
	{columnType: []string{"tinyint(1)", "char(1)", "tinyint(1) unsigned"}, suffix: []string{"switch", "toggle"}, value: "switch"},
	{types: []string{"longtext", "text", "mediumtext", "smalltext", "tinytext", "bigtext"}, suffix: []string{"content", "editor"}, value: "editor"},
	{types: []string{"varchar"}, suffix: []string{"textarea", "multiline", "rows"}, value: "textarea"},
	{suffix: []string{"array"}, value: "array"},
	{types: []string{"int"}, suffix: []string{"time", "datetime"}, value: "timestamp"},
	{types: []string{"datetime", "timestamp"}, value: "datetime"},
	{types: []string{"date"}, value: "date"},
	{types: []string{"year"}, value: "year"},
	{types: []string{"time"}, value: "time"},
	{suffix: []string{"select", "list", "data"}, value: "select"},
	{suffix: []string{"selects", "multi", "lists"}, value: "selects"},
	{suffix: []string{"_id"}, value: "remoteSelect"},
	{suffix: []string{"_ids"}, value: "remoteSelects"},
	{suffix: []string{"city"}, value: "city"},
	{suffix: []string{"image", "avatar"}, value: "image"},
	{suffix: []string{"images", "avatars"}, value: "images"},
	{suffix: []string{"file"}, value: "file"},
	{suffix: []string{"files"}, value: "files"},
	{suffix: []string{"icon"}, value: "icon"},
	{columnType: []string{"tinyint(1)", "char(1)", "tinyint(1) unsigned"}, suffix: []string{"status", "state", "type"}, value: "radio"},
	{suffix: []string{"number", "int", "num"}, value: "number"},
	{types: []string{"bigint", "int", "mediumint", "smallint", "tinyint", "decimal", "double", "float"}, value: "number"},
	{types: []string{"longtext", "text", "mediumtext", "smalltext", "tinytext", "bigtext"}, value: "textarea"},
	{types: []string{"enum"}, value: "radio"},
	{types: []string{"set"}, value: "checkbox"},
	{suffix: []string{"color"}, value: "color"},
}

// GuessDesignType 从已有表的列反推 designType（复刻 Helper 的推断顺序，
// 外加特殊名规则：含 id 且自增→pk；weigh→weigh；时间列名→timestamp）。
func GuessDesignType(c Column) string {
	name := strings.ToLower(c.ColumnName)
	if c.Key == "PRI" {
		if c.Extra == "auto_increment" && (name == "id" || strings.HasSuffix(name, "_id")) {
			return "pk"
		}
	}
	if name == "weigh" {
		return "weigh"
	}
	switch name {
	case "create_time", "update_time", "createtime", "updatetime":
		if c.DataType == "int" || c.DataType == "bigint" {
			return "timestamp"
		}
	}
	ct := strings.ToLower(c.ColumnType)
	for _, r := range inputTypeRule {
		if len(r.types) > 0 && !contains(r.types, c.DataType) {
			continue
		}
		if len(r.columnType) > 0 && !contains(r.columnType, ct) {
			continue
		}
		if len(r.suffix) > 0 {
			hit := false
			for _, s := range r.suffix {
				if strings.HasSuffix(name, s) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		// 至少要有 type/column_type/suffix 之一参与，纯空规则（无匹配维度）不成立。
		if len(r.types) == 0 && len(r.columnType) == 0 && len(r.suffix) == 0 {
			continue
		}
		return r.value
	}
	return "string"
}

// ColumnToFieldItem 把自省列转成设计器 FieldItem（对齐 PHP parseTableColumns）。
func ColumnToFieldItem(c Column) FieldItem {
	f := FieldItem{
		Name:          c.ColumnName,
		Title:         c.ColumnComment,
		Type:          c.DataType,
		DataType:      c.ColumnType,
		Length:        c.Length,
		Precision:     c.Precision,
		Scale:         c.Scale,
		Null:          c.IsNullable,
		PrimaryKey:    c.Key == "PRI",
		Unsigned:      strings.Contains(c.ColumnType, "unsigned"),
		AutoIncrement: c.Extra == "auto_increment",
		Comment:       c.ColumnComment,
		Table:         map[string]interface{}{},
		Form:          map[string]interface{}{},
	}
	if c.ColumnDefault != nil {
		f.Default = *c.ColumnDefault
		if *c.ColumnDefault == "" {
			f.DefaultType = "EMPTY STRING"
		} else {
			f.DefaultType = "INPUT"
		}
	} else if c.IsNullable {
		f.Default = nil
		f.DefaultType = "NULL"
	} else {
		f.DefaultType = "NONE"
	}
	f.DesignType = GuessDesignType(c)
	return f
}

// ── comment 字典解析（Helper::getDictData 同款）──

// DictEntry 是 comment「标题:键=值,键2=值2」解析结果。
type DictEntry struct {
	Title string
	Pairs [][2]string
}

// ParseCommentDict comment 含 : , = 三字符时按字典解析；否则整体作为标题。
func ParseCommentDict(name, comment string) (DictEntry, bool) {
	if comment == "" {
		return DictEntry{}, false
	}
	c := strings.NewReplacer("，", ",", "：", ":").Replace(comment)
	if strings.Contains(strings.ToLower(c), ":") && strings.Contains(strings.ToLower(c), ",") && strings.Contains(strings.ToLower(c), "=") {
		parts := strings.SplitN(c, ":", 2)
		d := DictEntry{Title: parts[0]}
		for _, kv := range strings.Split(parts[1], ",") {
			kvs := strings.SplitN(kv, "=", 2)
			if len(kvs) == 2 {
				d.Pairs = append(d.Pairs, [2]string{strings.TrimSpace(kvs[0]), strings.TrimSpace(kvs[1])})
			}
		}
		return d, true
	}
	return DictEntry{Title: comment}, false
}

// ── 生成路径派生（Helper::parseNameData / parseWebDirNameData 简化版）──

var phpReserved = map[string]bool{
	"abstract": true, "and": true, "array": true, "as": true, "break": true, "callable": true,
	"case": true, "catch": true, "class": true, "clone": true, "const": true, "continue": true,
	"declare": true, "default": true, "do": true, "echo": true, "else": true, "elseif": true,
	"empty": true, "enddeclare": true, "endfor": true, "endforeach": true, "endif": true,
	"endswitch": true, "endwhile": true, "eval": true, "exit": true, "extends": true,
	"final": true, "finally": true, "fn": true, "for": true, "foreach": true, "function": true,
	"global": true, "goto": true, "if": true, "implements": true, "include": true,
	"include_once": true, "instanceof": true, "insteadof": true, "interface": true,
	"isset": true, "list": true, "namespace": true, "new": true, "or": true, "print": true,
	"private": true, "protected": true, "public": true, "require": true, "require_once": true,
	"return": true, "static": true, "switch": true, "throw": true, "trait": true, "try": true,
	"unset": true, "use": true, "var": true, "while": true, "xor": true, "yield": true,
	"int": true, "float": true, "bool": true, "string": true, "true": true, "false": true, "null": true,
}

// PathData parseNameData 结果：模型/控制器/验证器/视图/语言目录。
type PathData struct {
	LastName       string   // 控制器类名（Ucfirst）
	OriginalName   string   // 原样末段
	Path           []string // 目录段（小写）
	ControllerFile string   // app/admin/controller/test/Demo.php
	Views          string   // test/demo（web/src/views/backend 下相对）
	Lang           string   // test/demo（lang/backend/{lang} 下相对）
	MenuName       string   // test/demo
}

// ParseName 从表名派生生成路径（用户自定义优先传入；此处实现默认派生 + 校验）。
func ParseName(name string) (*PathData, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("表名/控制器名不能为空")
	}
	// 逐段规整：目录段小写、末段 ucfirst；反斜杠与斜杠统一。
	segs := strings.Split(strings.ReplaceAll(name, "\\", "/"), "/")
	out := &PathData{}
	for i, s := range segs {
		if s == "" {
			return nil, fmt.Errorf("路径格式错误")
		}
		if !identRe.MatchString(s) {
			return nil, fmt.Errorf("路径段不合法: %s", s)
		}
		if i < len(segs)-1 {
			out.Path = append(out.Path, strings.ToLower(s))
		} else {
			out.OriginalName = s
			out.LastName = ucfirst(strings.ToLower(s))
		}
	}
	if phpReserved[strings.ToLower(out.LastName)] {
		return nil, fmt.Errorf("类名命中保留字: %s", out.LastName)
	}
	out.ControllerFile = "app/admin/controller/" + strings.Join(append(out.Path, out.LastName), "/") + ".php"
	out.Views = strings.Join(append(append([]string{}, out.Path...), strings.ToLower(out.OriginalName)), "/")
	out.Lang = out.Views
	out.MenuName = out.Views
	return out, nil
}

var identRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func ucfirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// PathJoined 返回 URL 模块.控制器段（如 "test/Build"，末段保留首字母大写）。
func (pd *PathData) PathJoined() string {
	return strings.Join(append(append([]string{}, pd.Path...), pd.LastName), "/")
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
