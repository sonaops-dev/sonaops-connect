<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import QuickValues from '../../../shared/src/QuickValues.vue'
import { t } from '../../../shared/src/locale'
import { scrollBehavior } from '../../../shared/src/motion'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Alert, Button, Card, Form, FormItem, Input, Menu, MenuItem } from '@arco-design/web-vue'
import AccountSecurity from '../../../shared/src/AccountSecurity.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{
  heading: PageHeading
  accountEmail: string
  refreshPlatform: () => Promise<void>
}>()
import { admin } from '../consoleAPI'
import type { GatewayStatus, SettingsData } from '../consoleAPI'

const { data, busy, error, status, refresh } = usePageData(
  () => admin.get<SettingsData>('settings'),
  null,
)
providePageVisibility(status, refresh)
const gateway = usePageData(() => admin.get<GatewayStatus>('gateway-status'), null)
const setting = ref<SettingsData | null>(null)
const { busy: saving, error: actionError, run } = useAction()
const conflict = ref(false)
watch(
  data,
  (value, previous) => {
    if (!value) return
    const hadEdits =
      !!previous &&
      !!setting.value &&
      (Object.keys(previous) as (keyof SettingsData)[]).some(
        (key) => !Object.is(setting.value?.[key], previous[key]),
      )
    if (!hadEdits || saving.value) {
      setting.value = { ...value }
      conflict.value = false
    } else if (JSON.stringify(value) !== JSON.stringify(previous)) conflict.value = true
  },
  { immediate: true, flush: 'sync' },
)
const accountSecurity = ref<{ canLeave: () => boolean }>()
const dirty = computed(() => {
  if (!setting.value || !data.value) return false
  return (Object.keys(data.value) as (keyof SettingsData)[]).some(
    (key) => !Object.is(setting.value?.[key], data.value?.[key]),
  )
})
async function canLeave() {
  return (
    !saving.value &&
    ((await accountSecurity.value?.canLeave()) ?? true) &&
    (!dirty.value || (await confirmDiscard(t('settings.discardUnsavedChanges'))))
  )
}
async function beforeAccountSubmit() {
  if (saving.value || status.value !== 'ready' || conflict.value) return false
  if (!dirty.value) return true
  if (!(await confirmDiscard(t('settings.discardBeforeAccountChange')))) return false
  setting.value = data.value ? { ...data.value } : null
  return true
}
defineExpose({ canLeave })
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value || saving.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))

const selectedSection = ref('platform')
function goToSection(id: string) {
  selectedSection.value = id
  document.getElementById('settings-' + id)?.scrollIntoView({
    behavior: scrollBehavior(),
    block: 'start',
  })
}

type SettingField = {
  key: Exclude<keyof SettingsData, 'title' | 'support_email'>
  label: string
  min: number
  max: number
}
const sections = computed<{ id: string; title: string; detail: string; fields: SettingField[] }[]>(
  () => [
    {
      id: 'credentials',
      title: t('settings.credentialLifetimes'),
      detail: t('settings.changesApplyToNewlyIssuedBrowserSessionsAnd'),
      fields: [
        {
          key: 'session_minutes',
          label: t('settings.browserSessionLifetimeMinutes'),
          min: 15,
          max: 1440,
        },
        {
          key: 'token_seconds',
          label: t('settings.applicationTokenLifetimeSeconds'),
          min: 60,
          max: 900,
        },
      ],
    },
    {
      id: 'defaults',
      title: t('settings.apiAndUpstreamDefaults'),
      detail: t('settings.theseValuesApplyToPublishedApisAndUpstreams'),
      fields: [
        {
          key: 'default_timeout_ms',
          label: t('settings.defaultRequestTimeoutMs'),
          min: 100,
          max: 10000,
        },
        {
          key: 'default_rate_per_minute',
          label: t('settings.defaultRateLimitPerApplicationRequestsMin'),
          min: 1,
          max: 60000,
        },
        {
          key: 'default_breaker_failures',
          label: t('settings.defaultCircuitBreakerFailures'),
          min: 1,
          max: 100,
        },
        {
          key: 'default_breaker_cooldown_ms',
          label: t('settings.defaultCircuitBreakerCooldownMs'),
          min: 1000,
          max: 300000,
        },
      ],
    },
    {
      id: 'streams',
      title: t('settings.streams'),
      detail: t('settings.streamsHelp'),
      fields: [
        {
          key: 'max_streams_per_application',
          label: t('settings.applicationStreams'),
          min: 1,
          max: 100000,
        },
        { key: 'max_streams_per_api', label: t('settings.apiStreams'), min: 1, max: 100000 },
        {
          key: 'max_streams_per_upstream',
          label: t('settings.upstreamStreams'),
          min: 1,
          max: 100000,
        },
        {
          key: 'max_streams_per_instance',
          label: t('settings.instanceStreams'),
          min: 1,
          max: 100000,
        },
      ],
    },
    {
      id: 'retention',
      title: t('settings.logRetention'),
      detail: t('settings.scheduledCleanupRemovesRecordsOlderThanTheseLimits'),
      fields: [
        {
          key: 'call_retention_days',
          label: t('settings.requestLogRetentionDays'),
          min: 1,
          max: 365,
        },
        {
          key: 'audit_retention_days',
          label: t('settings.auditLogRetentionDays'),
          min: 1,
          max: 365,
        },
      ],
    },
  ],
)

function presetKind(key: SettingField['key']) {
  if (key === 'session_minutes') return 'minutes'
  if (key === 'token_seconds') return 'seconds'
  if (key.endsWith('_days')) return 'days'
  if (key.endsWith('_ms')) return 'ms'
  if (key === 'default_breaker_failures') return 'failures'
  if (key === 'default_rate_per_minute') return 'rate'
  return 'streams'
}
function setNumericSetting(key: SettingField['key'], value: string) {
  if (setting.value) setting.value[key] = value === '' ? Number.NaN : Number(value)
}

async function saveSettings() {
  if (!setting.value || status.value !== 'ready' || conflict.value || saving.value) return
  const changes = { ...setting.value }
  return run(async () => {
    data.value = await admin.send<SettingsData>('settings', 'PATCH', changes)
    await Promise.all([props.refreshPlatform(), gateway.refresh()])
  }, t('settings.settingsSaved'))
}

async function reload() {
  if (saving.value || !((await accountSecurity.value?.canLeave()) ?? true)) return
  return Promise.all([refresh(), gateway.refresh()])
}
async function useLatestSettings() {
  if (!data.value || (dirty.value && !(await confirmDiscard(t('settings.discardUnsavedChanges')))))
    return
  setting.value = { ...data.value }
  conflict.value = false
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :load-status="status"
    :load-error="error"
    :error="actionError"
    :reload="reload"
    :reload-busy="busy || saving"
  >
    <div class="settings-container">
      <div class="settings-shell">
        <aside
          class="settings-navigation"
          :aria-label="t('settings.settingsSections')"
        >
          <Menu
            :selected-keys="[selectedSection]"
            @menu-item-click="(key: string) => goToSection(key)"
          >
            <MenuItem key="platform"
              ><a
                href="#settings-platform"
                @click.prevent.stop="goToSection('platform')"
                >{{ t('settings.platformDetails') }}</a
              ></MenuItem
            >
            <MenuItem
              v-for="section in sections"
              :key="section.id"
              ><a
                :href="'#settings-' + section.id"
                @click.prevent.stop="goToSection(section.id)"
                >{{ section.title }}</a
              ></MenuItem
            >
            <MenuItem key="gateway"
              ><a
                href="#settings-gateway"
                @click.prevent.stop="goToSection('gateway')"
                >{{ t('settings.gatewayStatus') }}</a
              ></MenuItem
            >
            <MenuItem key="account"
              ><a
                href="#settings-account"
                @click.prevent.stop="goToSection('account')"
                >{{ t('settings.administratorAccount') }}</a
              ></MenuItem
            >
          </Menu>
        </aside>
        <div class="settings-content">
          <template v-if="setting">
            <Alert
              v-if="conflict"
              type="warning"
            >
              {{ t('settings.refreshConflict') }}
              <Button @click="useLatestSettings">{{ t('settings.useLatest') }}</Button>
            </Alert>
            <Form
              :model="setting"
              :disabled="saving"
              layout="vertical"
              class="settings-layout"
              @submit="
                ({ errors }) => {
                  if (!errors) saveSettings()
                }
              "
            >
              <Card id="settings-platform">
                <template #title
                  ><h3>{{ t('settings.platformDetails') }}</h3></template
                >
                <div class="form-grid">
                  <FormItem
                    field="title"
                    :label="t('settings.platformName')"
                    required
                    :rules="[{ required: true, message: t('settings.platformNameIsRequired') }]"
                  >
                    <Input
                      v-model.trim="setting.title"
                      placeholder="Sonaops Connect"
                      :input-attrs="{ 'aria-label': t('settings.platformName') }"
                      :max-length="120"
                      required
                    />
                  </FormItem>
                  <FormItem
                    field="support_email"
                    :label="t('settings.supportEmail')"
                    :rules="[{ type: 'email', message: t('settings.enterAValidEmailAddress') }]"
                  >
                    <Input
                      v-model.trim="setting.support_email"
                      placeholder="support@example.com"
                      :input-attrs="{ type: 'email', 'aria-label': t('settings.supportEmail') }"
                      :max-length="254"
                    />
                  </FormItem>
                </div>
              </Card>
              <Card
                v-for="section in sections"
                :id="'settings-' + section.id"
                :key="section.id"
              >
                <template #title
                  ><h3>{{ section.title }}</h3></template
                >
                <p class="section-description">{{ section.detail }}</p>
                <div class="form-grid">
                  <FormItem
                    v-for="field in section.fields"
                    :key="field.key"
                    :field="field.key"
                    :label="field.label"
                    required
                    :rules="[
                      {
                        required: true,
                        type: 'number',
                        min: field.min,
                        max: field.max,
                        message: t('settings.numericRange', { min: field.min, max: field.max }),
                      },
                    ]"
                  >
                    <div style="width: 100%">
                      <Input
                        :placeholder="t('forms.enterText')"
                        :model-value="
                          Number.isNaN(setting[field.key]) ? '' : String(setting[field.key])
                        "
                        :input-attrs="{
                          type: 'number',
                          'aria-label': field.label,
                          min: field.min,
                          max: field.max,
                          step: 1,
                          required: true,
                        }"
                        @update:model-value="(value) => setNumericSetting(field.key, value)"
                      />
                      <QuickValues
                        :kind="presetKind(field.key)"
                        :disabled="saving"
                        :label="field.label"
                        :min="field.min"
                        :max="field.max"
                        v-model="setting[field.key]"
                      />
                    </div>
                  </FormItem>
                </div>
              </Card>
              <div>
                <Button
                  type="primary"
                  html-type="submit"
                  :loading="saving"
                  :disabled="status !== 'ready' || conflict"
                  >{{ t('settings.saveSettings') }}</Button
                >
              </div>
            </Form>
          </template>
          <Card
            id="settings-gateway"
            class="account-panel"
          >
            <template #title
              ><h3>{{ t('settings.gatewayStatus') }}</h3></template
            >
            <Alert
              v-if="gateway.error.value"
              type="error"
              >{{ gateway.error.value }}</Alert
            >
            <p
              v-else-if="gateway.busy.value && !gateway.data.value"
              role="status"
            >
              {{ t('settings.checkingGateway') }}
            </p>
            <template v-else-if="gateway.data.value">
              <p>
                {{ t('settings.gatewayInstance') }}
                <code>{{ gateway.data.value.instance_id }}</code>
              </p>
              <p v-if="gateway.data.value.release_id">
                <StatusText
                  status="success"
                  :text="t('settings.loaded')"
                />
                {{ t('settings.releaseNumber', { id: gateway.data.value.release_id }) }} ·
                {{ t('upstreams.generation') }} {{ gateway.data.value.generation }}
              </p>
              <p v-else>
                <StatusText
                  :status="'normal'"
                  :text="t('settings.noPublishedReleaseLoaded')"
                />
              </p>
              <Alert
                v-if="gateway.data.value.error"
                type="error"
                role="alert"
                >{{ gateway.data.value.error }}</Alert
              >
            </template>
          </Card>
          <Card
            id="settings-account"
            class="account-panel"
          >
            <template #title
              ><h3>{{ t('settings.administratorAccount') }}</h3></template
            >
            <AccountSecurity
              ref="accountSecurity"
              :email="accountEmail"
              :disabled="saving || status !== 'ready' || conflict"
              :before-submit="beforeAccountSubmit"
              can-edit-email
            />
          </Card>
        </div>
      </div>
    </div>
  </PageView>
</template>
<style scoped>
.settings-container {
  container-type: inline-size;
}
.settings-shell {
  display: grid;
  grid-template-columns: 210px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}
.settings-navigation {
  position: sticky;
  top: 16px;
  background: var(--color-bg-2);
  border: 1px solid var(--color-border-2);
}
.settings-navigation .arco-menu {
  width: 100%;
}
.settings-navigation a {
  color: inherit;
}
.settings-navigation :deep(.arco-menu-item) {
  height: auto;
  min-height: 40px;
  line-height: 1.4;
  white-space: normal;
  display: flex;
  align-items: center;
}
.settings-content {
  min-width: 0;
}
@container (max-width: 700px) {
  .settings-shell {
    grid-template-columns: minmax(0, 1fr);
  }
  .settings-navigation {
    position: static;
  }
  .settings-navigation :deep(.arco-menu-inner) {
    display: flex;
    flex-wrap: wrap;
  }
  .settings-navigation :deep(.arco-menu-item) {
    flex: 1 1 180px;
  }
}
.settings-layout {
  display: grid;
  gap: 16px;
}
.section-description {
  color: var(--color-text-2);
  margin: 0 0 16px;
}
.account-panel {
  margin-top: 16px;
}
</style>
