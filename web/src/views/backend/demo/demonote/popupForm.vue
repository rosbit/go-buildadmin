<template>
    <el-dialog
        class="ba-popup-form"
        v-model="baTable.form.items!.visible"
        :title="baTable.form.items!.title"
        :width="600"
        @closed="baTable.cancel()"
    >
        <el-form ref="formRef" :model="baTable.form.items" :rules="rules" label-width="120px">
            <FormItem :label="t('demo.demonote.title')" type="input" prop="title" v-model="baTable.form.items!.title" />
            <FormItem :label="t('demo.demonote.content')" type="textarea" prop="content" v-model="baTable.form.items!.content" />
            <FormItem :label="t('demo.demonote.status')" type="switch" prop="status" v-model="baTable.form.items!.status" />
        </el-form>
        <template #footer>
            <el-button @click="baTable.toggleForm()">{{ t('Cancel') }}</el-button>
            <el-button v-blur :loading="baTable.form.submitLoading" @click="baTable.onSubmit(formRef)" type="primary">
                {{ t('Save') }}
            </el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { inject, reactive, ref } from 'vue'
import type baTableClass from '/@/utils/baTable'
import type { FormInstance } from 'element-plus'
import { useI18n } from 'vue-i18n'
import FormItem from '/@/components/formItem/index.vue'

const formRef = ref<FormInstance>()
const baTable = inject('baTable') as baTableClass
const { t } = useI18n()

const rules = reactive({
title: [{ required: true, message: t('Please input field', { field: t('demo.demonote.title') }), trigger: 'blur' }],
})
</script>

<style scoped lang="scss"></style>
