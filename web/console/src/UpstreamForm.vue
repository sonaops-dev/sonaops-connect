<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { FormItem, Input, Textarea, Menu, MenuItem } from '@arco-design/web-vue'
import SuggestKey from './SuggestKey.vue'
import { t } from '../../shared/src/locale'
import { scrollBehavior } from '../../shared/src/motion'
import GovernanceFields from '../../shared/src/GovernanceFields.vue'
import LimitField from '../../shared/src/LimitField.vue'
import BackendAuthEditor from './BackendAuthEditor.vue'
import { useConsoleAccess } from './access'
import { admin, type AuthProfile, type SettingsData, type UpstreamInput } from './consoleAPI'
import { milliseconds } from './upstreamComparison'

defineProps<{ draft: UpstreamInput; editing?: boolean; profiles: AuthProfile[] }>()
const networks = defineModel<string>('networks', { required: true })
const access = useConsoleAccess()
const defaults =
  ref<Pick<SettingsData, 'default_breaker_failures' | 'default_breaker_cooldown_ms'>>()
const sections = computed(() => [
  { id: 'basic', label: t('apiUx.basicInfo') },
  { id: 'connection', label: t('upstreamForm.connection') },
  { id: 'auth', label: t('upstreams.authenticationAndCredentials') },
  { id: 'circuit', label: t('upstreamForm.circuit') },
  { id: 'limits', label: t('governance.title') },
])
const shell = ref<HTMLElement>()
const activeSection = ref('basic')
function goToSection(id: string) {
  const section = shell.value?.querySelector<HTMLElement>('#upstream-' + id)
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
function validAddress(value: string) {
  if (byteLength(value) > 1024 || !/^https?:\/\/[^/?#@\s]+\/?$/i.test(value)) return false
  try {
    const url = new URL(value)
    return !!url.hostname && url.port !== '0'
  } catch {
    return false
  }
}
</script>
<template>
  <div
    ref="shell"
    class="service-form"
  >
    <nav
      class="section-navigation"
      :aria-label="t('upstreamForm.sections')"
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
    <div class="upstream-form">
      <section
        id="upstream-basic"
        data-config-section="basic"
        tabindex="-1"
        class="upstream-fields"
      >
        <header class="full">
          <h2>{{ t('apiUx.basicInfo') }}</h2>
          <p v-if="editing">{{ t('upstreams.metadataSaveHelp') }}</p>
        </header>
        <FormItem
          field="name"
          :label="t('upstreamForm.upstreamName')"
          required
          :rules="[
            {
              required: true,
              message: t('forms.enterValue', { field: t('upstreamForm.upstreamName') }),
            },
            {
              validator: (value, done) =>
                done(byteLength(value) > 120 ? t('upstreamForm.nameBytes') : undefined),
            },
          ]"
        >
          <Input
            v-model.trim="draft.name"
            :placeholder="t('upstreamForm.nameExample')"
            :input-attrs="{ 'aria-label': t('upstreamForm.upstreamName') }"
            :max-length="120"
          />
        </FormItem>
        <FormItem
          field="identifier"
          :label="t('upstreamForm.upstreamIdentifier')"
          :rules="{ match: /^[a-z][a-z0-9-]{0,62}$/, message: t('upstreamForm.identifierPattern') }"
        >
          <Input
            v-model.trim="draft.identifier"
            :readonly="editing"
            :max-length="63"
            :input-attrs="{ 'aria-label': t('upstreamForm.upstreamIdentifier') }"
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
            >{{ t('upstreamForm.useTheSameIdentifierInEachDeploymentTo') }}</template
          >
        </FormItem>
        <FormItem
          field="description"
          class="full"
          :label="t('upstreamForm.optionalDescription')"
          :rules="{
            validator: (value, done) =>
              done(byteLength(value) > 4000 ? t('upstreamForm.descriptionBytes') : undefined),
          }"
        >
          <Textarea
            v-model.trim="draft.description"
            :placeholder="t('upstreamForm.descriptionExample')"
            :max-length="4000"
            :textarea-attrs="{ 'aria-label': t('common.description') }"
            :auto-size="{ minRows: 2, maxRows: 6 }"
          />
        </FormItem>
      </section>
      <section
        id="upstream-connection"
        data-config-section="connection"
        tabindex="-1"
        class="upstream-fields"
      >
        <header class="full">
          <h2>{{ t('upstreamForm.connection') }}</h2>
        </header>
        <FormItem
          field="address"
          class="full"
          :label="t('upstreamForm.serviceAddress')"
          required
          :rules="[
            {
              required: true,
              message: t('forms.enterValue', { field: t('upstreamForm.serviceAddress') }),
            },
            {
              validator: (value, done) =>
                done(validAddress(value) ? undefined : t('upstreamForm.invalidAddress')),
            },
          ]"
          validate-trigger="blur"
        >
          <Input
            v-model.trim="draft.address"
            :input-attrs="{
              maxlength: 1024,
              'aria-label': t('upstreamForm.serviceAddress'),
              inputmode: 'url',
            }"
            placeholder="https://service.example.com"
          />
          <template #extra>{{ t('upstreamForm.useHttpOrHttpsWithAnOptionalPort') }}</template>
        </FormItem>
        <FormItem
          field="health_path"
          class="full"
          :label="t('upstreamChanges.healthCheckPath')"
          :rules="{ match: /^\/[^?#{}]*$/, message: t('upstreamForm.literalPath') }"
        >
          <Input
            v-model.trim="draft.health_path"
            :input-attrs="{ 'aria-label': t('upstreamChanges.healthCheckPath') }"
            :placeholder="t('upstreamForm.leaveBlankToTestTheServiceAddress')"
          />
        </FormItem>
        <FormItem
          class="full"
          :label="t('upstreamChanges.allowedCidrs')"
        >
          <Textarea
            v-model="networks"
            :textarea-attrs="{ 'aria-label': t('upstreamChanges.allowedCidrs') }"
            :auto-size="{ minRows: 2, maxRows: 8 }"
            placeholder="10.40.20.0/24"
          />
          <template #extra>{{ t('upstreamForm.leaveBlankToAllowAnyEligibleNetworkTo') }}</template>
        </FormItem>
      </section>
      <section
        id="upstream-auth"
        data-config-section="auth"
        tabindex="-1"
      >
        <BackendAuthEditor
          :draft="draft"
          :profiles="profiles"
          :editing="editing"
        />
      </section>
      <section
        id="upstream-circuit"
        data-config-section="circuit"
        tabindex="-1"
        class="upstream-fields"
      >
        <header class="full">
          <h2>{{ t('upstreamForm.circuit') }}</h2>
          <p>{{ t('upstreamForm.circuitHelp') }}</p>
        </header>
        <LimitField
          v-model="draft.breaker_failures"
          :min="1"
          :max="100"
          :label="t('upstreamForm.circuitBreakerFailures')"
          kind="failures"
          :hint="
            defaults
              ? t('upstreamForm.failureDefault', { count: defaults.default_breaker_failures })
              : undefined
          "
          :placeholder="t('optionalNumber.usePlatformDefault')"
        />

        <LimitField
          v-model="draft.breaker_cooldown_ms"
          :min="1000"
          :max="300000"
          :label="t('upstreamForm.circuitBreakerCooldown')"
          kind="time"
          :hint="
            defaults
              ? t('upstreamForm.cooldownDefault', {
                  duration: milliseconds(defaults.default_breaker_cooldown_ms),
                })
              : undefined
          "
          :placeholder="t('optionalNumber.usePlatformDefault')"
        />
      </section>
      <section
        id="upstream-limits"
        data-config-section="limits"
        tabindex="-1"
        class="governance"
      >
        <h2>{{ t('governance.title') }}</h2>
        <GovernanceFields
          v-model="draft.governance"
          upstream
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
.upstream-form {
  container-type: inline-size;
  display: grid;
  flex: 1;
  min-width: 0;
  background: var(--color-bg-2);
  padding: 24px;
  gap: 24px;
}
.upstream-form section {
  scroll-margin-top: 12px;
  min-width: 0;
}
.upstream-form section + section {
  padding-top: 24px;
  border-top: 1px solid var(--color-border-2);
}
.upstream-form h2 {
  font-size: 16px;
  line-height: 24px;
  font-weight: 500;
  margin: 0;
}
.upstream-form header p {
  margin: 4px 0 0;
  line-height: 22px;
  color: var(--color-text-2);
}
.upstream-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 16px;
}
.upstream-fields > .full {
  grid-column: 1/-1;
}
.upstream-fields > .arco-form-item {
  margin: 0;
}
.governance {
  display: grid;
  gap: 8px;
}
@container (max-width:599px) {
  .upstream-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
@container (max-width:560px) {
  .upstream-form {
    padding: 16px;
  }
}
</style>
