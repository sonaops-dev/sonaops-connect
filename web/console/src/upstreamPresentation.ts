import { t } from '../../shared/src/locale'
import type { BackendAuthType, UpstreamConfig } from './consoleAPI'

export function upstreamAddress({ scheme, host, port }: UpstreamConfig) {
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
