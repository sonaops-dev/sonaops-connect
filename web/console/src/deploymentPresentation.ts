import type { MessageKey } from '../../shared/src/locale'
import type { DeploymentStatus } from './consoleAPI'

export const deploymentLabels = {
  submitted: { text: 'deployment.submitted', status: 'normal' },
  deploying: { text: 'deployment.deploying', status: 'processing' },
  effective: { text: 'deployment.effective', status: 'success' },
  partially_failed: { text: 'deployment.partiallyFailed', status: 'danger' },
  offline: { text: 'deployment.offline', status: 'warning' },
  unavailable: { text: 'deployment.unavailable', status: 'danger' },
  superseded: { text: 'deployment.superseded', status: 'normal' },
} as const satisfies Record<
  DeploymentStatus,
  { text: MessageKey; status: 'normal' | 'processing' | 'success' | 'danger' | 'warning' }
>
