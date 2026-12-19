add_header X-Content-Type-Options nosniff always;
add_header Referrer-Policy no-referrer always;
add_header Content-Security-Policy "default-src 'self'; connect-src 'self' wss://$http_host; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'" always;

location = /platform {
    limit_except GET { deny all; }
    set $backend http://server:28410;
    proxy_pass $backend;
}
location = /manage/session {
    set $backend http://server:28410;
    proxy_pass $backend;
}
location ~ ^/(readyz|metrics|manage|internal)(/|$) { return 404; }
location /auth/ {
    set $backend http://auth:28410;
    proxy_pass $backend;
}
location /assets/ {
    try_files $uri =404;
    expires 30d;
}
location / {
    add_header Cache-Control no-cache;
    try_files $uri $uri/ /index.html;
}
