// 远程下拉的树形选项：复刻 ba\Tree 的 getTreeArray + assembleTree。
//
// 下拉组件（web/src/components/baInput/components/remoteSelect.vue）渲染的是纯文本 option，
// 层级靠 name 字段里的 ├/└/│ 与空格缩进表达（CSS 用 white-space:pre 保住空格），
// 所以必须把 BuildTree 的嵌套结构「摊平 + 装饰」，不能直接回 children 树。
package auth

import "strings"

var treeIcons = []string{"│", "├", "└"}

// TreeSelectFlat 摊平并装饰 field（分组用 name，菜单用 title），顺序为深度优先：父、子、孙……
// 上级不存在的孤儿行会随 BuildTree 一起丢掉（PHP 的 assembleChild 把它提到顶级）；线上分组无孤儿。
func TreeSelectFlat(nodes []map[string]interface{}, field string) []map[string]interface{} {
	decorateTreeNames(nodes, field, 0, false)
	return flattenTreeRows(nodes)
}

// level 在进入时自增：顶层是 1（不装饰），第二层起才加树枝符号。
func decorateTreeNames(nodes []map[string]interface{}, field string, level int, superiorEnd bool) {
	level++
	total := len(nodes)
	for i, n := range nodes {
		last := i+1 == total
		prefix := treeIcons[1]
		if last {
			prefix = treeIcons[2]
		}
		name := asString(n[field])
		switch {
		case level == 2:
			n[field] = strings.Repeat(" ", 4) + prefix + name
		case level >= 3:
			bar := ""
			if !superiorEnd {
				bar = treeIcons[0]
			}
			n[field] = strings.Repeat(" ", 4) + bar + strings.Repeat(" ", (level-2)*4) + prefix + name
		}
		if kids := treeChildren(n); len(kids) > 0 {
			decorateTreeNames(kids, field, level, last)
		}
	}
}

func flattenTreeRows(nodes []map[string]interface{}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(nodes))
	for _, n := range nodes {
		kids := treeChildren(n)
		// PHP 的 assembleChild 只塞 children；parent 是 BuildTree 自己加的，摊平时去掉。
		delete(n, "children")
		delete(n, "parent")
		out = append(out, n)
		if len(kids) > 0 {
			out = append(out, flattenTreeRows(kids)...)
		}
	}
	return out
}

func treeChildren(n map[string]interface{}) []map[string]interface{} {
	kids, _ := n["children"].([]map[string]interface{})
	return kids
}
