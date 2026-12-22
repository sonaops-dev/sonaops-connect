import { computed, ref, type Ref } from 'vue'
import type { APIRoute, Projection, RequestSpec, Schema } from '../../../shared/src/api'
import { newRoute } from './routeTemplates'
import { businessPath, firstPublicRoutePrefix } from './publicRoutePath'

export type ApiImportReview = {
  warnings: string[]
  response?: { schema: Schema; mapping: Projection }
  request?: { request: RequestSpec; bindings: APIRoute['bindings'] }
}

type ImportReview = ApiImportReview & { save: (route: APIRoute) => void }

function editableRoute(row: APIRoute): APIRoute {
  const {
    id: _id,
    enabled: _enabled,
    published: _published,
    publication_status: _status,
    validation_error: _validation,
    test_evidence: _evidence,
    product: _product,
    product_id: _productID,
    published_product_id: _publishedProductID,
    published_product: _publishedProduct,
    published_group_id: _publishedGroupID,
    published_group: _publishedGroup,
    group: _group,
    group_key: _groupKey,
    service: _service,
    consumer_version: _consumerVersion,
    ...definition
  } = row
  const draft: APIRoute = JSON.parse(JSON.stringify(definition))
  draft.bindings ??= []
  draft.outcome.errors ??= []
  return draft
}

export function useApiDraft(invalidQuantity: Ref<boolean>) {
  const active = ref<{ id: string; route: APIRoute; initial: string; review?: ImportReview }>()
  const route = computed(() => active.value?.route)
  const id = computed(() => active.value?.id ?? '')
  const review = computed(() => active.value?.review)
  const dirty = computed(
    () =>
      !!active.value &&
      (invalidQuantity.value || JSON.stringify(active.value.route) !== active.value.initial),
  )
  function start(input: { id: string; row?: APIRoute; group?: string }) {
    const draft = input.row ? editableRoute(input.row) : newRoute()
    if (!input.id && input.row) {
      draft.path = firstPublicRoutePrefix + businessPath(draft.path)
      if (draft.task) {
        const previousBase = draft.task.base_path
        draft.task.base_path = firstPublicRoutePrefix + businessPath(previousBase)
        draft.task.version = 'v1'
        const recovery = draft.call_policy?.idempotency
        if (recovery?.result_path?.startsWith(previousBase + '/')) {
          recovery.result_path =
            draft.task.base_path + recovery.result_path.slice(previousBase.length)
        }
      }
    }
    if (!input.row && input.group) draft.group_id = input.group
    active.value = { id: input.id, route: draft, initial: JSON.stringify(draft) }
    return active.value.route
  }

  function close() {
    active.value = undefined
  }

  function requireSave() {
    if (active.value) active.value.initial = ''
  }

  function importReview(save: ImportReview['save'], warnings: string[], firstReview: boolean) {
    const editor = active.value
    if (!editor) return
    const { route: draft } = editor
    const imported: ImportReview = { warnings, save }
    if (firstReview && draft.request_mode === 'transform' && !draft.public_request.raw) {
      imported.request = { request: draft.public_request, bindings: draft.bindings }
      draft.public_request = { format: 'none' }
      draft.bindings = []
    }
    const response = draft.public_response
    if (firstReview && response.format === 'json' && response.schema && response.mapping) {
      imported.response = { schema: response.schema, mapping: response.mapping }
      draft.public_response = { mode: 'single', format: 'json', status: response.status }
    }
    editor.review = imported
    editor.initial = JSON.stringify(draft)
  }

  function saveImportReview() {
    const editor = active.value
    if (!editor?.review) return false
    editor.review.save(editor.route)
    close()
    return true
  }

  return { route, id, review, dirty, start, close, requireSave, importReview, saveImportReview }
}
