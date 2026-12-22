# Gateway runtime

**English** · [简体中文](../zh-CN/reference/gateway-runtime.md)

## Admission and routing

Each request pins a validated release snapshot. Resolve the route and stable service ID, authenticate the token, check live developer and application access, then enforce source, rate, concurrency and transfer limits. Validate public parameters before constructing the service request. Check resolved destinations at connection time, dial the verified IP, preserve TLS hostname validation and reject redirects.

Choose eligible primaries before backups. Each instance tracks its own nodes. Active probes and passive failures have separate consecutive counts. Either reaching `unhealthy_threshold` removes a node. Recovery needs `healthy_threshold` consecutive successful probes. Late observations cannot restore a removed node. Circuit cooldown and half-open probes apply independently.

## Delivery and recovery

- Negotiate the complete `Accept` header before dispatch and validate the actual media. Acquire transfer leases before probing a required Raw body of unknown length. Count the probe byte once. Confirm upload completion and check known download size against the remaining budget before committing success.
- Enforce idle, read, write and total limits throughout. Scope Raw upload read deadlines to the body reads so that finishing a transfer leaves the connection ready for another request. Recheck authorization, token lifetime and leases on long connections. After output starts, emit only a declared stream error or terminate. Never append JSON to a failed binary transfer.
- A potentially sent write with no confirmed effect yields `OUTCOME_UNKNOWN`. Look up the operation using its declared recovery key. Never automatically replay a possibly sent write, opaque upload or started output stream. Follow the [task contract](api-contracts.md) for durable recovery.

## Read the final outcome

HTTP 200 or 101 can precede a failed transfer. Correlate `outcome`, `termination_reason`, `service_observation` and `write_outcome_unknown` with the request ID. The public business code does not determine service health. Finalize audit, actual written bytes and [metrics](metrics-api.md) after delivery.

`success` clears the relevant failure streak and `failure` increments it. `ignored` preserves the streak and releases a half-open slot. Client cancellation, downstream write failure, revocation, expiry, resource limits and dependency outages must not penalize service health.
