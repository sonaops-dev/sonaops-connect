error_page 404 = @edge_not_found;
error_page 413 = @edge_too_large;
error_page 502 = @edge_bad_gateway;
error_page 504 = @edge_timeout;

location @edge_not_found {
    default_type application/json;
    add_header Cache-Control no-store always;
    return 404 '{"code":"API_NOT_FOUND","message":"API not found","timestamp":"$time_iso8601","request_id":"$public_request_id","data":null}';
}
location @edge_too_large {
    default_type application/json;
    add_header Cache-Control no-store always;
    return 413 '{"code":"PAYLOAD_TOO_LARGE","message":"Request body is too large","timestamp":"$time_iso8601","request_id":"$public_request_id","data":null}';
}
location @edge_bad_gateway {
    default_type application/json;
    add_header Cache-Control no-store always;
    return 502 '{"code":"BAD_GATEWAY","message":"Gateway is unavailable","timestamp":"$time_iso8601","request_id":"$public_request_id","data":null}';
}
location @edge_timeout {
    default_type application/json;
    add_header Cache-Control no-store always;
    return 504 '{"code":"GATEWAY_TIMEOUT","message":"Gateway timeout","timestamp":"$time_iso8601","request_id":"$public_request_id","data":null}';
}
