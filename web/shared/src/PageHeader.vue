<script setup lang="ts">
export interface ParentPage {
  title: string
  href: string
  back: () => unknown
}
defineProps<{ title: string; parent?: ParentPage }>()
function follow(event: MouseEvent, parent: ParentPage) {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  parent.back()
}
</script>
<template>
  <header class="page-header">
    <div class="identity">
      <template v-if="parent"
        ><a
          :href="parent.href"
          @click="follow($event, parent)"
          >{{ parent.title }}</a
        ><span aria-hidden="true">/</span></template
      >
      <h1>{{ title }}</h1>
      <slot name="after-title" />
    </div>
    <div
      v-if="$slots.actions"
      class="actions"
    >
      <slot name="actions" />
    </div>
  </header>
</template>
<style scoped>
.page-header,
.identity,
.actions {
  display: flex;
  align-items: center;
  min-width: 0;
  flex-wrap: wrap;
  gap: 8px;
}
.page-header {
  flex: none;
  min-height: 44px;
  padding-block: 6px;
  margin-bottom: 8px;
  justify-content: space-between;
  column-gap: 16px;
}
.identity {
  flex: 1 1 auto;
}
.identity a {
  color: var(--color-text-2);
  display: inline-flex;
  align-items: center;
  min-height: 32px;
  overflow-wrap: anywhere;
  font-size: 14px;
}
.identity a:hover,
.identity a:focus-visible {
  color: rgb(var(--primary-6));
  text-decoration: underline;
}
.identity > span {
  color: var(--color-text-3);
}
.actions {
  margin-inline-start: auto;
  max-width: 100%;
}
h1 {
  margin: 0;
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 16px;
  font-weight: 500;
  line-height: 24px;
  color: var(--color-text-1);
}
</style>
