<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { FormItem, Input, Textarea, Menu, MenuItem } from '@arco-design/web-vue'
import ServiceNodes from './ServiceNodes.vue'
import SuggestKey from './SuggestKey.vue'
import { t } from '../../shared/src/locale'
import { scrollBehavior } from '../../shared/src/motion'
import GovernanceFields from '../../shared/src/GovernanceFields.vue'
import LimitField from '../../shared/src/LimitField.vue'
import ServiceAuthEditor from './ServiceAuthEditor.vue'
import { useConsoleAccess } from './access'
import { admin, type AuthProfile, type SettingsData, type ServiceInput } from './consoleAPI'
import { milliseconds } from './serviceComparison'

defineProps<{ draft: ServiceInput; editing?: boolean; profiles: AuthProfile[] }>()
const networks = defineModel<string>('networks', { required: true })
const access = useConsoleAccess()
const defaults =
  ref<Pick<SettingsData, 'default_breaker_failures' | 'default_breaker_cooldown_ms'>>()
const sections = computed(() => [
  { id: 'basic', label: t('apiUx.basicInfo') },
  { id: 'connection', label: t('serviceForm.connection') },
  { id: 'auth', label: t('services.authenticationAndCredentials') },
  { id: 'circuit', label: t('serviceForm.circuit') },
  { id: 'limits', label: t('governance.title') },
])
const shell = ref<HTMLElement>()
const activeSection = ref('basic')
function goToSection(id: string) {
  const section = shell.value?.querySelector<HTMLElement>('#service-' + id)
  if (!section) return
  activeSection.value = id
  section.focus({ preventScroll: true })
  section.scrollIntoView({ block: 'start', behavior: scrollBehavior() })
}
let scrollPane: HTMLElement | null = null
function updateSection() {
  if (!shell.value || !scrollPane) return
  const edge = scrollPane.getBoundingClientRect().top + 60
  const nodes = shell.value.querySelectorAll<HTMLElement>('[data-config-section]')
  const reachedEnd = scrollPane.scrollTop + scrollPane.clientHeight >= scrollPane.scrollHeight - 1
  const active = reachedEnd
    ? nodes[nodes.length - 1]
    : Array.from(nodes).findLast((el) => el.getBoundingClientRect().top <= edge)
  activeSection.value = active?.dataset.configSection ?? 'basic'
}
onMounted(() => {
  scrollPane = shell.value?.closest<HTMLElement>('.page-view__body') ?? null
  scrollPane?.addEventListener('scroll', updateSection, { passive: true })
  if (access.can('settings:read')) {
    void admin
      .get<SettingsData>('settings')
      .then(({ default_breaker_failures, default_breaker_cooldown_ms }) => {
        defaults.value = { default_breaker_failures, default_breaker_cooldown_ms }
      })
      .catch(() => {
        defaults.value = undefined
      })
  }
})
onBeforeUnmount(() => scrollPane?.removeEventListener('scroll', updateSection))
const byteLength = (value: string) => new TextEncoder().encode(value).length
</script>
<template>
  <div
    ref="shell"
    class="service-form"
  >
    <nav
      class="section-navigation"
      :aria-label="t('serviceForm.sections')"
    >
      <Menu
        :selected-keys="[activeSection]"
        @menu-item-click="goToSection"
      >
        <MenuItem
          v-for="section in sections"
          :key="section.id"
          >{{ section.label }}</MenuItem
        >
      </Menu>
    </nav>
    <div class="service-form">
      <section
        id="service-basic"
        data-config-section="basic"
        tabindex="-1"
        class="service-fields"
      >
        <header class="full">
          <h2>{{ t('apiUx.basicInfo') }}</h2>
          <p v-if="editing">{{ t('services.metadataSaveHelp') }}</p>
        </header>
        <FormItem
          field="name"
          :label="t('serviceForm.serviceName')"
          required
          :rules="[
            {
              required: true,
              message: t('forms.enterValue', { field: t('serviceForm.serviceName') }),
            },
            {
              validator: (value, done) =>
                done(byteLength(value) > 120 ? t('serviceForm.nameBytes') : undefined),
            },
          ]"
        >
          <Input
            v-model.trim="draft.name"
            :placeholder="t('serviceForm.nameExample')"
            :input-attrs="{ 'aria-label': t('serviceForm.serviceName') }"
            :max-length="120"
          />
        </FormItem>
        <FormItem
          field="identifier"
          :label="t('serviceForm.serviceIdentifier')"
          :rules="{ match: /^[a-z][a-z0-9-]{0,62}$/, message: t('serviceForm.identifierPattern') }"
        >
          <Input
            v-model.trim="draft.identifier"
            :readonly="editing"
            :max-length="63"
            :input-attrs="{ 'aria-label': t('serviceForm.serviceIdentifier') }"
            placeholder="orders-service"
          >
            <template
              v-if="!editing"
              #suffix
              ><SuggestKey
                v-model="draft.identifier"
                :name="draft.name"
                prefix="service"
            /></template>
          </Input>
          <template
            v-if="!editing"
            #extra
            >{{ t('serviceForm.useTheSameIdentifierInEachDeploymentTo') }}</template
          >
        </FormItem>
        <FormItem
          field="description"
          class="full"
          :label="t('serviceForm.optionalDescription')"
          :rules="{
            validator: (value, done) =>
              done(byteLength(value) > 4000 ? t('serviceForm.descriptionBytes') : undefined),
          }"
        >
          <Textarea
            v-model.trim="draft.description"
            :placeholder="t('serviceForm.descriptionExample')"
            :max-length="4000"
            :textarea-attrs="{ 'aria-label': t('common.description') }"
            :auto-size="{ minRows: 2, maxRows: 6 }"
          />
        </FormItem>
      </section>
      <section
        id="service-connection"
        data-config-section="connection"
        tabindex="-1"
        class="service-fields"
      >
        <header class="full">
          <h2>{{ t('serviceForm.connection') }}</h2>
        </header>
        <ServiceNodes :draft="draft" />
        <FormItem
          class="full"
          :label="t('serviceChanges.allowedCidrs')"
        >
          <Textarea
            v-model="networks"
            :textarea-attrs="{ 'aria-label': t('serviceChanges.allowedCidrs') }"
            :auto-size="{ minRows: 2, maxRows: 8 }"
            placeholder="10.40.20.0/24"
          />
          <template #extra>{{ t('serviceForm.leaveBlankToAllowAnyEligibleNetworkTo') }}</template>
        </FormItem>
      </section>
      <section
        id="service-auth"
        data-config-section="auth"
        tabindex="-1"
      >
        <ServiceAuthEditor
          :draft="draft"
          :profiles="profiles"
          :editing="editing"
        />
      </section>
      <section
        id="service-circuit"
        data-config-section="circuit"
        tabindex="-1"
        class="service-fields"
      >
        <header class="full">
          <h2>{{ t('serviceForm.circuit') }}</h2>
          <p>{{ t('serviceForm.circuitHelp') }}</p>
        </header>
        <LimitField
          v-model="draft.breaker_failures"
          :min="1"
          :max="100"
          :label="t('serviceForm.circuitBreakerFailures')"
          kind="failures"
          :hint="
            defaults
              ? t('serviceForm.failureDefault', { count: defaults.default_breaker_failures })
              : undefined
          "
          :placeholder="t('optionalNumber.usePlatformDefault')"
        />

        <LimitField
          v-model="draft.breaker_cooldown_ms"
          :min="1000"
          :max="300000"
          :label="t('serviceForm.circuitBreakerCooldown')"
          kind="time"
          :hint="
            defaults
              ? t('serviceForm.cooldownDefault', {
                  duration: milliseconds(defaults.default_breaker_cooldown_ms),
                })
              : undefined
          "
          :placeholder="t('optionalNumber.usePlatformDefault')"
        />
      </section>
      <section
        id="service-limits"
        data-config-section="limits"
        tabindex="-1"
        class="governance"
      >
        <h2>{{ t('governance.title') }}</h2>
        <GovernanceFields
          v-model="draft.governance"
          service
        />
      </section>
    </div>
  </div>
</template>
<style scoped>
.service-form {
  container-type: inline-size;
  width: 100%;
  display: flex;
  align-items: flex-start;
  justify-content: center;
  gap: 24px;
}
.section-navigation {
  display: none;
}
@container (min-width:960px) {
  .section-navigation {
    display: block;
    position: sticky;
    top: 0;
    flex: 0 0 208px;
    padding: 8px 0;
    background: var(--color-bg-2);
  }
}
.service-form {
  container-type: inline-size;
  display: grid;
  flex: 1;
  min-width: 0;
  background: var(--color-bg-2);
  padding: 24px;
  gap: 24px;
}
.service-form section {
  scroll-margin-top: 12px;
  min-width: 0;
}
.service-form section + section {
  padding-top: 24px;
  border-top: 1px solid var(--color-border-2);
}
.service-form header p {
  margin: 4px 0 0;
  line-height: 22px;
  color: var(--color-text-2);
}
.service-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 16px;
}
.service-fields > .full {
  grid-column: 1/-1;
}
.service-fields > .arco-form-item {
  margin: 0;
}
.governance {
  display: grid;
  gap: 8px;
}
@container (max-width:599px) {
  .service-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container (max-width:560px) {
  .service-form {
    padding: 16px;
  }
}
</style>
