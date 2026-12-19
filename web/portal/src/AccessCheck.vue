<script setup lang="ts">
import { computed } from 'vue'
import { usePageData } from '../../shared/src/pageData'
import { request, type Application, type PublicAPI } from '../../shared/src/api'
import { t } from '../../shared/src/locale'

const props = defineProps<{ app: Application; api: PublicAPI }>()
const { data, status } = usePageData(
  async () => {
    const rows = await request<{ revoked_at?: string; last_issued_at: string | null }[]>(
      '/auth/apps/' + props.app.id + '/credentials',
    )
    const live = (rows ?? []).filter((row) => !row.revoked_at)
    return { active: live.length > 0, issued: live.some((row) => !!row.last_issued_at) }
  },
  { active: false, issued: false },
)
const checks = computed(() => [
  props.app.enabled ? t('help.check.enabled') : t('help.check.disabled'),
  props.api.id && props.app.api_ids?.includes(props.api.id)
    ? t('help.check.assigned')
    : t('help.check.assign'),
  ...(status.value === 'ready'
    ? [
        data.value.active ? t('help.check.active') : t('help.check.create'),
        ...(data.value.active
          ? [data.value.issued ? t('help.check.issued') : t('help.check.issue')]
          : []),
      ]
    : [status.value === 'initial-loading' ? t('help.check.loading') : t('help.check.unknown')]),
  props.app.ip_allowlist?.length ? t('help.check.network') : t('help.check.openNetwork'),
])
</script>
<template>
  <ul aria-live="polite">
    <li
      v-for="key in checks"
      :key="key"
    >
      {{ key }}
    </li>
  </ul>
</template>
<style scoped>
ul {
  margin: 0;
  padding-left: 20px;
  line-height: 24px;
}
</style>
