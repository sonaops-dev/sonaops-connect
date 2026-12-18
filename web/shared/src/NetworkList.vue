<script setup lang="ts">
import { computed } from 'vue'
import { Button, Textarea } from '@arco-design/web-vue'
import { locale, t } from './locale'
const addresses = defineModel<string>({ required: true })
const normalized = computed(() => {
  const values = (addresses.value ?? '')
    .split(/[\s,]+/)
    .filter(Boolean)
    .map((address) => {
      if (
        /^(?:0|[1-9]\d{0,2})(?:\.(?:0|[1-9]\d{0,2})){3}$/.test(address) &&
        address.split('.').every((part) => Number(part) <= 255)
      )
        return address + '/32'
      if (address.includes(':') && /^[\da-f:]+$/i.test(address)) {
        try {
          new URL('http://[' + address + ']/')
          return address + '/128'
        } catch {
          return address
        }
      }
      return address
    })
  return [...new Set(values)].join('\n')
})
</script>
<template>
  <div class="networks">
    <Textarea
      v-model="addresses"
      :auto-size="{ minRows: 2, maxRows: 6 }"
      :placeholder="t('applications.oneCidrRangePerLine')"
      :textarea-attrs="{ 'aria-label': t('applications.ipAllowlist') }"
    />
    <Button
      v-if="addresses && normalized !== addresses.trim()"
      type="text"
      size="small"
      @click="addresses = normalized"
      >{{
        locale === 'zh-CN'
          ? '单个 IP 转为网段并去重'
          : 'Convert single IPs to CIDR and remove duplicates'
      }}</Button
    >
  </div>
</template>
<style scoped>
.networks {
  width: 100%;
  min-width: 0;
}
</style>
