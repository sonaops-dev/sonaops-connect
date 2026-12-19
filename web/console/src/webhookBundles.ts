import { t } from '../../shared/src/locale'
import { admin } from './consoleAPI'

export async function downloadWebhookBundle(path: string, name: string) {
  const result = await admin.get(path + '/bundle')
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(result, null, 2) + '\n'], { type: 'application/json' }),
  )
  const link = document.createElement('a')
  link.href = url
  link.download = name + '.json'
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export async function readWebhookBundle(file: File, kind: 'EventType' | 'InboundEndpointBundle') {
  if (file.size > 4 * 1024 * 1024) throw new Error(t('apiBundles.selectABundleSmallerThan4Mib'))
  try {
    const bundle = JSON.parse(await file.text())
    if (bundle?.kind === kind && bundle.api_version === 'sonaops.io/v9')
      return bundle as Record<string, unknown>
  } catch {
    throw new Error(t('apiBundles.selectAValidSonaopsJsonBundle'))
  }
  throw new Error(t('apiBundles.selectAValidSonaopsJsonBundle'))
}
