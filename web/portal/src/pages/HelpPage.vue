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
      <h2>1. 获取应用令牌</h2>
      <p>
        用 AppKey 和 AppSecret 进行 HTTP Basic 认证，表单提交
        <code>grant_type=client_credentials</code>。服务将返回短期 <code>access_token</code>。
      </p>
      <pre class="code-block">{{ command }}</pre>
      <h2>2. 调用已授权 API</h2>
      <p>为 API 请求添加下方 Header，使用实际获取的令牌。可从 API 文档进入在线调试。</p>
      <pre class="code-block">Authorization: Bearer ACCESS_TOKEN</pre>
      <h2>3. 排查调用</h2>
      <p>响应附带 <code>request_id</code>。请记录该值，并在调用日志中匹配响应状态与耗时。</p>
      <p v-if="settings.support_email">
        支持邮箱 <a :href="'mailto:' + settings.support_email">{{ settings.support_email }}</a>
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
