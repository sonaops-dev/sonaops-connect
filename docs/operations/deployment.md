# Deploy and operate Sonaops Connect

**English** · [简体中文](../zh-CN/operations/deployment.md)

## Prepare the host

Use Docker Engine with BuildKit, Compose v2.33.1 or later and OpenSSL. Separate production and test hosts, DNS, certificates, data stores, keys and logs. From a new checkout copy [the template](../../.env.example) with `cp .env.example .env`. Preserve existing configuration on upgrades.

Set lowercase public HTTPS origins without trailing slashes. Configure DNS and a TLS reverse proxy for each origin. Choose the data mode before the first startup. For isolated deployments use `./scripts/compose.sh -p PROJECT --env-file FILE` with distinct ports and configuration directories. The default project is `sonaops-connect`.

| Origin | Host port variable | Loopback port |
| --- | --- | --- |
| `CONSOLE_ORIGIN` | `CONSOLE_PORT` | 28401 |
| `PORTAL_ORIGIN` | `PORTAL_PORT` | 28402 |
| `AUTH_ISSUER` | `API_PORT` | 28403 |
| `MANAGEMENT_ORIGIN` | `MANAGEMENT_PORT` | 28404 (optional) |

## Choose the data stores

**Bundled.** Start with empty PostgreSQL and Redis volumes. The launcher creates restricted files under `.local/sonaops-connect/config`. Back up the directory, including the service encryption key. If files are lost with existing volumes, restore the matching backup before startup.

```sh
./scripts/compose.sh config --quiet
./scripts/compose.sh up -d --build --wait
./scripts/compose.sh ps -a
```

**External.** Supply both stores. Provision a dedicated database and roles with privileges matching [postgres-init.sh](../../deploy/postgres-init.sh). Use a dedicated single-primary Redis with scripts and pub/sub. Confirm DNS, routes and trusted certificates from the containers. Run `./scripts/init-config.sh --external-data .local/sonaops-connect/config`. Under its `secrets/` create one file per URI, readable by container UID 10001. Restrict host access.

| File | Role |
| --- | --- |
| `external_db_migrate` | `sona_migrate` |
| `external_db_server` | `sona_server` |
| `external_db_auth` | `sona_auth` |
| `external_db_gateway` | `sona_gateway` |
| `external_redis` | Redis |

Use one line per file. Percent-encode reserved characters in credentials. Example formats are `postgresql://user:password@db:5432/sonaops?sslmode=verify-full` and `rediss://user:password@cache:6379/0`. Include `--external-data` on every subsequent command.

```sh
./scripts/compose.sh --external-data config --services
./scripts/compose.sh --external-data up -d --build --wait
./scripts/compose.sh --external-data ps -a
```

## Proxy and verify

Terminate TLS on the host, redirect HTTP to HTTPS and manage certificate renewal there. Preserve public Host, path and query. A mismatched Host and port returns 421. For streaming HTTP on the API virtual host use these NGINX settings. Handle WebSocket routes separately with Upgrade and Connection forwarding.

```nginx
location / {
    proxy_pass http://127.0.0.1:28403;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Connection "";
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-For "";
    proxy_set_header X-Forwarded-Host "";
    proxy_set_header Forwarded "";
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_next_upstream off;
    proxy_read_timeout 60s;
    client_max_body_size 1g;
    gzip off;
}
```

Trust only the exact proxy peer seen by Edge after NAT in `EDGE_TRUSTED_PROXY`. Restrict loopback access. Verify an allowed and a denied client before relying on IP restrictions. Apply streaming settings through every proxy, including portal and console debugging. Keep read timeouts above the heartbeat interval.

1. Check the migration exited successfully and long-running services are ready. Probe Edge internally at `127.0.0.1:28409/edge-ready` and each Go service at `127.0.0.1:28410/readyz`. Check public `AUTH_ISSUER` plus `/.well-known/openid-configuration`.
2. Use `admin@sonaops.local` and the initial `secrets/admin_password` from the configuration directory. Change the password and verify portal login, token exchange, an authorized call and revocation. Check [private metrics](../reference/metrics-api.md).
3. For errors run `./scripts/compose.sh logs --tail=100 edge auth server gateway`. Inspect DNS, proxy headers and readiness. Edge prefers ready gateways. If all discovered gateways are unready, Edge forwards to a discovered gateway so it can report its failure. Once Edge sees no gateway addresses, new gateway requests receive `502 BAD_GATEWAY`. Use request IDs to distinguish upstream errors from timeouts. `stop` stops services. `down` removes containers while keeping named volumes.

## Rollout and tracing

Compare each target generation with its loaded generation. Failed loads immediately fail readiness. After 30 seconds of divergence new business calls are rejected. Drain traffic before stopping replicas. Observe old streams. SIGTERM gives accepted requests 12 seconds, followed by up to 3 seconds for cleanup. Compose allows 25 seconds.

Gateway starts a new trace per public request and propagates `traceparent` to the service. Export is off by default. Set `GATEWAY_OTLP_TRACES_ENDPOINT` to a trusted HTTPS OTLP/HTTP endpoint ending in `/v1/traces`. Set `GATEWAY_TRACE_SAMPLE_RATIO` between 0 and 1 (default 1). Match audit trace IDs to `gateway.request` and per-attempt `service.request` spans. Queue saturation can lose spans.

## Backup, upgrade and recovery

Record the Git revision and `./scripts/compose.sh images --format json`. Back up configuration, certificates and keys separately on encrypted storage. For bundled PostgreSQL use a fresh private backup directory and a unique dump name.

```sh
umask 077
BACKUP_DIR=$(mktemp -d)
./scripts/compose.sh exec -T postgres pg_dump -U sona_admin -Fc sonaops > "$BACKUP_DIR/sonaops.dump"
./scripts/compose.sh exec -T postgres pg_restore --list < "$BACKUP_DIR/sonaops.dump"
```

Move the verified dump to encrypted storage. Rehearse recovery with a separate project, empty volumes and matching role credentials. Only run the following on that fresh destination, with application services stopped and `BACKUP_DIR` pointing to the restored files.

```sh
./scripts/compose.sh up -d --wait postgres
./scripts/compose.sh exec -T postgres \
  pg_restore -U sona_admin -d sonaops --exit-on-error --single-transaction < "$BACKUP_DIR/sonaops.dump"
./scripts/compose.sh up -d --wait
```

For external databases arrange a DBA-managed restore. Freeze writes before switching stores. Empty Redis resets login transactions and limit counters. Validate the release, OAuth and revocation again. The single empty-database baseline checks schema and fingerprint on restart. Stop on drift. Upgrade compatible builds with `config --quiet`, `build` and `up -d --wait`. Restore matching images, configuration and database together for infrastructure rollback.

For Auth signing rotation distribute the new public key to every replica first. Verify Gateway can fetch it. Atomically replace `auth/signing.json` while retaining the previous public key. Wait the longest token lifetime (up to 15 minutes) plus JWKS refresh time before removing it. Rotate service identity keys separately.
