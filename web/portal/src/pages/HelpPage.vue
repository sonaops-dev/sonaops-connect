<script setup lang="ts">
import { computed } from 'vue'
import { usePageData } from '../../../shared/src/pageData'
import { request } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { portal } from '../portalAPI'
const { data, busy, error, refresh } = usePageData(
  async () => {
    const settings = await portal.get<{ title?: string; support_email?: string }>('settings')
    const discovery = await request<{ token_endpoint?: string }>('/.well-known/openid-configuration').catch(
      () => null,
    )
    return { settings, tokenEndpoint: discovery?.token_endpoint ?? '' }
  },
  { settings: {} as { title?: string; support_email?: string }, tokenEndpoint: '' },
)
const settings = computed(() => data.value.settings)
const tokenEndpoint = computed(() => data.value.tokenEndpoint)
const command = computed(
  () =>
    "curl --user 'APP_KEY:APP_SECRET' \\\n  --data 'grant_type=client_credentials' \\\n  '" +
    (tokenEndpoint.value || 'https://api.example.com/oauth/token') +
    "'",
)
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <section class="panel padded guide">
      <h2>1. Get an application token</h2>
      <p>
        Use your AppKey and AppSecret with HTTP Basic authentication. Submit the form field
        <code>grant_type=client_credentials</code>. The response contains a short-lived <code>access_token</code>.
      </p>
      <pre class="code-block">{{ command }}</pre>
      <h2>2. Call an authorized API</h2>
      <p>Add the header below with your access token. Open the debugger from the API documentation.</p>
      <pre class="code-block">Authorization: Bearer ACCESS_TOKEN</pre>
      <h2>3. Troubleshoot requests</h2>
      <p>Use the response’s <code>request_id</code> to find its HTTP status and duration in the request logs.</p>
      <p v-if="settings.support_email">
        Support email <a :href="'mailto:' + settings.support_email">{{ settings.support_email }}</a>
      </p>
    </section>
  </PageView>
</template>
<style scoped>
.guide {
  display: grid;
  gap: 11px;
}
.guide h2:not(:first-child) {
  margin-top: 15px;
}
</style>
