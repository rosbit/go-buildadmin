package crudgen

import (
	"fmt"
	"strings"
)

// typeSpec 是一种 designType 的生成形态（对照前端 views/backend/crud/index.ts 的 designTypes 默认）。
type typeSpec struct {
	column    func(f FieldItem, label string, g *genFiles) string
	formItem  func(f FieldItem, label string, g *genFiles) string
	rule      func(f FieldItem, label string, g *genFiles) []string
	def       func(f FieldItem) string
	bigDialog bool
	noDblEdit bool
}

func fieldTypeOf(f FieldItem) typeSpec {
	if s, ok := specs[f.DesignType]; ok {
		return s
	}
	return specs["string"]
}

var specs = map[string]typeSpec{}

func init() {
	col := func(f FieldItem, label, operator, extra string) string {
		s := fmt.Sprintf("            { label: %s, prop: '%s', align: 'center', operator: %s", label, f.Name, quoteOp(operator))
		if extra != "" {
			s += ", " + extra
		}
		return s + " },"
	}
	inCol := func(f FieldItem, label string, g *genFiles) string {
		return col(f, label, "LIKE", "operatorPlaceholder: t('Fuzzy query')")
	}
	dictOpts := func(f FieldItem, g *genFiles) string {
		// comment 字典 → [{label:t('pfx name key'), value:'key'}]
		d, _ := ParseCommentDict(f.Name, f.Comment)
		items := make([]string, 0, len(d.Pairs))
		for _, p := range d.Pairs {
			items = append(items, fmt.Sprintf("{ label: t('%s%s %s'), value: '%s' }", g.pfx(), f.Name, escQ(p[0]), escQ(p[0])))
		}
		if len(items) == 0 {
			return "[]"
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	replaceValue := func(f FieldItem, g *genFiles) string {
		d, _ := ParseCommentDict(f.Name, f.Comment)
		items := make([]string, 0, len(d.Pairs))
		for _, p := range d.Pairs {
			items = append(items, fmt.Sprintf("%s: t('%s%s %s')", escQ(p[0]), g.pfx(), f.Name, escQ(p[0])))
		}
		if len(items) == 0 {
			return ""
		}
		return "replaceValue: { " + strings.Join(items, ", ") + " }"
	}

	specs["pk"] = typeSpec{
		column: func(f FieldItem, label string, g *genFiles) string {
			return col(f, "'ID'", "=", "operatorPlaceholder: t('Id'), width: 70")
		},
	}
	specs["spk"] = specs["pk"]
	specs["string"] = typeSpec{
		column:   inCol,
		formItem: plainItem("string"),
		rule:     reqRule,
		def:      strDef,
	}
	specs["password"] = typeSpec{
		formItem: plainItem("password"),
		rule: func(f FieldItem, label string, g *genFiles) []string {
			return []string{fmt.Sprintf("%s: [{ required: true, message: t('Please input field', { field: t('%s') }), trigger: 'blur' }],", f.Name, "Password")}
		},
		def: strDef,
	}
	specs["number"] = typeSpec{
		column:   func(f FieldItem, l string, g *genFiles) string { return col(f, l, "RANGE", "") },
		formItem: plainItem("number"),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: 0", f.Name) },
	}
	specs["float"] = specs["number"]
	specs["weigh"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "RANGE", "sortable: 'custom', width: 80")
		},
		formItem: plainItem("number"),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: 0", f.Name) },
	}
	specs["textarea"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "LIKE", "show: false, tooltip: true, operatorPlaceholder: t('Fuzzy query')")
		},
		formItem: plainItem("textarea"),
		def:      strDef,
	}
	specs["array"] = typeSpec{
		formItem: plainItem("array"),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: [{ key: '', value: '' }]", f.Name) },
	}
	specs["datetime"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "RANGE", "render: 'datetime', sortable: 'custom', width: 160")
		},
		formItem: plainItem("datetime"),
		def:      strDef,
	}
	specs["timestamp"] = specs["datetime"]
	specs["date"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "RANGE", "render: 'datetime', timeFormat: 'date', sortable: 'custom', width: 120")
		},
		formItem: plainItem("date"),
		def:      strDef,
	}
	specs["time"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "RANGE", "render: 'datetime', timeFormat: 'time', sortable: 'custom', width: 100")
		},
		formItem: plainItem("time"),
		def:      strDef,
	}
	specs["year"] = typeSpec{
		column:   func(f FieldItem, l string, g *genFiles) string { return col(f, l, "RANGE", "width: 90") },
		formItem: plainItem("year"),
		def:      strDef,
	}
	specs["radio"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "=", "render: 'tag', "+replaceValue(f, g))
		},
		formItem: dictItem("radio", dictOpts),
		def:      strDef,
	}
	specs["select"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "=", "render: 'tag', "+replaceValue(f, g))
		},
		formItem: dictItem("select", dictOpts),
		def:      strDef,
	}
	specs["checkbox"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "FIND_IN_SET", "render: 'tags', "+replaceValue(f, g))
		},
		formItem: dictItem("checkbox", dictOpts),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: []", f.Name) },
	}
	specs["selects"] = specs["checkbox"]
	specs["switch"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "=", "render: 'switch', custom: { 0: 'danger', 1: 'success' }, "+replaceValue(f, g))
		},
		formItem:  plainItem("switch"),
		noDblEdit: true,
		def:       func(f FieldItem) string { return fmt.Sprintf("%s: 1", f.Name) },
	}
	specs["image"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "false", "render: 'image', showOverflowTooltip: false")
		},
		formItem: plainItem("image"),
		def:      strDef,
	}
	specs["images"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "false", "render: 'images', showOverflowTooltip: false")
		},
		formItem: plainItem("images"),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: []", f.Name) },
	}
	specs["file"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "false", "render: 'url', show: false")
		},
		formItem: plainItem("file"),
		def:      strDef,
	}
	specs["files"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "false", "render: 'url', show: false")
		},
		formItem: plainItem("files"),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: []", f.Name) },
	}
	specs["icon"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "LIKE", "render: 'icon', operatorPlaceholder: t('Fuzzy query')")
		},
		formItem: plainItem("icon"),
		def:      strDef,
	}
	specs["color"] = typeSpec{
		column:   func(f FieldItem, l string, g *genFiles) string { return col(f, l, "=", "render: 'color'") },
		formItem: plainItem("color"),
		def:      strDef,
	}
	specs["editor"] = typeSpec{
		column:    func(f FieldItem, l string, g *genFiles) string { return col(f, l, "false", "show: false") },
		formItem:  plainItem("editor"),
		bigDialog: true,
		def:       strDef,
	}
	specs["remoteSelect"] = typeSpec{
		column:   func(f FieldItem, l string, g *genFiles) string { return col(f, l, "=", "render: 'tags'") },
		formItem: remoteItem(false),
		def:      strDef,
	}
	specs["remoteSelects"] = typeSpec{
		column:   func(f FieldItem, l string, g *genFiles) string { return col(f, l, "FIND_IN_SET", "render: 'tags'") },
		formItem: remoteItem(true),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: []", f.Name) },
	}
	specs["city"] = typeSpec{
		column: func(f FieldItem, l string, g *genFiles) string {
			return col(f, l, "LIKE", fmt.Sprintf("prop: '%s_text', operator: false, show: false", f.Name))
		},
		formItem: plainItem("city"),
		def:      func(f FieldItem) string { return fmt.Sprintf("%s: []", f.Name) },
	}
}

func quoteOp(op string) string {
	if op == "false" || op == "=" || op == "LIKE" || op == "RANGE" || op == "FIND_IN_SET" {
		if op == "false" {
			return "false"
		}
		return "'" + op + "'"
	}
	return "'" + op + "'"
}

func plainItem(t string) func(f FieldItem, l string, g *genFiles) string {
	return func(f FieldItem, l string, g *genFiles) string {
		return fmt.Sprintf("            <FormItem :label=\"%s\" type=\"%s\" prop=\"%s\" v-model=\"baTable.form.items!.%s\" />", l, t, f.Name, f.Name)
	}
}

func dictItem(t string, opts func(FieldItem, *genFiles) string) func(f FieldItem, l string, g *genFiles) string {
	return func(f FieldItem, l string, g *genFiles) string {
		return fmt.Sprintf("            <FormItem :label=\"%s\" type=\"%s\" prop=\"%s\" v-model=\"baTable.form.items!.%s\" :options=%s />",
			l, t, f.Name, f.Name, opts(f, g))
	}
}

func remoteItem(multiple bool) func(f FieldItem, l string, g *genFiles) string {
	return func(f FieldItem, l string, g *genFiles) string {
		attr := remoteAttr(f)
		m := "false"
		if multiple {
			m = "true"
		}
		return fmt.Sprintf("            <FormItem :label=\"%s\" type=\"remoteSelect\" prop=\"%s\" v-model=\"baTable.form.items!.%s\" :attr=%s :multiple=\"%s\" />",
			l, f.Name, f.Name, attr, m)
	}
}

// remoteAttr 从字段 form 配置生成 remoteSelect 属性对象。
func remoteAttr(f FieldItem) string {
	parts := []string{}
	if v := str(f.Form["remote-url"]); v != "" {
		parts = append(parts, "remoteUrl: "+tsStr(v))
	}
	if v := str(f.Form["remote-field"]); v != "" {
		parts = append(parts, "field: "+tsStr(v))
	}
	if v := str(f.Form["remote-pk"]); v != "" {
		parts = append(parts, "pk: "+tsStr(v))
	}
	if v := str(f.Form["relation-primary-key"]); v != "" {
		parts = append(parts, "primaryKey: "+tsStr(v))
	}
	if len(parts) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func tsStr(s string) string { return "'" + escQ(s) + "'" }

func reqRule(f FieldItem, label string, g *genFiles) []string {
	if f.Null || f.DesignType == "pk" || f.DesignType == "weigh" {
		return nil
	}
	return []string{fmt.Sprintf("%s: [{ required: true, message: t('Please input field', { field: %s }), trigger: 'blur' }],", f.Name, label)}
}

func strDef(f FieldItem) string { return "" }

func escQ(s string) string { return strings.ReplaceAll(s, "'", "\\'") }
