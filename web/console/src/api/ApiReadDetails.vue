<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import type { APIRoute } from '../../../shared/src/api'

defineProps<{ api: APIRoute }>()
</script>

<template>
  <section class="panel padded api-read-details">
    <p v-if="api.description">{{ api.description }}</p>
    <dl>
      <div>
        <dt>{{ t('routeForm.apiGroup') }}</dt>
        <dd>{{ api.group || '-' }}</dd>
      </div>
      <div>
        <dt>{{ t('routeForm.service') }}</dt>
        <dd>{{ api.service || '-' }}</dd>
      </div>
      <div>
        <dt>{{ t('apIs.release') }}</dt>
        <dd>
          {{
            t(
              api.publication_status === 'unpublished_changes'
                ? 'workspace.unpublished'
                : api.published
                  ? 'serviceChanges.published'
                  : 'serviceRelease.draft',
            )
          }}
        </dd>
      </div>
      <div>
        <dt>{{ t('routeForm.publicPath') }}</dt>
        <dd class="action-row">
          <HttpMethod :method="api.method" /><code>{{ api.path }}</code>
        </dd>
      </div>
      <div>
        <dt>{{ t('routeForm.servicePath') }}</dt>
        <dd class="action-row">
          <HttpMethod :method="api.service_method" /><code>{{ api.service_path }}</code>
        </dd>
      </div>
    </dl>
  </section>
</template>

<style scoped>
.api-read-details dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
  gap: 16px;
  margin: 0;
}
.api-read-details dd {
  margin: 4px 0 0;
  overflow-wrap: anywhere;
}
.api-read-details dt {
  color: var(--color-text-2);
}
</style>
