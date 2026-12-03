<template>
    <div class="default-main ba-table-box">
        <el-alert class="ba-table-alert" v-if="baTable.table.remark" :title="baTable.table.remark" type="info" show-icon />

        <!-- 表格顶部菜单 -->
        <TableHeader
            :buttons="['refresh', 'add', 'edit', 'delete', 'comSearch', 'quickSearch', 'columnDisplay']"
            :quick-search-placeholder="t('Quick search placeholder', { fields: t('demo.demonote.quick Search Fields') })"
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
    name: 'demo/demonote',
})

const { t } = useI18n()
const tableRef = useTemplateRef('tableRef')
const optButtons: OptButton[] = defaultOptButtons(['weigh-sort', 'edit', 'delete'])

/**
 * baTable 内包含了表格的所有数据且数据具备响应性，然后通过 provide 注入给了后代组件
 */
const baTable = new baTableClass(
    new baTableApi('/admin/demo/Demonote/'),
    {
        pk: 'id',
        column: [
            { label: 'ID', prop: 'id', align: 'center', operator: '=', operatorPlaceholder: t('Id'), width: 70 },
            { label: t('demo.demonote.title'), prop: 'title', align: 'center', operator: 'LIKE', operatorPlaceholder: t('Fuzzy query') },
            { label: t('demo.demonote.status'), prop: 'status', align: 'center', operator: '=', render: 'switch', custom: { 0: 'danger', 1: 'success' }, replaceValue: { 0: t('demo.demonote.status 0'), 1: t('demo.demonote.status 1') } },
            { label: t('demo.demonote.weigh'), prop: 'weigh', align: 'center', operator: 'RANGE', sortable: 'custom', width: 80 },
            { label: t('demo.demonote.create_time'), prop: 'create_time', align: 'center', operator: 'RANGE', render: 'datetime', sortable: 'custom', width: 160 },
            {
                label: t('Operate'),
                align: 'center',
                width: '130',
                render: 'buttons',
                fixed: 'right',
                buttons: optButtons,
                operator: false,
            },
        ],
        dblClickNotEditColumn: ['status']
    },
    {
        defaultItems: {
                    status: 1,
                },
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
