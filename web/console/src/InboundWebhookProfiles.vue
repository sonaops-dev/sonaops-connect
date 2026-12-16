<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { ref } from 'vue'
import Modal from '../../shared/src/Modal.vue'
import { t } from '../../shared/src/locale'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin, type InboundWebhookProfile } from './consoleAPI'

const props = defineProps<{ upstreamId: string; canWrite: boolean; canRotate: boolean }>()
const emit = defineEmits<{ close: [] }>()
const path = `upstreams/${props.upstreamId}/webhook-profiles`
const {
  data: profiles,
  refresh,
  error: loadError,
} = usePageData(() => admin.list<InboundWebhookProfile>(path), [])
const { busy, error, run } = useAction()
const name = ref('')
const key = ref('')
const selected = ref('')
const secret = ref('')
const overlap = ref(300)

function selectProfile(id: string) {
  selected.value = id
  secret.value = ''
}

async function create() {
  await run(async () => {
    await admin.send(path, 'POST', { name: name.value.trim(), key: key.value.trim() })
    name.value = ''
    key.value = ''
    await refresh()
  })
}

async function stage(profile: string) {
  const value = secret.value
  secret.value = ''
  await run(async () => {
    await admin.send(`${path}/${profile}/credentials`, 'POST', { secret: value })
    selected.value = ''
    await refresh()
  })
}

async function changeCredential(
  profile: string,
  credential: string,
  action: 'activate' | 'revoke',
) {
  await run(async () => {
    const body = action === 'activate' ? { overlap_seconds: overlap.value } : {}
    await admin.send(`${path}/${profile}/credentials/${credential}/${action}`, 'POST', body)
    await refresh()
  })
}

async function toggle(profile: InboundWebhookProfile) {
  await run(async () => {
    await admin.send(`${path}/${profile.id}`, 'PATCH', { enabled: !profile.enabled })
    await refresh()
  })
}
</script>

<template>
  <Modal
    :title="t('workspace.webhook.profiles')"
    :error="error || loadError"
    :busy="busy"
    wide
    @close="emit('close')"
  >
    <div
      v-if="canWrite"
      class="form-grid"
    >
      <label
        >{{ t('common.name')
        }}<input
          v-model.trim="name"
          maxlength="120"
      /></label>
      <label
        >{{ t('workspace.webhook.key')
        }}<input
          v-model.trim="key"
          maxlength="80"
      /></label>
      <Button
        html-type="button"
        :disabled="busy || !name || !key"
        @click="create"
      >
        {{ t('workspace.webhook.addProfile') }}
      </Button>
    </div>
    <section
      v-for="profile in profiles"
      :key="profile.id"
    >
      <h3>
        {{ profile.name }} · <code>{{ profile.key }}</code>
      </h3>
      <Button
        v-if="canRotate"
        html-type="button"
        :disabled="busy"
        @click="toggle(profile)"
      >
        {{ t(profile.enabled ? 'workspace.webhook.disable' : 'workspace.webhook.enable') }}
      </Button>
      <div
        v-if="canRotate && selected === profile.id"
        class="form-grid"
      >
        <label
          >{{ t('workspace.webhook.secret')
          }}<input
            v-model="secret"
            type="password"
            autocomplete="off"
        /></label>
        <Button
          html-type="button"
          :disabled="busy || !secret"
          @click="stage(profile.id)"
        >
          {{ t('workspace.webhook.stage') }}
        </Button>
      </div>
      <Button
        v-else-if="canRotate && !profile.versions.some((version) => version.state === 'pending')"
        html-type="button"
        :disabled="busy"
        @click="selectProfile(profile.id)"
      >
        {{ t('workspace.webhook.stage') }}
      </Button>
      <label v-if="canRotate && profile.versions.some((version) => version.state === 'pending')">
        {{ t('workspace.webhook.overlap') }}
        <input
          v-model.number="overlap"
          type="number"
          min="0"
          max="3600"
        />
      </label>
      <ul>
        <li
          v-for="version in profile.versions"
          :key="version.id"
          class="action-row"
        >
          <code>{{ version.id }}</code>
          <span>{{ version.state }}</span>
          <time v-if="version.expires_at">{{ version.expires_at }}</time>
          <Button
            v-if="canRotate && version.state === 'pending'"
            html-type="button"
            :disabled="busy"
            @click="changeCredential(profile.id, version.id, 'activate')"
          >
            {{ t('workspace.webhook.activate') }}
          </Button>
          <Button
            v-if="canRotate && version.state !== 'revoked'"
            html-type="button"
            :disabled="busy"
            @click="changeCredential(profile.id, version.id, 'revoke')"
          >
            {{ t('workspace.webhook.revoke') }}
          </Button>
        </li>
      </ul>
    </section>
  </Modal>
</template>
