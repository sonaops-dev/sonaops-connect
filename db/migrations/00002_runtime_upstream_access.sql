-- +goose Up
GRANT SELECT (id, enabled) ON management.upstreams TO sona_gateway;

-- +goose Down
REVOKE SELECT (id, enabled) ON management.upstreams FROM sona_gateway;
