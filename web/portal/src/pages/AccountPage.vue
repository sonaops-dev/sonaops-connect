<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import AccountSecurity from '../../../shared/src/AccountSecurity.vue'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'

defineProps<{ heading: PageHeading; email: string }>()
</script>

<template>
  <PageView :title="heading.title" :description="heading.description">
    <section class="panel padded" :aria-label="t('account.accountSecurity')">
      <AccountSecurity :email="email" />
    </section>
  </PageView>
</template>
