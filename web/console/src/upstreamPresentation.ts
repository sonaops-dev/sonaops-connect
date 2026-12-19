import { t } from '../../shared/src/locale'
import type { BackendAuthType, UpstreamConfig, UpstreamNode } from './consoleAPI'

export function upstreamAddress({ scheme, nodes }: UpstreamConfig) {
  return nodes.map((node) => nodeAddress(scheme, node)).join(', ')
}
export function newNode(scheme: UpstreamConfig['scheme']): UpstreamNode {
  return { host: '', port: scheme === 'https' ? 443 : 80, weight: 1, role: 'primary' }
}
export function nodeAddress(scheme: UpstreamConfig['scheme'], { host, port }: UpstreamNode) {
  const hostname = host.includes(':') ? '[' + host + ']' : host
  const defaultPort = scheme === 'https' ? 443 : 80
  return scheme + '://' + hostname + (port === defaultPort ? '' : ':' + port)
}

export function upstreamAuthOptions(): { value: BackendAuthType; label: string }[] {
  return [
    { value: 'signed_identity', label: t('backendAuth.signedIdentity') },
    { value: 'none', label: t('backendAuth.noAuthentication') },
    { value: 'basic', label: 'HTTP Basic' },
    { value: 'bearer', label: 'Bearer Token' },
    { value: 'api_key', label: 'API Key' },
    { value: 'oauth2_client_credentials', label: t('backendAuth.oauthClientCredentials') },
  ]
}

export function callerIdentityOptions() {
  return [
    { value: 'signed_jwt', label: t('backendAuth.sendSignedJwt') },
    { value: 'none', label: t('backendAuth.noCallerIdentity') },
  ]
}
