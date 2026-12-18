import { computed, inject, provide, reactive, watch, type InjectionKey } from 'vue'

// Incomplete text cannot go into a numeric API payload. Keep its presence
// visible to the enclosing draft and any nested limit preview.
const invalidLimits: InjectionKey<Set<symbol>> = Symbol('invalidLimits')

export function trackInvalidLimit(invalid: () => boolean) {
  const fields = inject(invalidLimits, null)
  if (!fields) return
  const id = Symbol()
  watch(
    invalid,
    (active, _, cleanup) => {
      if (!active) return
      fields.add(id)
      cleanup(() => fields.delete(id))
    },
    { immediate: true },
  )
}

export function provideLimitValidation() {
  const fields = reactive(new Set<symbol>())
  const invalid = computed(() => fields.size > 0)
  trackInvalidLimit(() => invalid.value)
  provide(invalidLimits, fields)
  return invalid
}
