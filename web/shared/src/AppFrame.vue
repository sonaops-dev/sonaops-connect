<script setup lang="ts">
import { t } from './locale'
import { Avatar, Breadcrumb, BreadcrumbItem, Button, Dropdown, Doption, Menu, MenuItem, MenuItemGroup } from '@arco-design/web-vue'
import { IconApps, IconClose, IconMenuFold, IconMenuUnfold, IconMoon, IconSun } from '@arco-design/web-vue/es/icon'
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import type { Component } from 'vue'
import type { PlatformBrand } from './usePlatform'
import type { Session } from './api'
import LanguageSelect from './LanguageSelect.vue'

const props = defineProps<{
  mode: 'console' | 'portal'
  page: string
  session: Session
  platform: PlatformBrand
  navigation: { name: string; title: string; icon: Component; group: string }[]
}>()
const emit = defineEmits<{ page: [name: string]; logout: [] }>()
const groups = computed(() => [...new Set(props.navigation.map((item) => item.group))])
const title = computed(() => props.navigation.find((item) => item.name === props.page)?.title)
const open = ref(false)
const collapsed = ref(false)
const openButton = ref<InstanceType<typeof Button>>()
function closeNavigation() {
  open.value = false
  nextTick(() => openButton.value?.$el?.focus())
}
function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && open.value) closeNavigation()
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
const dark = ref(localStorage.getItem('sonaops-theme') === 'dark')
watch(dark, (value) => {
  document.body.setAttribute('arco-theme', value ? 'dark' : 'light')
  localStorage.setItem('sonaops-theme', value ? 'dark' : 'light')
}, { immediate: true })
function navigate(name: string | number | Record<string, any> | undefined) {
  if (typeof name !== 'string') return
  open.value = false
  emit('page', name)
}
</script>

<template>
  <div class="workspace" :class="[mode, { 'workspace-collapsed': collapsed }]">
    <button v-if="open" class="sidebar-overlay" :aria-label="t('appFrame.closeNavigation')" @click="closeNavigation"></button>
    <aside class="sidebar" :class="{ 'sidebar-open': open }" :aria-label="t('appFrame.mainNavigation')">
      <div class="side-brand">
        <span class="logomark"><IconApps /></span>
        <strong v-if="!collapsed || open" class="brand-name">{{ platform.title }}</strong>
        <Button v-if="open" class="mobile-close" type="text" :aria-label="t('appFrame.closeNavigation')" @click="closeNavigation"><IconClose /></Button>
      </div>
      <nav id="workspace-navigation" :aria-label="t('appFrame.mainNavigation')">
        <Menu :selected-keys="[page]" :collapsed="collapsed && !open" @menu-item-click="navigate">
          <MenuItemGroup v-for="group in groups" :key="group" :title="group">
            <MenuItem v-for="item in navigation.filter((entry) => entry.group === group)" :key="item.name">
              <template #icon><component :is="item.icon" :size="17" /></template><a :href="'#' + item.name" :aria-current="page === item.name ? 'page' : undefined" @click.prevent.stop="navigate(item.name)">{{ item.title }}</a>
            </MenuItem>
          </MenuItemGroup>
        </Menu>
      </nav>
    </aside>
    <div class="work-body">
      <header class="topbar">
        <Button class="desktop-toggle" type="text" :aria-label="collapsed ? t('appFrame.expandNavigation') : t('appFrame.collapseNavigation')" @click="collapsed = !collapsed">
          <IconMenuUnfold v-if="collapsed" /><IconMenuFold v-else />
        </Button>
        <Button ref="openButton" class="mobile-toggle" type="text" :aria-label="t('appFrame.openNavigation')" :aria-expanded="open" aria-controls="workspace-navigation" @click="open = true"><IconMenuUnfold /></Button>
        <Breadcrumb><BreadcrumbItem>{{ mode === 'console' ? t('common.adminConsole') : t('common.developerPortal') }}</BreadcrumbItem><BreadcrumbItem>{{ title }}</BreadcrumbItem></Breadcrumb>
        <div class="topbar-actions">
          <LanguageSelect />
          <Button type="text" :aria-label="dark ? t('appFrame.switchToLightTheme') : t('appFrame.switchToDarkTheme')" @click="dark = !dark"><IconSun v-if="dark" /><IconMoon v-else /></Button>
          <Dropdown trigger="click" @select="(value) => { if (value === 'logout') emit('logout') }">
            <Button type="text" class="account-button" :aria-label="t('common.accountMenu', { email: session.email })"><Avatar :size="28">{{ session.email[0]?.toUpperCase() }}</Avatar><span>{{ session.email }}</span></Button>
            <template #content><Doption value="logout">{{ t('appFrame.signOut') }}</Doption></template>
          </Dropdown>
        </div>
      </header>
      <main class="content"><slot /></main>
    </div>
  </div>
</template>
