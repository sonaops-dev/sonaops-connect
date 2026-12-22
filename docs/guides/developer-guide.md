# Developer guide

**English** · [简体中文](../zh-CN/guides/developer-guide.md)

## Get access

1. Sign in to the portal with the temporary password within 24 hours. Set a new password of at least eight characters. Ask the administrator to reset an expired invitation.
2. Check API documentation for the authorized product and group. Export OpenAPI for your account or filter by `product_id` and `group_id`. Ask the provider about missing routes.
3. Create an application, choose its APIs and optionally restrict source addresses by CIDR. Preserve unavailable selections until you confirm whether they should be removed.
4. Generate a credential. Store the credential ID, AppKey (application ID) and one-time AppSecret in a backend secret store. Browser and mobile clients should call your backend.

## Exchange credentials and call the API

Use Bash, curl and Python 3. The example targets the [local inventory API](getting-started.md). For other environments replace the origin with the provider’s HTTPS API origin and use your published path. Enter AppSecret at curl’s password prompt.

```bash
API_BASE=http://127.0.0.1:28414
read -r -p 'AppKey: ' APP_KEY
TOKEN=$(
  curl -fsS --user "$APP_KEY" --data 'grant_type=client_credentials' "$API_BASE/oauth/token" |
    python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])'
)
if test -n "$TOKEN"; then
  curl -i -H "Authorization: Bearer $TOKEN" "$API_BASE/api/v1/stock"
fi
unset TOKEN APP_KEY
```

Use HTTP Basic at the token endpoint. Omit `scope`, `client_id` and `client_secret` from the form. Cache tokens per credential, coordinate concurrent refreshes and renew before `expires_in` elapses. Portal sessions and ID tokens are for sign-in.

## Diagnose failures

- **401** — Check token expiry, environment and credential status. **403** — Check the developer grant, application scope and source IP. Issuing a token does not grant API access.
- **429** — Respect limits and back off. For interrupted writes or streams check [delivery outcomes](../reference/gateway-runtime.md) before retrying. Share the request ID and timestamp with support. Remove credentials and payloads.
- The portal debugger sends real requests. Select the right application and environment before sending. Changing application clears the token. Closing the browser may leave upstream work running.

## Rotate and revoke

Issue a replacement, deploy it to callers, verify fresh tokens and traffic, then revoke the old credential. If issuance was interrupted, reload the list and revoke any unaccounted credential before issuing another. A lost secret cannot be displayed again. Recheck an uncertain revocation before retrying. Portal sign-out is separate from application access.
