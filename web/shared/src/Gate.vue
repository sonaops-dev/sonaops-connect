<script setup lang="ts">
import { ArrowDown, ArrowRight, Blocks, Braces, Cable, KeyRound, ShieldCheck } from '@lucide/vue'
import { Button } from '@arco-design/web-vue'
import { computed, ref } from 'vue'
import { message, request } from './api'

const props = defineProps<{ mode: 'console' | 'portal'; bootstrap: boolean; error: string }>()
const inPortal = computed(() => props.mode === 'portal')
const form = ref(inPortal.value && new URLSearchParams(location.hash.slice(1)).has('invite') ? 'invite' : '')
const token = ref(
  form.value === 'invite' ? new URLSearchParams(location.hash.slice(1)).get('invite') || '' : '',
)
if (token.value) history.replaceState(null, '', location.pathname)
const email = ref('')
const password = ref('')
const busy = ref(false)
const error = ref('')
function closeForm() {
  form.value = ''
  token.value = ''
  password.value = ''
  error.value = ''
}
async function register() {
  busy.value = true
  error.value = ''
  try {
    if (form.value === 'invite') {
      await request('/auth/invite', 'POST', { token: token.value, password: password.value })
    } else {
      await request('/auth/bootstrap', 'POST', {
        token: token.value,
        email: email.value,
        password: password.value,
      })
    }
    token.value = ''
    password.value = ''
    location.assign('/auth/login')
  } catch (err) {
    error.value = message(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="landing">
    <header class="landing-nav">
      <div class="landing-brand">
        <span class="logomark"><Blocks :size="20" /></span
        ><span><strong>Sonaops</strong><small>OPEN API</small></span
        ><span class="role-label">{{ inPortal ? '开发者门户' : '运营后台' }}</span>
      </div>
      <a class="login-link" href="/auth/login">登录 <ArrowRight :size="16" /></a>
    </header>
    <main class="landing-main">
      <div class="landing-copy">
        <p class="landing-label"><span></span>{{ inPortal ? '开发者工作台' : '平台运营工作台' }}</p>
        <h1>{{ inPortal ? '从一个请求，开始连接。' : '在一个工作台运营开放平台。' }}</h1>
        <p class="landing-description">
          {{
            inPortal
              ? '查阅接口文档，创建应用并申请授权，在门户验证你的第一条调用。'
              : '集中管理 API、上游和应用权限。配置变更通过版本发布，可按需回滚。'
          }}
        </p>
        <p v-if="error || props.error" role="alert" class="error-notice">{{ error || props.error }}</p>
        <form v-if="form" class="access-form" @submit.prevent="register">
          <h2>{{ form === 'invite' ? '接受邀请' : '创建首个管理员' }}</h2>
          <label
            >{{ form === 'invite' ? '邀请令牌' : '初始化令牌'
            }}<input v-model="token" type="password" autocomplete="off" required
          /></label>
          <label v-if="form === 'bootstrap'"
            >管理员邮箱<input v-model="email" type="email" autocomplete="username" required
          /></label>
          <label
            >密码<input
              v-model="password"
              type="password"
              autocomplete="new-password"
              required
              minlength="14"
              maxlength="72"
          /></label>
          <div class="action-row">
            <Button type="primary" html-type="submit" :loading="busy">{{
              form === 'invite' ? '激活账号' : '创建管理员'
            }}</Button
            ><Button
              type="text"
              @click="closeForm"
              >返回</Button
            >
          </div>
        </form>
        <div v-else class="landing-actions">
          <a class="primary-link" href="/auth/login"
            >{{ inPortal ? '登录开发者门户' : '登录运营后台' }} <ArrowRight :size="17"
          /></a>
          <button
            v-if="inPortal || bootstrap"
            class="link-button"
            @click="form = inPortal ? 'invite' : 'bootstrap'"
          >
            {{ inPortal ? '我有邀请令牌' : '创建首个管理员' }}
          </button>
        </div>
      </div>
      <div class="landing-flow" aria-label="开放平台接入流程">
        <div class="flow-top"><span>接入流程</span><Cable :size="17" /></div>
        <div class="flow-step">
          <span><Braces :size="20" /></span>
          <div>
            <strong>{{ inPortal ? '创建应用' : '配置接口' }}</strong
            ><small>{{ inPortal ? '获取 AppKey 和 AppSecret' : '注册上游并定义请求与响应' }}</small>
          </div>
        </div>
        <ArrowDown class="flow-arrow" :size="16" />
        <div class="flow-step">
          <span><KeyRound :size="20" /></span>
          <div>
            <strong>{{ inPortal ? '申请授权' : '发布 API 版本' }}</strong
            ><small>{{ inPortal ? '选择所需 API 等待审批' : '发布后由网关加载配置' }}</small>
          </div>
        </div>
        <ArrowDown class="flow-arrow" :size="16" />
        <div class="flow-step">
          <span><ShieldCheck :size="20" /></span>
          <div>
            <strong>{{ inPortal ? '发起调用' : '授予应用权限' }}</strong
            ><small>{{ inPortal ? '使用短期令牌调试请求' : '审批申请或向应用直接授权' }}</small>
          </div>
        </div>
      </div>
    </main>
    <footer class="landing-footer">Sonaops Open API</footer>
  </div>
</template>
