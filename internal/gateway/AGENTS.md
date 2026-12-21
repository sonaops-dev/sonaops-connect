# Gateway runtime

- Share admission, governance, outbound request construction, and execution classification across JSON, SSE, and Raw. Keep format handlers responsible for their protocol semantics. Inject service credentials at the Gateway and let the service enforce business object ownership against trusted caller identity.
- Acquire continuous transfer leases before probing a required Raw body of unknown length. Probe at most one byte and count it once. Keep read, write, idle, and total limits effective during streaming. Honor cancellation, live revocation, token expiry, and dependency failures.
- Negotiate the full `Accept` header against approved media before calling the service, then validate the actual returned media. Count upload and download bytes against the shared budget. Confirm the upload and check known download lengths before committing success.
- Keep finite SSE streams and long-lived subscriptions distinct. Validate and project each event. Use the declared error event or terminate after output begins. End a failed Raw transfer without appending an error envelope.
- Treat HTTP status, public diagnostic code, typed termination reason, and service health as distinct. Finalize audit, metrics, and the three-state circuit observation after delivery. Count actual bytes at the response writer. Public business codes must never drive internal classification.
- Preserve `OUTCOME_UNKNOWN` when an unsafe request may have been sent and its effect is unconfirmed. Use declared recovery identifiers. Never automatically replay a possibly sent write, an opaque upload, or an output stream that has started.
- Keep task templates optional. Validate that each task family shares one stable service ID and check visible task identity against the public path. Services own task persistence, deduplication, file storage, and result ownership.

Verify transport changes with focused Go regressions and the applicable HTTP and TLS acceptance scenarios. [Runtime consistency](../../docs/reference/gateway-runtime.md) / [Raw bodies](../../docs/reference/api-contracts.md#forms-and-files) / [Async tasks](../../docs/reference/api-contracts.md#asynchronous-tasks)
