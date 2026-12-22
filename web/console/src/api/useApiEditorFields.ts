import { nextTick, ref, watch, type Ref } from 'vue'
import { t } from '../../../shared/src/locale'
import type { APIRoute } from '../../../shared/src/api'

export function useApiEditorFields(
  route: Readonly<Ref<APIRoute | undefined>>,
  activeSection: Ref<string>,
  invalidQuantity: Ref<boolean>,
  copyingWithOmissions?: Readonly<Ref<boolean>>,
) {
  const editorForm = ref<HTMLFormElement>()
  watch(
    editorForm,
    (form, _, cleanup) => {
      const body = form?.closest<HTMLElement>('.page-view__body')
      const nav = form?.querySelector('nav')
      if (!body || !nav || !form) return
      function measure() {
        if (!body || !nav || !form) return
        const box = body.getBoundingClientRect()
        form.style.setProperty('--panel-top', box.top + nav.getBoundingClientRect().height + 'px')
        form.style.setProperty('--panel-right', Math.max(0, innerWidth - box.right) + 'px')
      }
      const observer = new ResizeObserver(measure)
      observer.observe(body)
      observer.observe(nav)
      window.addEventListener('resize', measure)
      cleanup(() => {
        observer.disconnect()
        window.removeEventListener('resize', measure)
      })
    },
    { flush: 'post' },
  )
  const invalidFields = ref<{ label: string; field: HTMLElement; section: string }[]>([])

  async function focusField(error: (typeof invalidFields.value)[number]) {
    activeSection.value = error.section
    await nextTick()
    if (!editorForm.value?.contains(error.field)) return
    error.field.dispatchEvent(new Event('reveal-field', { bubbles: true }))
    await nextTick()
    if (!editorForm.value?.contains(error.field)) return
    for (
      let details = error.field.closest('details');
      details;
      details = details.parentElement?.closest('details') ?? null
    ) {
      details.open = true
    }
    const target =
      error.field.querySelector<HTMLElement>('input:not([disabled]),textarea,[tabindex]') ??
      error.field
    target.focus({ preventScroll: true })
    error.field.scrollIntoView({ block: 'center' })
  }

  function validateEditor(draft: APIRoute, moveFocus = true) {
    const form = editorForm.value
    if (!form) return true
    const fields: typeof invalidFields.value = []
    for (const field of form.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
      'input:invalid, textarea:invalid',
    )) {
      const section = field.closest('[id^="api-"]:is(section, #api-response)')?.id
      if (!section || field.closest('.arco-modal')) continue
      if (copyingWithOmissions?.value && field.closest('#api-outcomes, .error-rule')) continue
      const label =
        field.getAttribute('aria-label') ??
        field.labels?.[0]?.textContent?.trim() ??
        t('forms.enterText')
      fields.push({
        label,
        field,
        section:
          section === 'api-outcomes'
            ? 'api-response'
            : section === 'api-bindings'
              ? 'api-request'
              : section,
      })
    }
    for (const [empty, label] of [
      [!draft.group_id, t('routeForm.apiGroup')],
      [!draft.service_id, t('routeForm.service')],
    ] as const) {
      if (!empty) continue
      const field = [...form.querySelectorAll<HTMLElement>('[aria-label]')].find(
        (item) => item.getAttribute('aria-label') === label,
      )
      if (field)
        fields.push({
          label,
          field,
          section: 'api-base',
        })
    }
    invalidFields.value = fields
    if (fields.length && moveFocus) void focusField(fields[0])
    return !fields.length
  }

  watch(
    [route, invalidQuantity],
    async ([draft]) => {
      if (!draft || !invalidFields.value.length) return
      await nextTick()
      if (route.value === draft && invalidFields.value.length) validateEditor(draft, false)
    },
    { deep: true, flush: 'post' },
  )

  return { editorForm, invalidFields, focusField, validateEditor }
}
