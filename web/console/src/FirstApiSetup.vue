<script setup lang="ts">
import { computed } from 'vue'
import { Alert, Button } from '@arco-design/web-vue'
import { uiMessage } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import { useProducts } from './products'

const props = defineProps<{ services: number; groups: number; apis: number }>()
const { data: products, status, busy, error, refresh } = useProducts()
const steps = computed(() => {
  const hasProduct = products.value.length > 0
  const hasResources = hasProduct && props.services > 0 && props.groups > 0
  return [
    {
      label: t('products.create'),
      help: t('setup.product'),
      href: '#products',
      complete: hasProduct,
      ready: true,
    },
    {
      label: t('overview.registerService'),
      help: t('setup.service'),
      href: '#services',
      complete: hasProduct && props.services > 0,
      ready: hasProduct,
    },
    {
      label: t('groups.newGroup'),
      help: t('setup.group'),
      href: '#api-groups',
      complete: hasProduct && props.groups > 0,
      ready: hasProduct,
    },
    {
      label: t('apIs.newApi'),
      help: t('setup.api'),
      href: '#apis',
      complete: hasResources && props.apis > 0,
      ready: hasResources,
    },
    {
      label: t('setup.publishTitle'),
      help: t('setup.publish'),
      href: '#apis',
      complete: false,
      ready: hasResources && props.apis > 0,
    },
  ]
})
const nextStep = computed(() => steps.value.find(({ complete, ready }) => ready && !complete))
</script>

<template>
  <section
    class="first-api"
    aria-labelledby="first-api-heading"
  >
    <h2 id="first-api-heading">{{ t('setup.title') }}</h2>
    <Alert
      v-if="error"
      type="error"
      role="alert"
    >
      {{ uiMessage(error) }}
      <template #action>
        <Button
          :loading="busy"
          @click="refresh"
          >{{ t('pageView.retryPage') }}</Button
        >
      </template>
    </Alert>
    <ol v-else-if="status === 'ready' || status === 'refreshing'">
      <li
        v-for="step in steps"
        :key="step.label"
        :aria-current="nextStep === step ? 'step' : undefined"
      >
        <div class="step-layout">
          <div>
            <h3>{{ step.label }}</h3>
            <p>{{ step.help }}</p>
          </div>
          <span v-if="step.complete">{{ t('setup.completed') }}</span>
          <Button
            v-else-if="step.ready"
            :type="nextStep === step ? 'primary' : 'secondary'"
            :href="step.href"
            >{{ step.label }}</Button
          >
          <span v-else>{{ t('setup.waiting') }}</span>
        </div>
      </li>
    </ol>
    <p
      v-else
      role="status"
    >
      {{ t('common.loading') }}
    </p>
  </section>
</template>

<style scoped>
.first-api {
  background: var(--color-bg-2);
  padding: var(--overview-padding);
  border-radius: var(--overview-radius);
}
.first-api ol {
  padding-inline-start: 24px;
  max-width: 760px;
}
.first-api li {
  padding: 12px 0 12px 8px;
  border-bottom: 1px solid var(--color-border-1);
}
.step-layout {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 16px;
}
.step-layout > div {
  flex: 1 1 260px;
}
.first-api h2,
.first-api h3,
.first-api p {
  margin: 0;
  font-size: 14px;
  line-height: 22px;
}
.first-api h2,
.first-api h3 {
  font-weight: 500;
  color: var(--color-text-1);
}
.first-api p,
.first-api span {
  color: var(--color-text-2);
}
</style>
