# Configure, review and publish APIs

**English** · [简体中文](../zh-CN/guides/api-publishing.md)

## Build the draft

1. Choose a group under the product and an [applied service](service-integration.md) owned by or shared with that product. Start from a blank draft, OpenAPI or a sanitized sample. Review imported candidates before saving.
2. Define the public method, literal and variable path segments under `/api/`, required parameters, media and response format. Specify the service method and path independently. Review stale bindings after editing path variables.
3. Bind path, query, business headers and body explicitly. Review matching suggestions. Reuse a published Schema revision and validate bounded CEL expressions. Explicitly project allowed fields for each result. Check [protocol limits](../reference/api-contracts.md).
4. Compare the public and service messages in preview. A preview uses supplied samples. A live test can affect the real service. Use isolated targets for writes.

## Build release evidence

Select the drafts for a change set. Inspect additions, removals, policy sources, service dependencies, field exposure and authorization impact. Unselected drafts stay out. For each changed candidate supply input, a service fixture, the expected forwarded request and the expected public result.

Give reusable cases stable keys. Include a success and boundary cases such as missing parameters, forbidden output fields or wrong media. Run the cases against this candidate. At least one success case must pass and the latest run for each key must have no failures. Live connectivity alone cannot establish these assertions.

## Review and release

Obtain the review token and submit the reviewed revision. If the base release, content or dependencies changed, rebuild the preview and refresh evidence. Check the target generation, loaded digest and heartbeat for every instance. `submitted` records the submission, `deploying` means rollout is underway, `partially_failed` requires investigation and `effective` confirms all targets agree.

Grant the published API to a developer and have them select it for an application. Product and group selections expand to explicit IDs at grant time. Later additions require new grants. Compare outcomes and latencies before and after rollout. Check [deployment recovery](../operations/deployment.md) for lagging instances.

## Migrate or roll back

Publish breaking changes as distinct operations. Check old and new grants, recent successful outcomes and low-frequency callers before retirement. Missing logs can reflect retention, async writes or open streams. Transfer reviewed definitions between environments with a [Bundle](../reference/management-api.md).

To roll back API contracts and mappings, choose **Restore API contracts** on **Releases & rollout**. Preview the historical revision against current services and platform policy. Resolve incompatibilities, retest, review and republish. Live grants, activation and credentials keep their current values.
