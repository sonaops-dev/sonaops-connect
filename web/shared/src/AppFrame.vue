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
  Tooltip,
  Card,
} from '@arco-design/web-vue'
import {
  IconClose,
  IconExport,
  IconHome,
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
  navigation: { name: string; title: string; icon: Component; group?: string }[]
}>()
const emit = defineEmits<{ page: [name: string]; logout: [] }>()
const groups = computed(() => {
  const groups = new Map<string, typeof props.navigation>()
  for (const item of props.navigation) {
    const group = item.group ?? ''
    const entries = groups.get(group)
    if (entries) entries.push(item)
    else groups.set(group, [item])
  }
  return [...groups]
})
const current = computed(() => props.navigation.find((item) => item.name === props.page))
const workspaceName = computed(() =>
  t(props.mode === 'console' ? 'common.adminConsole' : 'common.developerPortal'),
)
const open = ref(false)
const keyboardViewport = ref<number>()
const collapsed = ref(false)
const openButton = ref<InstanceType<typeof Button>>()
const desktopButton = ref<InstanceType<typeof Button>>()
const closeButton = ref<InstanceType<typeof Button>>()
const sidebar = ref<HTMLElement>()
const mainContent = ref<HTMLElement>()
const pageScroll = ref<HTMLElement>()
const accountOpen = ref(false)
const accountContainer = ref<HTMLElement>()
const accountButton = ref<InstanceType<typeof Button>>()
const signOutButton = ref<InstanceType<typeof Button>>()
function closeAccount(restoreFocus = false) {
  accountOpen.value = false
  if (restoreFocus) accountButton.value?.$el?.focus()
}
function openAccountAndFocus() {
  accountOpen.value = true
  void nextTick(() => signOutButton.value?.$el?.focus())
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
  () =>
    nextTick(() => {
      if (pageScroll.value) pageScroll.value.scrollTop = 0
      if (mainContent.value) mainContent.value.scrollTop = 0
      mainContent.value?.focus({ preventScroll: true })
    }),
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
function updateVisualViewport() {
  const viewport = window.visualViewport
  keyboardViewport.value =
    viewport && viewport.scale === 1 && viewport.height < window.innerHeight - 80
      ? Math.round(viewport.height)
      : undefined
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
  window.visualViewport?.addEventListener('resize', updateVisualViewport)
  updateVisualViewport()
  document.addEventListener('pointerdown', onPointerDown)
})
onUnmounted(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('resize', onResize)
  window.visualViewport?.removeEventListener('resize', updateVisualViewport)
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
function navigate(event: MouseEvent, name: string) {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  if (open.value) closeNavigation()
  emit('page', name)
}

function deactivatePage(element: Element) {
  element.setAttribute('inert', '')
}
</script>

<template>
  <div
    class="workspace"
    :class="[mode, { 'workspace-collapsed': collapsed }]"
    :style="keyboardViewport ? { height: `${keyboardViewport}px` } : undefined"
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
    <header
      class="topbar"
      :inert="open || undefined"
    >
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
      <div class="topbar-brand">
        <img
          class="logomark"
          src="/logo.svg"
          alt=""
        />
        <strong :title="platform.title">{{ platform.title }}</strong>
      </div>
      <div class="topbar-actions">
        <LanguageSelect />
        <Button
          type="outline"
          shape="circle"
          class="theme-button"
          :aria-label="dark ? t('appFrame.switchToLightTheme') : t('appFrame.switchToDarkTheme')"
          @click="dark = !dark"
        >
          <template #icon><IconMoon v-if="dark" /><IconSun v-else /></template>
        </Button>
        <div
          ref="accountContainer"
          class="account-menu"
          @focusout="onAccountFocusout"
        >
          <Button
            ref="accountButton"
            type="text"
            shape="circle"
            class="account-button"
            :aria-label="t('common.accountMenu', { email: session.email })"
            :aria-expanded="accountOpen"
            aria-controls="account-menu-actions"
            @click="accountOpen = !accountOpen"
            @keydown.down.prevent="openAccountAndFocus"
            ><Avatar
              :size="32"
              aria-hidden="true"
              ><IconUser
            /></Avatar>
          </Button>
          <Card
            v-if="accountOpen"
            id="account-menu-actions"
            class="account-popup"
            :title="session.email"
            :body-style="{ padding: '8px' }"
          >
            <Button
              ref="signOutButton"
              long
              @click="signOut"
              @keydown.up.prevent="accountButton?.$el?.focus()"
            >
              <template #icon><IconExport /></template>
              {{ t('appFrame.signOut') }}
            </Button>
          </Card>
        </div>
      </div>
    </header>
    <aside
      ref="sidebar"
      class="sidebar"
      :class="{ 'sidebar-open': open }"
      :aria-label="t('appFrame.mainNavigation')"
      @focusin="revealKeyboardNavigation"
    >
      <div
        v-if="open"
        class="side-brand"
      >
        <img
          class="logomark"
          src="/logo.svg"
          alt=""
        />
        <div class="brand-name">
          <strong>{{ platform.title }}</strong>
          <span>{{ workspaceName }}</span>
        </div>
        <Button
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
          :auto-scroll-into-view="false"
        >
          <component
            v-for="[group, entries] in groups"
            :key="group"
            :is="group ? MenuItemGroup : 'div'"
            :title="group || undefined"
            class="workspace-nav-section"
          >
            <MenuItem
              v-for="item in entries"
              :key="item.name"
            >
              <Tooltip
                :content="item.title"
                position="right"
                :disabled="!collapsed || open"
              >
                <a
                  class="nav-link"
                  :href="'#' + item.name"
                  :aria-current="page === item.name ? 'page' : undefined"
                  @click.stop="navigate($event, item.name)"
                >
                  <component
                    :is="item.icon"
                    :size="16"
                    aria-hidden="true"
                  />
                  <span>{{ item.title }}</span>
                </a>
              </Tooltip>
            </MenuItem>
          </component>
        </Menu>
      </nav>
      <Button
        ref="desktopButton"
        class="desktop-toggle"
        type="secondary"
        size="small"
        :aria-expanded="!collapsed"
        aria-controls="workspace-navigation"
        :aria-label="collapsed ? t('appFrame.expandNavigation') : t('appFrame.collapseNavigation')"
        @click="collapsed = !collapsed"
      >
        <IconMenuUnfold v-if="collapsed" /><IconMenuFold v-else />
      </Button>
    </aside>
    <div
      class="work-body"
      :inert="open || undefined"
    >
      <main
        id="main-content"
        ref="mainContent"
        class="content"
        :class="{ 'overview-scroll': page === 'overview' }"
        tabindex="-1"
      >
        <div class="workspace-breadcrumb">
          <Breadcrumb v-if="current">
            <BreadcrumbItem><IconHome aria-hidden="true" /> {{ workspaceName }}</BreadcrumbItem>
            <BreadcrumbItem v-if="current.group">{{ current.group }}</BreadcrumbItem>
            <BreadcrumbItem>{{ current.title }}</BreadcrumbItem>
          </Breadcrumb>
          <div
            id="workspace-heading-actions"
            style="margin-inline-start: auto"
          ></div>
        </div>
        <Transition
          name="workspace-page"
          mode="out-in"
          @before-leave="deactivatePage"
        >
          <div
            :key="page"
            ref="pageScroll"
            class="workspace-page"
          >
            <slot />
          </div>
        </Transition>
      </main>
    </div>
  </div>
</template>

<style scoped>
.overview-scroll {
  overflow-y: auto;
  overscroll-behavior: contain;
}
.overview-scroll > .workspace-page {
  overflow: visible;
  flex: none;
}
.overview-scroll > .workspace-breadcrumb {
  width: min(100%, 1760px);
  margin-inline: auto;
}
.workspace-page-enter-active {
  transition: opacity 160ms ease-out;
}
.workspace-page-leave-active {
  transition: opacity 90ms ease-in;
}
.workspace-page-enter-from,
.workspace-page-leave-to {
  opacity: 0.82;
}
@media (prefers-reduced-motion: reduce) {
  .workspace-page-enter-from,
  .workspace-page-leave-to {
    opacity: 1;
  }
}
.account-menu {
  position: relative;
}
.account-popup {
  position: absolute;
  right: 0;
  top: calc(100% + 4px);
  z-index: 10;
  min-width: 180px;
  max-width: min(280px, 90vw);
  width: max-content;
}
</style>
