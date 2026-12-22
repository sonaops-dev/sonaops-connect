# Management REST and MCP

**English** · [简体中文](../zh-CN/reference/management-api.md)

## Enable access

Set `MANAGEMENT_ORIGIN` and `MANAGEMENT_PORT` together. Use a dedicated HTTPS host and preserve Host at the proxy. Read the running instance’s OpenAPI 3.1 document at `/v1/openapi.json`. REST uses `/v1` and MCP uses Streamable HTTP at `/mcp`. The console uses session-authenticated `/manage/admin` routes.

Create a management application for the chosen transport in the console. Separate clients by task and environment. Save the one-time secret in a backend secret store. Use the client ID below and supply the secret at the prompt. The sample requests REST read access.

```sh
SONAOPS_MANAGEMENT_ORIGIN=https://management.example.invalid
curl --fail-with-body --silent --show-error \
  --user "$SONAOPS_CLIENT_ID" \
  --data-urlencode grant_type=client_credentials \
  --data-urlencode "resource=$SONAOPS_MANAGEMENT_ORIGIN/v1" \
  --data-urlencode 'scope=apis:read' \
  "$SONAOPS_MANAGEMENT_ORIGIN/oauth/management/token"
```

Protect the response. Use its access token as Bearer for the requested resource only. Up to two active credentials allow overlap. Disable the client or revoke a credential to block its tokens. For an external identity provider configure the issuer, JWKS URL, allowed client IDs and scopes in [the environment template](../../.env.example).

## Permissions and resources

Each operation checks both scope and resource access. Creating an API requires the target group and service. Read existing resource permissions before replacing them with `PUT /manage/admin/resource-permissions`. Preserve unrelated grants. Only give automation the actions it needs. Keep review and production release under designated operators.

- `PUT /v1/services/{id}` and `save_service_configuration` use the same configuration. Send the current `edit_generation` and a `nodes` array even for one node. `GET /v1/services/{id}/auth-profiles` returns metadata only. Credential changes require `credentials:rotate`.
- `POST /v1/developers/{id}/api-choices` lists grant choices. `POST /v1/applications/{id}/api-choices` limits diagnostics to application and developer access. Check publication, active status, source rules and credential state separately.
- `GET /v1/logs` accepts `application`, `api` (including path), exact `application_id`, `api_id`, `request_id`, HTTP `status` and RFC 3339 `from` inclusive and `to` exclusive. Inspect [execution outcomes](gateway-runtime.md) separately from HTTP status.

## Update a node pool

Replace `edit_generation` with the current draft generation and submit this body to `PUT /v1/services/{id}`. The sample uses two primary nodes and one backup for a service requiring no credentials. For writes, all nodes must share business idempotency state.

```json
{
  "edit_generation": 1,
  "name": "Orders",
  "description": "Order lookup",
  "scheme": "https",
  "nodes": [
    {"host": "orders-a.example.org", "port": 443, "weight": 2, "role": "primary"},
    {"host": "orders-b.example.org", "port": 443, "weight": 1, "role": "primary"},
    {"host": "orders-c.example.org", "port": 8443, "weight": 1, "role": "backup"}
  ],
  "balance": "weighted_round_robin",
  "health_path": "/ready",
  "health_interval_ms": 10000,
  "health_timeout_ms": 2000,
  "unhealthy_threshold": 3,
  "healthy_threshold": 2,
  "authentication": {"type": "none"},
  "caller_identity": {"type": "none"},
  "allow_cidrs": [],
  "breaker_failures": 0,
  "breaker_cooldown_ms": 0
}
```

Use unique host and port pairs and at least one primary. Weights range from 1 to 100. For mixed request durations, `least_connections` compares active requests per unit of weight. Set the probe interval to 1,000–300,000 ms and timeout to 100–10,000 ms within the interval. Both consecutive thresholds range from 1 to 100. Probe enabled nodes with `POST /v1/services/{id}/test`. Compare per-instance `loaded_addresses` using `GET /v1/services/{id}/deployment`. This list includes disabled nodes.

## API versions and lifecycle

`POST /v1/apis` and `PUT /v1/apis/{id}` take a bare business path in `path`, such as `demo/inventory/{id}`. MCP draft tools use the same write format. For a given method, a path that overlaps another API's saved draft or active release returns 409. This includes a literal segment that matches a parameter segment. Read responses and release candidates show the full published address. `GET /v1/apis` paginates by `family_id` and includes the visible versions of each matching family.

`GET /v1/apis/{id}/copy-preview` requires `apis:read`. It returns the exact published revision of the selected version or the saved draft revision, plus a sanitized draft template. To save the copy, submit the edited template with a name and bare business path to `POST /v1/apis`. Set `copy_source` to the preview's `api_id`, `kind` and `revision`. The service rechecks source access, destination write grants, dependencies and route overlap. A stale source or conflicting route returns 409. The new draft receives its own ID and starts at `v1`. See [Copy an API](../guides/api-publishing.md#copy-an-api).

`POST /v1/publish/plan` (`plan_api_publication`) takes `api_ids` and returns `api_versions`. A successor candidate includes the previous version's `source_api_id`. Test the new candidate ID, then review and publish the change set. Omit `consumer_version` from draft write forms.

`GET /v1/apis/{id}/lifecycle` (`get_api_lifecycle`) requires `apis:read` and returns the published state and visible replacements. `PATCH /v1/apis/{id}/lifecycle` (`change_api_lifecycle`) requires `apis:status`. Deprecation takes `state: "deprecated"`, `sunset_at`, `migration_guide` and optional `replacement_api_id`. Retirement takes `state: "retired"` and `drain_evidence`. See [publishing and lifecycle](../guides/api-publishing.md).

## Promote a Bundle

Export selected APIs from an authorized release as `.sonaops.json` with `bundles:export`. Exclude secrets, environment addresses and test records. Bind local services at the destination. The Bundle carries the operation family and version. The destination administrator manages deprecation, retirement and activation. All paths below use POST relative to `/v1`.

| REST | MCP | Scope |
| --- | --- | --- |
| `/bundles/plan` | `plan_bundle_import` | `bundles:import` |
| `/change-sets/{id}/test` | `test_change_set_candidate` | `apis:simulate` |
| `/change-sets/{id}/review` | `review_change_set` | `releases:review` |
| `/change-sets/{id}/publish` | `publish_change_set` | `releases:publish` |

1. Send `bundle` and optional `service_bindings`. For 400 fix structure and references, for 403 check rights. A 422 `BUNDLE_UNRESOLVED` returns diagnostics without creating a change set. Resolve product sharing, service compatibility and exact Schema dependencies. If `truncated`, fix displayed items and repeat.
2. On 201 inspect `changed_fields`, `overwritten_draft_fields` and Schema actions `create`, `publish`, `reuse`. Test changed candidates with `api_id`, `case_key` and `source`. Use `GET /v1/change-sets/{id}` to inspect evidence. A reviewed sample mock uses `POST /v1/change-sets/{id}/mock` and one to eight matching samples.
3. Review the current digest and tests. Publish with `{"revision":"<reviewed revision>","note":"<reason>"}`. Replan on 409. Verify [rollout](../guides/api-publishing.md). Find previous imports with `GET /v1/change-sets?kind=bundle&page=1&page_size=10` (maximum 100 per page).
