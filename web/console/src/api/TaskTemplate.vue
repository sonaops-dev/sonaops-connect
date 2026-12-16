<script setup lang="ts">
import { ref } from 'vue'
import Modal from '../../../shared/src/Modal.vue'
import { t } from '../../../shared/src/locale'
import { admin } from '../consoleAPI'
import type { APIRoute } from '../../../shared/src/api'
import type { Group, UpstreamChoice } from '../consoleAPI'
import { useAction } from '../../../shared/src/pageData'
const props = defineProps<{ groups: Group[]; upstreams: UpstreamChoice[] }>()
const emit = defineEmits<{ close: []; created: [rows: APIRoute[]] }>()
const input = ref({
  name: '',
  key: '',
  group_id: props.groups[0]?.id || '',
  upstream_id: '',
  public_base_path: '/api/jobs',
  upstream_base_path: '/jobs',
  include_events: true,
  result_format: 'json',
})
const plan = ref<{ revision: string; apis: APIRoute[] }>()
const { busy, error, run } = useAction()
async function submit() {
  await run(async () => {
    if (!plan.value) {
      plan.value = await admin.send('task-templates/plan', 'POST', input.value)
      return
    }
    const rows = await admin.send<APIRoute[]>('task-templates', 'POST', {
      input: input.value,
      revision: plan.value.revision,
    })
    emit('created', rows)
  })
}
</script>
<template>
  <Modal
    :title="t('task.template')"
    :busy="busy"
    :error="error"
    :submit="plan ? t('task.createDrafts') : t('workspace.preview')"
    wide
    @close="emit('close')"
    @submit="submit"
  >
    <p>{{ t('task.boundary') }}</p>
    <template v-if="!plan">
      <label
        >{{ t('common.name')
        }}<input
          v-model="input.name"
          :aria-label="t('common.name')"
          required
          maxlength="100"
      /></label>
      <label
        >{{ t('task.key')
        }}<input
          v-model="input.key"
          :aria-label="t('task.key')"
          required
          pattern="[a-z][a-z0-9._-]{0,64}"
      /></label>
      <label
        >{{ t('task.group')
        }}<select
          v-model="input.group_id"
          :aria-label="t('task.group')"
          required
        >
          <option
            v-for="group in groups"
            :key="group.id"
            :value="group.id"
          >
            {{ group.name }}
          </option>
        </select></label
      >
      <label
        >{{ t('task.upstream')
        }}<select
          v-model="input.upstream_id"
          :aria-label="t('task.upstream')"
          required
        >
          <option
            value=""
            disabled
          >
            —
          </option>
          <option
            v-for="upstream in upstreams.filter(
              (u) =>
                u.enabled &&
                u.published_config?.revision &&
                u.published_config?.caller_identity?.type === 'signed_jwt',
            )"
            :key="upstream.id"
            :value="upstream.id"
          >
            {{ upstream.name }}
          </option>
        </select></label
      >
      <label
        >{{ t('task.publicBase')
        }}<input
          v-model="input.public_base_path"
          :aria-label="t('task.publicBase')"
          required
      /></label>
      <label
        >{{ t('task.upstreamBase')
        }}<input
          v-model="input.upstream_base_path"
          :aria-label="t('task.upstreamBase')"
          required
      /></label>
      <label
        >{{ t('task.resultFormat')
        }}<select
          v-model="input.result_format"
          :aria-label="t('task.resultFormat')"
        >
          <option value="json">JSON</option>
          <option value="raw">PDF</option>
        </select></label
      >
      <label
        ><input
          v-model="input.include_events"
          type="checkbox"
        />{{ t('task.includeEvents') }}</label
      >
    </template>
    <template v-else>
      <p>{{ t('task.reviewDrafts') }}</p>
      <ul>
        <li
          v-for="row in plan.apis"
          :key="row.path + row.method"
        >
          <code>{{ row.method }} {{ row.path }}</code>
        </li>
      </ul>
      <button
        type="button"
        @click="plan = undefined"
      >
        {{ t('task.edit') }}
      </button>
    </template>
  </Modal>
</template>
