<script setup lang="ts">
import { Blocks, ChevronRight, CircleHelp, LogOut, Menu, X } from '@lucide/vue'
import { computed, ref } from 'vue'
import type { Component } from 'vue'
import type { Session } from './api'

const props = defineProps<{
  mode: 'console' | 'portal'
  page: string
  session: Session
  navigation: { name: string; title: string; icon: Component; group: string }[]
}>()
const emit = defineEmits<{ page: [name: string]; logout: [] }>()
const groups = computed(() => [...new Set(props.navigation.map((item) => item.group))])
const title = computed(() => props.navigation.find((item) => item.name === props.page)?.title)
const open = ref(false)
function navigate(name: string) {
  open.value = false
  emit("page", name)
}
</script>

<template>
  <div class="workspace" :class="mode">
    <button v-if="open" class="sidebar-overlay" aria-label="关闭导航" @click="open = false"></button>
    <aside class="sidebar" :class="{ 'sidebar-open': open }" aria-label="主导航">
      <div class="side-brand">
        <span class="logomark"><Blocks :size="20" :stroke-width="2.1" /></span>
        <span><strong>Sonaops</strong><small>OPEN API</small></span>
        <button class="icon-button collapse-on-desktop" aria-label="关闭导航" @click="open = false">
          <X :size="18" />
        </button>
      </div>
      <nav>
        <div v-for="group in groups" :key="group" class="nav-group">
          <p>{{ group }}</p>
          <a
            v-for="item in navigation.filter((item) => item.group === group)"
            :key="item.name"
            :href="'#' + item.name"
            :aria-current="page === item.name ? 'page' : undefined"
            @click.prevent="navigate(item.name)"
          >
            <component :is="item.icon" :size="17" :stroke-width="1.7" />{{ item.title }}
          </a>
        </div>
      </nav>
      <div class="side-account">
        <span class="avatar">{{ session.email[0]?.toUpperCase() }}</span>
        <div>
          <strong>{{ mode === 'console' ? '管理员' : '开发者' }}</strong
          ><small>{{ session.email }}</small>
        </div>
        <button class="icon-button" aria-label="退出登录" title="退出登录" @click="emit('logout')">
          <LogOut :size="16" />
        </button>
      </div>
    </aside>
    <div class="work-body">
      <header class="topbar">
        <button class="icon-button collapse-on-desktop" aria-label="打开导航" @click="open = true">
          <Menu :size="21" />
        </button>
        <div class="breadcrumbs">
          <span>{{ mode === 'console' ? '运营后台' : '开发者门户' }}</span
          ><ChevronRight :size="14" /><strong>{{ title }}</strong>
        </div>
        <span class="topbar-context"><CircleHelp :size="15" /> {{ session.email }}</span>
      </header>
      <main class="content"><slot /></main>
    </div>
  </div>
</template>
