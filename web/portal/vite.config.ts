import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

import { workspaceStartupHtml } from '../shared/startupHtml.ts'

export default defineConfig({
  publicDir: '../shared/public',
  plugins: [vue(), workspaceStartupHtml()],
})
