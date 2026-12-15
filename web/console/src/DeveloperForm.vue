<script setup lang="ts">
import { FormItem, Input, Textarea, Select, Option } from '@arco-design/web-vue'
import type { DeveloperProfile } from './consoleAPI'
defineProps<{ profile: DeveloperProfile }>()
</script>

<template>
  <div class="form-grid">
    <FormItem label="Name" required><Input v-model.trim="profile.name" :input-attrs="{ required: true, 'aria-label': 'Name' }" :max-length="120" /></FormItem>
    <FormItem label="Type">
      <Select v-model="profile.kind" aria-label="Type">
        <Option value="individual">Individual</Option>
        <Option value="organization">Organization</Option>
      </Select>
    </FormItem>
    <FormItem label="Contact"><Input v-model.trim="profile.contact" :input-attrs="{ 'aria-label': 'Contact' }" :max-length="120" /></FormItem>
    <FormItem label="Phone"><Input v-model.trim="profile.phone" :max-length="40" :input-attrs="{ inputmode: 'tel', 'aria-label': 'Phone' }" /></FormItem>
    <FormItem label="Notes" class="full"><Textarea v-model.trim="profile.note" :auto-size="{ minRows: 3 }" :max-length="4000" :textarea-attrs="{ 'aria-label': 'Notes' }" /></FormItem>
  </div>
</template>
