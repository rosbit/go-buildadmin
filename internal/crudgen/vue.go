package crudgen

import (
	"fmt"
	"strings"
)

// renderFrontend 产出四个前端文件内容（key 为 web 目录相对路径）：
// index.vue / popupForm.vue / 语言包 en / zh-cn。
// 形状对齐 PHP crud 生成页（baTableClass + baTableApi + defaultOptButtons），
// 无需 WEB 终端 prettier——模板本身已按前端仓库风格排版。
func renderFrontend(d Design, pd *PathData) (map[string]string, error) {
	g := &genFiles{d: d, pd: pd,
		dictEn: map[string]string{}, dictCn: map[string]string{}}
	g.build()

	url := "/admin/" + pd.PathJoined() + "/"
	apiImportDir := strings.Join(pd.Path, "/") + "/" + strings.ToLower(pd.OriginalName)

	out := map[string]string{
		"src/views/backend/" + pd.Views + "/index.vue":     g.indexVue(url, apiImportDir),
		"src/views/backend/" + pd.Views + "/popupForm.vue": g.popupFormVue(apiImportDir),
		"src/lang/backend/en/" + pd.Lang + ".ts":           g.langTS(g.dictEn),
		"src/lang/backend/zh-cn/" + pd.Lang + ".ts":        g.langTS(g.dictCn),
	}
	return out, nil
}

type genFiles struct {
	quickSearchZh  []string
	d              Design
	pd             *PathData
	columns        []string // index.vue tableColumn 条目
	formItems      []string // popupForm.vue FormItem 条目
	formRules      []string
	formDefaults   []string
	dictEn, dictCn map[string]string
	notEdit        []string // dblClickNotEditColumn
	bigDialog      bool
	hasWeigh       bool
	needCity       bool
}

// build 依据字段设计拼出列与表单项的 TS 片段。
func (g *genFiles) build() {
	// 语言包基础条目
	g.addDict("Id", "ID")
	for _, f := range g.d.Fields {
		g.fieldDict(f)
	}
	g.quickSearchZh = nil

	colSet := stringSet(g.d.Table.ColumnFields)
	formSet := stringSet(g.d.Table.FormFields)
	quickSet := map[string]bool{}
	for _, q := range g.d.Table.QuickSearchFields {
		quickSet[q] = true
	}

	for _, f := range g.d.Fields {
		inCol := len(colSet) == 0 || colSet[f.Name]
		inForm := len(formSet) == 0 || formSet[f.Name]
		tf := fieldTypeOf(f)
		label := "t('" + g.pfx() + f.Name + "')"
		if f.Name == g.pkName() {
			label = "'ID'"
			inForm = false // 主键不进表单
		}
		if _, inQuick := quickSet[f.Name]; inQuick {
			d, _ := ParseCommentDict(f.Name, f.Comment)
			title := d.Title
			if title == "" {
				title = f.Comment
			}
			if title == "" {
				title = f.Name
			}
			g.quickSearchZh = append(g.quickSearchZh, title)
		}
		if inCol && tf.column != nil {
			g.columns = append(g.columns, tf.column(f, label, g))
		}
		if inForm && tf.formItem != nil {
			g.formItems = append(g.formItems, tf.formItem(f, label, g))
			if tf.rule != nil {
				g.formRules = append(g.formRules, tf.rule(f, label, g)...)
			}
			if tf.def != nil {
				g.formDefaults = append(g.formDefaults, tf.def(f))
			}
			if tf.bigDialog {
				g.bigDialog = true
			}
		}
		if tf.noDblEdit {
			g.notEdit = append(g.notEdit, "'"+f.Name+"'")
		}
		if f.DesignType == "weigh" {
			g.hasWeigh = true
		}
		if f.DesignType == "city" {
			g.needCity = true
		}
	}
	// 操作列
	buttons := "['edit', 'delete']"
	if g.hasWeigh {
		buttons = "['weigh-sort', 'edit', 'delete']"
	}
	// 原版语言包键：'quick Search Fields'（zh 顿号拼接、en 逗号拼接）
	qsfEn := strings.Join(g.d.Table.QuickSearchFields, ",")
	qsfZh := strings.Join(g.quickSearchZh, "、")
	if qsfZh == "" {
		qsfZh = qsfEn
	}
	g.dictEn["quick Search Fields"] = qsfEn
	g.dictCn["quick Search Fields"] = qsfZh

	_ = buttons // 按钮配置已收敛到 optButtons 变量（index.vue script 头部定义）
	g.columns = append(g.columns, "            {\n                label: t('Operate'),\n                align: 'center',\n                width: '130',\n                render: 'buttons',\n                fixed: 'right',\n                buttons: optButtons,\n                operator: false,\n            },")
}

func (g *genFiles) pkName() string {
	for _, f := range g.d.Fields {
		if f.PrimaryKey && f.AutoIncrement {
			return f.Name
		}
	}
	for _, f := range g.d.Fields {
		if f.PrimaryKey {
			return f.Name
		}
	}
	return "id"
}

// pfx 是 t() 的页面命名空间：原版 webTranslate = implode('.', lang) . '.'，
// 即「demo.demonote.」——语言包文件路径经 handleMsglist 嵌套出该命名空间，
// 所以包内键是裸字段名，页面引用是点分路径（不是斜杠！）。
func (g *genFiles) pfx() string {
	return strings.ReplaceAll(g.pd.Views, "/", ".") + "."
}

// addDict 语言包条目（en 键名原文、zh 标题）。
func (g *genFiles) addDict(key, zh string) {
	if _, ok := g.dictEn[key]; !ok {
		g.dictEn[key] = key
		g.dictCn[key] = zh
	}
}

func (g *genFiles) fieldDict(f FieldItem) {
	// 语言包内键为裸字段名（命名空间由文件路径提供，见 pfx 注释）
	name := f.Name
	d, hasDict := ParseCommentDict(f.Name, f.Comment)
	if !hasDict {
		title := f.Comment
		if title == "" {
			title = f.Name
		}
		g.dictEn[name] = f.Name
		g.dictCn[name] = title
		return
	}
	g.dictEn[name] = f.Name
	g.dictCn[name] = d.Title
	for _, p := range d.Pairs {
		g.dictEn[name+" "+p[0]] = f.Name + " " + p[0]
		g.dictCn[name+" "+p[0]] = p[1]
	}
}

func stringSet(list []string) map[string]bool {
	if len(list) == 0 {
		return nil
	}
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[s] = true
	}
	return m
}

// ── 模板输出 ──

func (g *genFiles) indexVue(url, apiDir string) string {
	qs := fmt.Sprintf("t('%squick Search Fields')", g.pfx())
	notEdit := strings.Join(g.notEdit, ", ")
	if notEdit == "" {
		notEdit = "undefined"
	}
	defaultOrder := ""
	if g.d.Table.DefaultSortField != "" {
		order := "ascending"
		if strings.EqualFold(g.d.Table.DefaultSortType, "desc") {
			order = "descending"
		}
		defaultOrder = fmt.Sprintf(",\n            defaultOrder: { prop: '%s', order: '%s' }", g.d.Table.DefaultSortField, order)
	}
	defaultItems := "null"
	if defs := nonEmpty(g.formDefaults); len(defs) > 0 {
		defaultItems = "{\n                    " + strings.Join(defs, ",\n                    ") + ",\n                }"
	}
	optBtns := "['edit', 'delete']"
	if g.hasWeigh {
		optBtns = "['weigh-sort', 'edit', 'delete']"
	}
	pk := g.pkName()

	return fmt.Sprintf(`<template>
    <div class="default-main ba-table-box">
        <el-alert class="ba-table-alert" v-if="baTable.table.remark" :title="baTable.table.remark" type="info" show-icon />

        <!-- 表格顶部菜单 -->
        <TableHeader
            :buttons="['refresh', 'add', 'edit', 'delete', 'comSearch', 'quickSearch', 'columnDisplay']"
            :quick-search-placeholder="t('Quick search placeholder', { fields: %s })"
        ></TableHeader>

        <!-- 表格 -->
        <Table ref="tableRef"></Table>

        <!-- 表单 -->
        <PopupForm />
    </div>
</template>

<script setup lang="ts">
import { onMounted, provide, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import PopupForm from './popupForm.vue'
import { baTableApi } from '/@/api/common'
import { defaultOptButtons } from '/@/components/table'
import TableHeader from '/@/components/table/header/index.vue'
import Table from '/@/components/table/index.vue'
import baTableClass from '/@/utils/baTable'

defineOptions({
    name: '%s',
})

const { t } = useI18n()
const tableRef = useTemplateRef('tableRef')
const optButtons: OptButton[] = defaultOptButtons(%s)

/**
 * baTable 内包含了表格的所有数据且数据具备响应性，然后通过 provide 注入给了后代组件
 */
const baTable = new baTableClass(
    new baTableApi('%s'),
    {
        pk: '%s',
        column: [
%s
        ],
        dblClickNotEditColumn: [%s]%s
    },
    {
        defaultItems: %s,
    }
)

provide('baTable', baTable)

onMounted(() => {
    baTable.table.ref = tableRef.value
    baTable.mount()
    baTable.getData()?.then(() => {
        baTable.initSort()
        baTable.dragSort()
    })
})
</script>

<style scoped lang="scss"></style>
`, qs, g.pd.MenuName, optBtns, url, pk, strings.Join(g.columns, "\n"), notEdit, defaultOrder, defaultItems)
}

func (g *genFiles) popupFormVue(apiDir string) string {
	rules := strings.Join(nonEmpty(g.formRules), "\n            ")
	bigDialog := ""
	if g.bigDialog {
		bigDialog = `\n        width="70%"`
	}
	importExpand := ""
	if g.needCity {
		importExpand = "\nimport city from '/@/components/baInput/components/city.vue'"
	}
	return `<template>
    <!-- 对话框表单 -->
    <el-dialog
        class="ba-operate-dialog"
        :close-on-click-modal="false"
        :model-value="['Add', 'Edit'].includes(baTable.form.operate!)"
        @close="baTable.toggleForm"` + bigDialog + `
    >
        <template #header>
            <div class="title" v-drag="['.ba-operate-dialog', '.el-dialog__header']" v-zoom="'.ba-operate-dialog'">
                {{ baTable.form.operate ? t(baTable.form.operate) : '' }}
            </div>
        </template>
        <el-scrollbar v-loading="baTable.form.loading" class="ba-table-form-scrollbar">
            <div
                class="ba-operate-form"
                :class="'ba-' + baTable.form.operate + '-form'"
                :style="config.layout.shrink ? '' : 'width: calc(100% - ' + baTable.form.labelWidth! / 2 + 'px)'"
            >
                <el-form
                    v-if="!baTable.form.loading"
                    ref="formRef"
                    @submit.prevent=""
                    @keyup.enter="baTable.onSubmit(formRef)"
                    :model="baTable.form.items"
                    :label-position="config.layout.shrink ? 'top' : 'right'"
                    :label-width="baTable.form.labelWidth + 'px'"
                    :rules="rules"
                >
` + strings.Join(g.formItems, "\n") + `
                </el-form>
            </div>
        </el-scrollbar>
        <template #footer>
            <div :style="'width: calc(100% - ' + baTable.form.labelWidth! / 1.8 + 'px)'">
                <el-button @click="baTable.toggleForm()">{{ t('Cancel') }}</el-button>
                <el-button v-blur :loading="baTable.form.submitLoading" @click="baTable.onSubmit(formRef)" type="primary">
                    {{ baTable.form.operateIds && baTable.form.operateIds.length > 1 ? t('Save and edit next item') : t('Save') }}
                </el-button>
            </div>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import type { FormItemRule } from 'element-plus'
import { inject, reactive, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import FormItem from '/@/components/formItem/index.vue'
import { useConfig } from '/@/stores/config'
import type baTableClass from '/@/utils/baTable'` + importExpand + `

const config = useConfig()
const formRef = useTemplateRef('formRef')
const baTable = inject('baTable') as baTableClass

const { t } = useI18n()

const rules: Partial<Record<string, FormItemRule[]>> = reactive({
            ` + rules + `
})
</script>

<style scoped lang="scss"></style>
`
}

func (g *genFiles) langTS(dict map[string]string) string {
	var b strings.Builder
	b.WriteString("export default {\n")
	keys := make([]string, 0, len(dict))
	for k := range dict {
		keys = append(keys, k)
	}
	// 稳定序（首现顺序更贴近 PHP，这里按键名长度+字典保证可重复）
	sortStringsByFirstAppearance(dict, keys)
	for _, k := range keys {
		v := dict[k]
		b.WriteString(fmt.Sprintf("    '%s': '%s',\n", k, escapeTS(v)))
	}
	b.WriteString("}\n")
	return b.String()
}

func sortStringsByFirstAppearance(dict map[string]string, keys []string) {
	// map 无顺序；按 key 字典序即可（语言包对象键无序不影响查找）。
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
}

func escapeTS(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`).Replace(s)
}

func nonEmpty(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
