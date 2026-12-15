-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION gateway.check_access(
  application_key uuid, api_key uuid, upstream_key uuid, credential_key uuid, token_key uuid
) RETURNS TABLE (ip_allowlist text[])
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog
AS $function$
  SELECT a.ip_allowlist
  FROM management.applications a
  JOIN management.developers d ON d.id = a.developer_id
  JOIN management.permissions p ON p.application_id = a.id
  JOIN management.apis api ON api.id = p.api_id
  JOIN management.upstreams upstream ON upstream.id = upstream_key
  JOIN auth.credentials c ON c.application_id = a.id
  WHERE a.id = application_key AND api.id = api_key
    AND c.id = credential_key AND c.revoked_at IS NULL
    AND a.enabled AND d.enabled AND api.enabled AND upstream.enabled AND p.state = 'granted'
    AND NOT EXISTS (SELECT 1 FROM auth.revocations r WHERE r.jti = token_key AND r.expires_at > now());
$function$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid) TO sona_gateway;
REVOKE SELECT (id, enabled, developer_id, ip_allowlist) ON management.applications FROM sona_gateway;
REVOKE SELECT (id, enabled) ON management.developers, management.apis, management.upstreams FROM sona_gateway;
REVOKE SELECT ON management.permissions, auth.revocations, gateway.application_keys FROM sona_gateway;
REVOKE USAGE ON SCHEMA management, auth FROM sona_gateway;

-- +goose Down
GRANT USAGE ON SCHEMA management, auth TO sona_gateway;
GRANT SELECT (id, enabled, developer_id, ip_allowlist) ON management.applications TO sona_gateway;
GRANT SELECT (id, enabled) ON management.developers, management.apis, management.upstreams TO sona_gateway;
GRANT SELECT ON management.permissions, auth.revocations, gateway.application_keys TO sona_gateway;
DROP FUNCTION gateway.check_access(uuid, uuid, uuid, uuid, uuid);
