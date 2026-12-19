import type { BuildOptions } from 'vite'

// Keep canvas rendering out of the workspace startup graph.
export const workspaceBuild: BuildOptions = {
  rolldownOptions: {
    output: {
      codeSplitting: {
        groups: [{ name: 'chart-renderer', test: /[\\/]node_modules[\\/]zrender[\\/]/ }],
      },
    },
  },
}
