# API contracts

**English** · [简体中文](../zh-CN/reference/api-contracts.md)

Public business endpoints use `/api/v{major}/{business-path}`. The major number is a positive integer, starting at `1`. Clients call the exact published URL, including the version. Inbound webhook endpoints use their separate `/api/webhooks/` namespace.

## HTTP and JSON

Use the authorized OpenAPI export for the public method, path, accepted media, required parameters, status and response shape. A service schema can contain private fields. Only explicitly projected fields reach the consumer. Bind each path variable, query value, header and body field to an approved source. Gateway owns authentication headers.

Importing an OpenAPI definition creates candidates. Each candidate keeps the source method and service path. Review the proposed `v1` public business path independently. For example, `/api/orders` and `/v2/orders` can both propose `/api/v1/orders`. Give their drafts distinct public paths before importing both. Inspect unsupported features, required fields and enum changes before review. A published Schema revision stays fixed until referenced explicitly by a new revision. Test public error codes and missing optional values separately.

## Forms and files

Choose `none`, `json` or `raw` input independently of output. For multipart, form, XML or binary input declare Raw on both public and service sides. The complete body crosses the boundary, including multipart boundaries. Never mix field mapping or CEL with Raw on the same side. Review the entire payload for exposure.

Declare concrete media, size (up to 1 GiB), idle, total and write deadlines. Public input cannot exceed the service limit. Upload and download share the effective budget. Verify samples with canonical Base64 (up to 64 KiB), byte count, type and SHA-256. A download exposes approved successful media with a safe attachment name. Discard incomplete downloads.

## Streams

- **SSE** — Distinguish a finite operation with a terminal event from a subscription. OpenAPI 3.2 `itemSchema` represents `data` as a string containing JSON. For `service_cursor` use safe GET on both sides and signed identity. Persist the last processed ID and reconnect with one `Last-Event-ID`. Deduplicate events and handle expired cursors according to the operation.
- **NDJSON** — Parse `application/x-ndjson` incrementally as UTF-8 with LF or CRLF. Each line is a projected record. Accept EOF only when declared for safe finite reads. For writes or completeness guarantees require the terminal record. Errors require a declared record or the connection ends.
- **WebSocket** — Use GET, Bearer authentication and an allowed exact Origin when present. Verify HTTP 101 plus a sample in both directions. Each message is one UTF-8 JSON value with direction-specific validation, projection and limits. For portal debugging allow the HTTPS portal origin and proxy Upgrade to `/debug/websocket`. Wait for `ready` and echo its `channel` with messages. Public `/api/` clients send unwrapped JSON.

## Asynchronous tasks

Bind the entire family to one stable service with `signed_jwt`. The service checks developer and application ownership on every access and persists the task, idempotency record and result. Public task IDs must match the path. Example family under `/api/v1/exports` follows.

Task operations share one public major version. A new operation starts at `v1`, so a successor task family can advance existing operations together. Publication rejects adding a first-release operation directly to that successor.

| Request | Contract |
| --- | --- |
| `POST /api/v1/exports` | Submit with `Idempotency-Key`, return 202 after durable acceptance |
| `GET /api/v1/exports/{id}` | Read status and progress |
| `GET /api/v1/exports/requests/{key}/task` | Recover by original key when declared |
| `DELETE /api/v1/exports/{id}` | Optional idempotent cancellation |
| `GET /api/v1/exports/{id}/result` | JSON or Raw in resource mode |
| `GET /api/v1/exports/{id}/events` | Optional finite SSE with `progress` and `done` |

For file tasks send one `Content-Digest: sha-256=:BASE64:` over the actual HTTP body including multipart headers and boundaries. Preserve key and bytes for recovery. Check status before any resubmission.

## Webhooks and event delivery

**Inbound.** Register a dedicated literal `POST /api/webhooks/...` endpoint with a stable key and service. Send uncompressed JSON without query parameters. Require unique `webhook-id`, `webhook-timestamp` and `webhook-signature` headers. Keep keys distinct per endpoint and version. During rotation allow 0–3600 seconds of overlap. Revocation affects subsequent verifications.

**Outbound.** Publish a versioned event type, grant it to developers and separately authorize the source for `events:publish` on the type and recipient. The developer selects versions for an application endpoint in the portal. Save the one-time `whsec_` key. Verify the signed HTTPS challenge and return only `{"challenge":"<value>"}` with 200 within five seconds. Retry verification after installing the key. Enable the endpoint and submit authorized events through `POST /v1/events`.

**Receiver checks.** Check Unix timestamp freshness. Decode the Base64 secret after removing `whsec_`. Verify the Base64 HMAC-SHA256 of `id.timestamp.rawBody` against a `v1,` signature in constant time before parsing. Deduplicate by endpoint and message ID. Return 2xx for duplicates already processed. Keep test events out of business workflows.
