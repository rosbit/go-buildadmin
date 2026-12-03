<template>
    <div class="default-main ba-table-box">
        <el-alert class="ba-table-alert" v-if="baTable.table.remark" :title="baTable.table.remark" type="info" show-icon />

        <!-- 表格顶部菜单 -->
        <TableHeader
            :buttons="['refresh', 'add', 'edit', 'delete', 'comSearch', 'quickSearch', 'columnDisplay']"
            :quick-search-placeholder="t('demo.demonote.quick Search Fields')"
        />

        <!-- 表格 -->
        <Table ref="tableRef" />

        <!-- 表单 -->
        <PopupForm />
    </div>
</template>

<script setup lang="ts">
import { onMounted, provide, useTemplateRef } from 'vue'
import baTableClass from '/@/utils/baTable'
import { baTableApi } from '/@/api/common'
import PopupForm from './popupForm.vue'
import Table from '/@/components/table/index.vue'
import TableHeader from '/@/components/table/header/index.vue'
import { defaultOptButtons } from '/@/components/table'
import { useI18n } from 'vue-i18n'

defineOptions({
    name: 'demo/demonote',
})

const { t } = useI18n()
const tableRef = useTemplateRef('tableRef')

const baTable = new baTableClass(
    new baTableApi('/admin/demo/Demonote/'),
    {
        column: [
            { type: 'selection', align: 'center', operator: false },
            { label: 'ID', prop: 'id', align: 'center', operator: '=', operatorPlaceholder: t('Id'), width: 70 },
            { label: t('demo.demonote.title'), prop: 'title', align: 'center', operator: 'LIKE', operatorPlaceholder: t('Fuzzy query') },
            { label: t('demo.demonote.status'), prop: 'status', align: 'center', operator: '=', render: 'switch', custom: { 0: 'danger', 1: 'success' }, replaceValue: { 0: t('demo.demonote.status 0'), 1: t('demo.demonote.status 1') } },
            { label: t('demo.demonote.weigh'), prop: 'weigh', align: 'center', operator: 'RANGE', sortable: 'custom', width: 80 },
            { label: t('demo.demonote.create_time'), prop: 'create_time', align: 'center', operator: 'RANGE', render: 'datetime', sortable: 'custom', width: 160 },
            {
                label: t('Operate'),
                align: 'center',
                width: '160',
                render: 'buttons',
                buttons: defaultOptButtons(['weigh-sort', 'edit', 'delete']),
                operator: false,
            },
        ],
        dblClickNotEditColumn: ['status'],
    },
    {},
    {
        default: {
            toolbar: {
                refresh: true,
            },
        },
    }
)

provide('baTable', baTable)

onMounted(() => {
    baTable.table.ref = tableRef.value
    baTable.mount()
    baTable.getData()
})
</script>

<style scoped lang="scss"></style>
