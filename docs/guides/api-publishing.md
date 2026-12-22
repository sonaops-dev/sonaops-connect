# Configure, review and publish APIs

**English** · [简体中文](../zh-CN/guides/api-publishing.md)

## Build the draft

1. Choose a group under the product and an [applied service](service-integration.md) owned by or shared with that product. Start from a blank draft, OpenAPI or a sanitized sample. Review imported candidates before saving.
2. Define the public method, business path, required parameters, media and response format. Enter the business path, such as `demo/inventory/{id}`. The console shows the system prefix and the full address. Specify the service method and path independently. Review stale bindings after editing path variables.
3. Bind path, query, business headers and body explicitly. Review matching suggestions. Reuse a published Schema revision and validate bounded CEL expressions. Explicitly project allowed fields for each result. Check [protocol limits](../reference/api-contracts.md).
4. Compare the public and service messages in preview. A preview uses supplied samples. A live test can affect the real service. Use isolated targets for writes.

## Build release evidence

In **Test & release**, preview the drafts against the active public contracts. The first release assigns `v1`. Compatible changes stay on the same version. When a change breaks compatibility or the comparison cannot establish compatibility, the preview proposes the next version with its own API ID and public route. Every version has a distinct address in the form `/api/v{major}/{business-path}`. The service assigns the major number and validates the complete route. Expand a business API in the directory to manage its versions. A new task version includes the related published task operations. Only selected working drafts are used.

Inspect the version decisions, public paths, contract differences, service dependencies, field exposure and authorization impact. For each changed candidate supply input, a service fixture, the expected forwarded request and the expected public result.

Give reusable cases stable keys. Include a success and boundary cases such as missing parameters, forbidden output fields or wrong media. Run the cases against this candidate. At least one success case must pass and the latest run for each key must have no failures. Live connectivity alone cannot establish these assertions.

## Review and release

Obtain the review token and submit the reviewed revision. If the base release, content or dependencies changed, rebuild the preview and refresh evidence. Check the target generation, loaded digest and heartbeat for every instance. `submitted` records the submission, `deploying` means rollout is underway, `partially_failed` requires investigation and `effective` confirms all targets agree.

Grant the published API to a developer and have them select it for an application. Product and group selections expand to explicit IDs at grant time. Later additions require new grants. Compare outcomes and latencies before and after rollout. Check [deployment recovery](../operations/deployment.md) for lagging instances.

## Manage lifecycle and restore contracts

Use **Lifecycle** in the API details to enable, disable, deprecate or retire a published version. A successor receives its own grants. Existing applications keep their old URLs and authorization until they migrate or an administrator disables or retires the old version.

Deprecation stops new grants and shows the planned sunset date, migration guide and an authorized replacement in the developer portal. The date is informational. Check grants, recent successful outcomes and low-frequency callers before retiring. Missing logs can reflect retention, async writes or open streams. Remove remaining grants and record the migration evidence, then confirm retirement to end access.

To restore API contracts and mappings, choose **Restore API contracts** on **Releases & rollout**. Preview the historical revision against current services and platform policy. Resolve incompatibilities, retest, review and republish. Later API versions remain published and the current lifecycle, grants, activation and credentials continue to apply.
