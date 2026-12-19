import { computed, ref, watch, type Ref } from 'vue'
import type { EffectiveGovernance, ReviewablePlan } from '../../../shared/src/api'
import { confirmDiscard } from '../../../shared/src/decision'
import { t } from '../../../shared/src/locale'
import type { LoadStatus } from '../../../shared/src/pageData'
import { useConsoleAccess } from '../access'

type RouteChange = {
  id: string
  name: string
  method: string
  path: string
  fields?: string[]
  warnings?: string[]
  exposed_fields?: string[]
  affected_applications?: number
}

export type ApiReleasePlan = ReviewablePlan & {
  id: string
  revision: string
  active_version: number
  effective_governance: Record<string, EffectiveGovernance>
  added: RouteChange[]
  changed: RouteChange[]
  removed: RouteChange[]
  validation_error?: string
  expires_at: string
}

type MockAccess = { url: string; token: string; method: string; expires_at: string }

export function useApiReleaseReview(
  status: Readonly<Ref<LoadStatus>>,
  saving: Readonly<Ref<boolean>>,
  blockedReason: () => string,
) {
  const access = useConsoleAccess()
  const plan = ref<ApiReleasePlan>()
  const planIds = ref<string[]>([])
  const reviewRevision = ref<string>()
  const releaseNote = ref('')
  const reviewPanel = ref<{
    canReview: boolean
    review: () => void
    hasWork: () => boolean
    isBusy: () => boolean
    getMock: () => MockAccess | undefined
    clearMock: () => void
  }>()
  const recoveryMock = ref<MockAccess>()
  const expired = ref(false)

  const changes = computed(() => {
    const current = plan.value
    if (!current) return []
    return (['added', 'changed', 'removed'] as const).flatMap((kind) =>
      current[kind].map((row) => ({ ...row, kind })),
    )
  })
  const noteTooLong = computed(() => new TextEncoder().encode(releaseNote.value).byteLength > 500)
  const reviewHint = computed(() => {
    if (expired.value) return t('versions.expired')
    const reason = blockedReason()
    if (reason) return reason
    if (plan.value?.validation_error) return plan.value.validation_error
    if (!access.can('releases:review')) return t('versions.reviewRestricted')
    if (reviewRevision.value)
      return access.can('releases:publish')
        ? t('apiTesting.ready')
        : t('versions.publishRestricted')
    if (plan.value?.candidates.length && !access.can('apis:simulate'))
      return t('apiTesting.noCandidatePermission')
    if (plan.value?.candidates.length && !reviewPanel.value?.canReview)
      return t('apiTesting.needSuccess')
    return t('apiTesting.verifyImpact')
  })

  watch(plan, (value, _, onCleanup) => {
    expired.value = false
    if (!value) return
    const timer = window.setTimeout(
      () => (expired.value = true),
      Math.max(0, Date.parse(value.expires_at) - Date.now()),
    )
    onCleanup(() => window.clearTimeout(timer))
  })
  watch(
    status,
    (value) => {
      if (value === 'unauthenticated' || value === 'forbidden')
        recoveryMock.value = reviewPanel.value?.getMock()
      else if (value === 'ready') recoveryMock.value = undefined
    },
    { flush: 'sync' },
  )

  function showPlan(candidate: ApiReleasePlan) {
    reviewRevision.value = undefined
    releaseNote.value = ''
    plan.value = candidate
  }
  function resetPlan() {
    plan.value = undefined
    planIds.value = []
    releaseNote.value = ''
    reviewRevision.value = undefined
  }
  async function canClosePlan() {
    if (saving.value || reviewPanel.value?.isBusy()) return false
    return (
      (!reviewPanel.value?.hasWork() && !releaseNote.value.trim()) ||
      (await confirmDiscard(t('versions.discardReview')))
    )
  }
  function closeRecoveryMock() {
    reviewPanel.value?.clearMock()
    recoveryMock.value = undefined
  }

  return {
    plan,
    planIds,
    changes,
    releaseNote,
    noteTooLong,
    expired,
    reviewPanel,
    reviewRevision,
    reviewHint,
    recoveryMock,
    showPlan,
    resetPlan,
    canClosePlan,
    closeRecoveryMock,
  }
}
