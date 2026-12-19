import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

import { workspaceBuild } from '../shared/build.ts'
import { workspaceStartupHtml } from '../shared/startupHtml.ts'

export default defineConfig({
  build: workspaceBuild,
  publicDir: '../shared/public',
  plugins: [vue(), workspaceStartupHtml()],
})
