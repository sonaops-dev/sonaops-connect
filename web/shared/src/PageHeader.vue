<script setup lang="ts">
import { inject } from 'vue'
import { Breadcrumb, BreadcrumbItem } from '@arco-design/web-vue'
import { IconHome } from '@arco-design/web-vue/es/icon'
import { useDesktopColumns } from './useDesktopColumns'
import { workspaceLocation } from './pageData'

const location = inject(workspaceLocation)
const desktop = useDesktopColumns()
export interface ParentPage {
  resourceHref?: string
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
    <h1 class="visually-hidden">{{ title }}</h1>
    <div class="identity">
      <Breadcrumb class="path-items">
        <BreadcrumbItem
          v-if="location?.name === 'overview'"
          aria-current="page"
          ><IconHome aria-hidden="true" /> {{ title }}</BreadcrumbItem
        >
        <template v-else>
          <BreadcrumbItem v-if="location?.group && (desktop || !parent)">{{
            location.group
          }}</BreadcrumbItem>
          <BreadcrumbItem v-if="desktop && parent?.resourceHref && location"
            ><a :href="parent.resourceHref">{{ location.title }}</a></BreadcrumbItem
          >
          <BreadcrumbItem v-if="parent"
            ><a
              :href="parent.href"
              @click="follow($event, parent)"
              >{{ parent.title }}</a
            ></BreadcrumbItem
          >
          <BreadcrumbItem aria-current="page">{{ title }}</BreadcrumbItem>
        </template>
      </Breadcrumb>
      <span
        v-if="location?.scope && !parent"
        class="scope"
        >{{ location.scope }}</span
      >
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
.scope {
  color: var(--color-text-2);
  font-size: 12px;
}
.page-header {
  flex: none;
  min-height: 52px;
  padding-block: 10px;
  justify-content: space-between;
  column-gap: 16px;
}
.identity {
  flex: 1 1 auto;
}
.path-items {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
}
.actions {
  margin-inline-start: auto;
  max-width: 100%;
}
</style>
