# Connect an upstream service

**English** · [简体中文](../zh-CN/guides/service-integration.md)

Collect the service origin, allowed destinations, methods, sample successes and errors, fields safe to expose, timeout and retry limits, and an owner for credential changes. Agree on who may access each business object.

## Register and probe

1. Choose the owning product. Explicitly share the service with any other product that needs it. A share allows a binding. It grants no management or application rights.
2. Add 1–32 nodes for the same business service. Use lowercase DNS names or canonical IPs, ports, primary and backup roles. Nodes share protocol, credentials, caller identity, destination restrictions and health path. Add CIDRs to narrow egress. Verify DNS and firewall access from Gateway.
3. Set `governance.timeout_ms` as the service ceiling. The API can override the platform default within this bound. Select authentication and caller identity separately. Test all nodes. The default probe uses HEAD on `/`. A configured health path must return 2xx.
4. Apply the revision. Verify each instance’s loaded configuration and node availability before [publishing routes](api-publishing.md). A connection test only describes the moment it ran.

## Authentication

| `authentication.type` | Service receives |
| --- | --- |
| `none` | No HTTP credential |
| `signed_identity` | Short-lived Bearer JWT, requires `signed_jwt` |
| `basic` | HTTP Basic over HTTPS |
| `bearer` | Fixed Bearer token over HTTPS |
| `api_key` | Configured header over HTTPS |
| `oauth2_client_credentials` | Bearer from an HTTPS token endpoint with scoped credentials, allowed networks and `client_secret_basic` or `client_secret_post` |

Use `client_tls` with a `client_certificate` profile for mutual TLS. Supply the chain, private key and optional trusted CA. Gateway verifies the server chain and hostname. It injects credentials outside public mappings and CEL.

## Verify caller identity

With `caller_identity.type=signed_jwt`, read the JWT from `Authorization` for `signed_identity`, otherwise from `X-Sonaops-Identity`. Securely deliver the one-time signing key to the service owner. For `none`, no signed caller claims are available.

- Use a maintained JWT library. Resolve `kid` to the 32-byte key decoded from unpadded Base64URL. Pin HS256 and `typ=sonaops-service+jwt`. Verify the signature, `iss=sonaops-gateway` and the stable service identifier in `aud`.
- Check `iat`, `exp` (30-second lifetime) and `request_id` against `X-Request-ID`. Keep clocks synchronized. Reject invalid identities. Authorize objects against `sub` (application), `developer_id` and `api_id`. Each forwarding attempt has its own `jti`. Use a stable business key for deduplication.

## Change or retire

Stage new credential material, verify the target accepts it, activate and confirm live traffic before revoking the old version. Review dependent APIs across all products. Run stored regression cases and inspect untested routes separately. Replace bindings and verify rollout before disabling a shared service.
