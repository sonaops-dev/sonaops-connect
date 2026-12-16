<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import AccountSecurity from '../../../shared/src/AccountSecurity.vue'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import { ref } from 'vue'

defineProps<{ heading: PageHeading; email: string }>()
const security = ref<{ canLeave: () => boolean }>()
defineExpose({ canLeave: () => security.value?.canLeave() ?? true })
</script>

<template>
  <PageView
    :title="heading.title"
    :description="heading.description"
  >
    <section
      class="panel padded"
      :aria-label="t('account.accountSecurity')"
    >
      <AccountSecurity
        ref="security"
        :email="email"
      />
    </section>
  </PageView>
</template>
