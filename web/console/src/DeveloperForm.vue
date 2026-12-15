<script setup lang="ts">
import type { DeveloperProfile } from './consoleAPI'
defineProps<{ profile: DeveloperProfile }>()
</script>

<template>
  <div class="form-grid">
    <label>Name<input v-model.trim="profile.name" required maxlength="120" /></label>
    <label>
      Type
      <select v-model="profile.kind" aria-label="Type">
        <option value="individual">Individual</option>
        <option value="organization">Organization</option>
      </select>
    </label>
    <label>Contact<input v-model.trim="profile.contact" maxlength="120" /></label>
    <label>Phone<input v-model.trim="profile.phone" maxlength="40" type="tel" /></label>
    <label class="full">Notes<textarea v-model.trim="profile.note" rows="3" maxlength="4000" /></label>
  </div>
</template>
