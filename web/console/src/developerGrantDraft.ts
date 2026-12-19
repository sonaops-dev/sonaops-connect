import { computed, ref, shallowRef, watch } from 'vue'
import {
  loadAPIChoiceLabels,
  type APIChoice,
  type LoadAPIChoices,
} from '../../shared/src/apiChoices'
import { admin } from './consoleAPI'

type GrantScope = { kind: 'product' | 'group'; id: string; label: string; include: boolean }

interface GrantPreview {
  added: string[]
  removed: string[]
  affected_applications: string[]
  generation: number
  revision: string
  expires_at: string
}

export function useDeveloperGrantDraft(path: string, loadChoices: LoadAPIChoices) {
  const apiIDs = ref<string[]>()
  const initial = ref<string[]>([])
  const grantScopes = ref<GrantScope[]>([])
  const labels = ref(new Map<string, APIChoice>())
  const grantPreview = shallowRef<GrantPreview>()
  const previewExpired = ref(false)
  const added = computed(() => {
    const before = new Set(initial.value)
    return (apiIDs.value ?? []).filter((id) => !before.has(id))
  })
  const removed = computed(() => {
    const next = new Set(apiIDs.value)
    return initial.value.filter((id) => !next.has(id))
  })
  const grantsDirty = computed(
    () =>
      !!apiIDs.value &&
      (grantScopes.value.length > 0 || added.value.length > 0 || removed.value.length > 0),
  )

  function changeGrantScope(kind: GrantScope['kind'], id: string, label: string, include: boolean) {
    grantScopes.value = [
      ...grantScopes.value.filter((scope) => scope.id !== id),
      { kind, id, label, include },
    ]
  }

  function removeGrantScope(id: string) {
    grantScopes.value = grantScopes.value.filter((scope) => scope.id !== id)
  }

  function rememberLabels(rows: APIChoice[]) {
    labels.value = new Map([...labels.value, ...rows.map((row) => [row.id, row] as const)])
  }

  function returnToSelection() {
    grantPreview.value = undefined
  }

  function start(ids: string[]) {
    initial.value = [...new Set(ids)]
    apiIDs.value = [...initial.value]
  }

  watch(
    apiIDs,
    (ids) => {
      if (!ids) {
        labels.value = new Map()
        grantScopes.value = []
      }
      returnToSelection()
    },
    { flush: 'sync' },
  )
  watch(grantScopes, returnToSelection, { flush: 'sync' })
  watch(grantPreview, (preview, _, onCleanup) => {
    previewExpired.value = false
    if (!preview) return
    const remaining = Date.parse(preview.expires_at) - Date.now()
    const timeout = window.setTimeout(() => (previewExpired.value = true), Math.max(0, remaining))
    onCleanup(() => window.clearTimeout(timeout))
  })

  function selector(include: boolean) {
    const scopes = grantScopes.value.filter((scope) => scope.include === include)
    const ids = include ? added.value : removed.value
    if (!ids.length && !scopes.length) return
    return {
      api_ids: ids,
      product_ids: scopes.filter(({ kind }) => kind === 'product').map(({ id }) => id),
      group_ids: scopes.filter(({ kind }) => kind === 'group').map(({ id }) => id),
      exclude_api_ids: scopes.length ? (include ? removed.value : added.value) : undefined,
    }
  }

  async function review() {
    const preview = await admin.send<GrantPreview>(path + '/preview', 'POST', {
      add: selector(true),
      remove: selector(false),
    })
    grantPreview.value = preview
    try {
      const lookup = await loadAPIChoiceLabels([...preview.added, ...preview.removed], loadChoices)
      if (grantPreview.value === preview) rememberLabels([...lookup.values()])
    } catch {
      // The reviewed IDs remain available when their display labels cannot be resolved.
    }
  }

  function canCommit() {
    const preview = grantPreview.value
    if (!preview) return false
    previewExpired.value = Date.parse(preview.expires_at) <= Date.now()
    return !previewExpired.value
  }

  async function commit() {
    const preview = grantPreview.value
    if (!preview) return
    await admin.send(path, 'PUT', { revision: preview.revision })
    apiIDs.value = undefined
  }

  return {
    apiIDs,
    grantScopes,
    labels,
    grantPreview,
    previewExpired,
    grantsDirty,
    removed,
    start,
    changeGrantScope,
    removeGrantScope,
    rememberLabels,
    returnToSelection,
    review,
    canCommit,
    commit,
  }
}
