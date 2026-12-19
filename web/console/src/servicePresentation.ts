import { t } from '../../shared/src/locale'
import type { ServiceAuthType, ServiceConfig, ServiceNode } from './consoleAPI'

export function serviceAddress({ scheme, nodes }: ServiceConfig) {
  return nodes.map((node) => nodeAddress(scheme, node)).join(', ')
}
export function newNode(scheme: ServiceConfig['scheme']): ServiceNode {
  return { host: '', port: scheme === 'https' ? 443 : 80, weight: 1, role: 'primary' }
}
export function nodeAddress(scheme: ServiceConfig['scheme'], { host, port }: ServiceNode) {
  const hostname = host.includes(':') ? '[' + host + ']' : host
  const defaultPort = scheme === 'https' ? 443 : 80
  return scheme + '://' + hostname + (port === defaultPort ? '' : ':' + port)
}

export function serviceAuthOptions(): { value: ServiceAuthType; label: string }[] {
  return [
    { value: 'signed_identity', label: t('serviceAuth.signedIdentity') },
    { value: 'none', label: t('serviceAuth.noAuthentication') },
    { value: 'basic', label: 'HTTP Basic' },
    { value: 'bearer', label: 'Bearer Token' },
    { value: 'api_key', label: 'API Key' },
    { value: 'oauth2_client_credentials', label: t('serviceAuth.oauthClientCredentials') },
  ]
}

export function callerIdentityOptions() {
  return [
    { value: 'signed_jwt', label: t('serviceAuth.sendSignedJwt') },
    { value: 'none', label: t('serviceAuth.noCallerIdentity') },
  ]
}
