import { defineAsyncComponent, defineComponent, h } from 'vue'
import type { Component, PropType } from 'vue'
import type { PageHeading } from './pageData'
import PageView from './PageView.vue'

const LoadingPage = defineComponent({
  inheritAttrs: false,
  props: {
    heading: { type: Object as PropType<PageHeading>, required: true },
  },
  setup(props) {
    return () =>
      h(PageView, {
        title: props.heading.title,
        description: props.heading.description,
        loadStatus: 'initial-loading',
      })
  },
})

export function defineWorkspacePage(loader: () => Promise<{ default: Component }>) {
  return defineAsyncComponent({ loader, loadingComponent: LoadingPage, delay: 0 })
}
