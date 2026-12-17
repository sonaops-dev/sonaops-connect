<script setup lang="ts">
import { t } from './locale'
import {
  Avatar,
  Breadcrumb,
  BreadcrumbItem,
  Button,
  Menu,
  MenuItem,
  MenuItemGroup,
} from '@arco-design/web-vue'
import {
  IconApps,
  IconClose,
  IconMenuFold,
  IconMenuUnfold,
  IconMoon,
  IconSun,
  IconUser,
} from '@arco-design/web-vue/es/icon'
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
const desktopButton = ref<InstanceType<typeof Button>>()
const closeButton = ref<InstanceType<typeof Button>>()
const sidebar = ref<HTMLElement>()
const mainContent = ref<HTMLElement>()
const accountOpen = ref(false)
const accountContainer = ref<HTMLElement>()
const accountButton = ref<InstanceType<typeof Button>>()
const signOutButton = ref<HTMLButtonElement>()
function closeAccount(restoreFocus = false) {
  accountOpen.value = false
  if (restoreFocus) accountButton.value?.$el?.focus()
}
function openAccountAndFocus() {
  accountOpen.value = true
  void nextTick(() => signOutButton.value?.focus())
}
function onAccountFocusout(event: FocusEvent) {
  if (
    !(event.relatedTarget instanceof Node) ||
    !accountContainer.value?.contains(event.relatedTarget)
  )
    closeAccount()
}
function onPointerDown(event: PointerEvent) {
  if (accountOpen.value && !accountContainer.value?.contains(event.target as Node)) closeAccount()
}
function signOut() {
  closeAccount(true)
  emit('logout')
}
watch(
  () => props.page,
  () => nextTick(() => mainContent.value?.focus()),
)
function openNavigation() {
  open.value = true
  nextTick(() => closeButton.value?.$el?.focus())
}
function closeNavigation() {
  open.value = false
  nextTick(() => openButton.value?.$el?.focus())
}
function revealKeyboardNavigation(event: FocusEvent) {
  const target = event.target
  if (
    collapsed.value &&
    !open.value &&
    target instanceof HTMLElement &&
    target.matches('a:focus-visible')
  )
    collapsed.value = false
}
function onKeydown(event: KeyboardEvent) {
  if (accountOpen.value && event.key === 'Escape') {
    event.preventDefault()
    closeAccount(true)
    return
  }
  if (!open.value) return
  if (event.key === 'Escape') {
    event.preventDefault()
    closeNavigation()
    return
  }
  if (event.key !== 'Tab') return
  const focusable = [
    ...(sidebar.value?.querySelectorAll<HTMLElement>(
      'a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])',
    ) ?? []),
  ].filter((element) => element.getClientRects().length > 0 && element.tabIndex >= 0)
  if (!focusable.length) return
  const first = focusable[0]
  const last = focusable[focusable.length - 1]
  if (
    event.shiftKey &&
    (document.activeElement === first || !sidebar.value?.contains(document.activeElement))
  ) {
    event.preventDefault()
    last.focus()
  } else if (
    !event.shiftKey &&
    (document.activeElement === last || !sidebar.value?.contains(document.activeElement))
  ) {
    event.preventDefault()
    first.focus()
  }
}
function onResize() {
  if (open.value && window.innerWidth > 700) {
    open.value = false
    nextTick(() => desktopButton.value?.$el?.focus())
  }
}
onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('resize', onResize)
  document.addEventListener('pointerdown', onPointerDown)
})
onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('resize', onResize)
  document.removeEventListener('pointerdown', onPointerDown)
})
const dark = ref(localStorage.getItem('sonaops-theme') === 'dark')
watch(
  dark,
  (value) => {
    document.body.setAttribute('arco-theme', value ? 'dark' : 'light')
    localStorage.setItem('sonaops-theme', value ? 'dark' : 'light')
  },
  { immediate: true },
)
function navigate(name: string | number | Record<string, any> | undefined) {
  if (typeof name !== 'string') return
  if (open.value) closeNavigation()
  emit('page', name)
}
</script>

<template>
  <div
    class="workspace"
    :class="[mode, { 'workspace-collapsed': collapsed }]"
  >
    <a
      class="skip-link"
      href="#main-content"
      @click.prevent="mainContent?.focus()"
      >{{ t('appFrame.skipToContent') }}</a
    >
    <div
      v-if="open"
      class="sidebar-overlay"
      aria-hidden="true"
      @click="closeNavigation"
    ></div>
    <aside
      ref="sidebar"
      class="sidebar"
      :class="{ 'sidebar-open': open }"
      :aria-label="t('appFrame.mainNavigation')"
      @focusin="revealKeyboardNavigation"
    >
      <div class="side-brand">
        <span class="logomark"><IconApps /></span>
        <strong
          v-if="!collapsed || open"
          class="brand-name"
          >{{ platform.title }}</strong
        >
        <Button
          v-if="open"
          ref="closeButton"
          class="mobile-close"
          type="text"
          :aria-label="t('appFrame.closeNavigation')"
          @click="closeNavigation"
          ><IconClose
        /></Button>
      </div>
      <nav
        id="workspace-navigation"
        :aria-label="t('appFrame.mainNavigation')"
      >
        <Menu
          :selected-keys="[page]"
          :collapsed="collapsed && !open"
          @menu-item-click="navigate"
        >
          <MenuItemGroup
            v-for="group in groups"
            :key="group"
            :title="group"
          >
            <MenuItem
              v-for="item in navigation.filter((entry) => entry.group === group)"
              :key="item.name"
            >
              <template #icon
                ><component
                  :is="item.icon"
                  :size="17" /></template
              ><a
                :href="'#' + item.name"
                :aria-current="page === item.name ? 'page' : undefined"
                @click.prevent.stop="navigate(item.name)"
                >{{ item.title }}</a
              >
            </MenuItem>
          </MenuItemGroup>
        </Menu>
      </nav>
    </aside>
    <div
      class="work-body"
      :inert="open || undefined"
    >
      <header class="topbar">
        <Button
          ref="desktopButton"
          class="desktop-toggle"
          type="text"
          :aria-label="
            collapsed ? t('appFrame.expandNavigation') : t('appFrame.collapseNavigation')
          "
          @click="collapsed = !collapsed"
        >
          <IconMenuUnfold v-if="collapsed" /><IconMenuFold v-else />
        </Button>
        <Button
          ref="openButton"
          class="mobile-toggle"
          type="text"
          :aria-label="t('appFrame.openNavigation')"
          :aria-expanded="open"
          aria-controls="workspace-navigation"
          @click="openNavigation"
          ><IconMenuUnfold
        /></Button>
        <Breadcrumb
          ><BreadcrumbItem>{{
            mode === 'console' ? t('common.adminConsole') : t('common.developerPortal')
          }}</BreadcrumbItem
          ><BreadcrumbItem>{{ title }}</BreadcrumbItem></Breadcrumb
        >
        <div class="topbar-actions">
          <LanguageSelect />
          <Button
            type="text"
            :aria-label="dark ? t('appFrame.switchToLightTheme') : t('appFrame.switchToDarkTheme')"
            @click="dark = !dark"
            ><IconSun v-if="dark" /><IconMoon v-else
          /></Button>
          <div
            ref="accountContainer"
            class="account-menu"
            @focusout="onAccountFocusout"
          >
            <Button
              ref="accountButton"
              type="text"
              class="account-button"
              :aria-label="t('common.accountMenu', { email: session.email })"
              :aria-expanded="accountOpen"
              aria-controls="account-menu-actions"
              @click="accountOpen = !accountOpen"
              @keydown.down.prevent="openAccountAndFocus"
              ><Avatar
                :size="28"
                aria-hidden="true"
                ><IconUser
              /></Avatar>
              <span>{{ session.email }}</span></Button
            >
            <div
              v-if="accountOpen"
              id="account-menu-actions"
              class="account-popup"
            >
              <button
                ref="signOutButton"
                type="button"
                @click="signOut"
                @keydown.up.prevent="accountButton?.$el?.focus()"
              >
                {{ t('appFrame.signOut') }}
              </button>
            </div>
          </div>
        </div>
      </header>
      <main
        id="main-content"
        ref="mainContent"
        class="content"
        tabindex="-1"
      >
        <slot />
      </main>
    </div>
  </div>
</template>

<style scoped>
.account-menu {
  position: relative;
}
.account-popup {
  position: absolute;
  right: 0;
  top: calc(100% + 4px);
  z-index: 10;
  min-width: 144px;
  padding: 4px;
  background: var(--color-bg-popup);
  border: 1px solid var(--color-border-2);
  border-radius: 6px;
  box-shadow: 0 4px 14px rgb(0 0 0 / 15%);
}
.account-popup button {
  display: block;
  width: 100%;
  padding: 8px 12px;
  text-align: start;
  color: var(--color-text-1);
  background: transparent;
  border: 0;
  border-radius: 4px;
  cursor: pointer;
}
.account-popup button:hover {
  background: var(--color-fill-2);
}
</style>
