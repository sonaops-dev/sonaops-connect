<script setup lang="ts">
import { ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { watch } from 'vue'
import { admin } from '../consoleAPI'
import type { SettingsData } from '../consoleAPI'
const { data, busy, error, refresh } = usePageData(() => admin.get<SettingsData>('settings'), {
  title: '',
  support_email: '',
  retention_days: 30,
})
const setting = ref({ ...data.value })
watch(data, (value) => {
  setting.value = { ...value }
})
const { busy: saving, error: actionError, run } = useAction()
function saveSettings() {
  return run(async () => {
    await admin.send('settings', 'PATCH', setting.value)
  }, '设置已保存')
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="actionError || error"
    :reload="refresh"
  >
    <section class="panel padded">
      <form class="dialog-form settings-form" @submit.prevent="saveSettings">
        <label>平台名称<input v-model="setting.title" required maxlength="120" /></label>
        <label>支持邮箱<input v-model="setting.support_email" type="email" /></label>
        <label
          >日志保留天数<input
            v-model.number="setting.retention_days"
            type="number"
            min="1"
            max="365"
            required
        /></label>
        <div><Button type="primary" html-type="submit" :loading="saving">保存设置</Button></div>
      </form>
    </section>
  </PageView>
</template>
<style scoped>
.settings-form {
  max-width: 480px;
}
</style>
