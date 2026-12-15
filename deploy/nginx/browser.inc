add_header X-Content-Type-Options nosniff always;
add_header Referrer-Policy no-referrer always;
add_header Content-Security-Policy "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'" always;

location = /manage/session {
    include /opt/sonaops/nginx/proxy.inc;
    set $destination http://server:9201;
    proxy_pass $destination;
}
location /manage/ { return 404; }
location /auth/ {
    include /opt/sonaops/nginx/proxy.inc;
    set $destination http://auth:9201;
    proxy_pass $destination;
}
location /assets/ {
    try_files $uri =404;
    expires 30d;
}
location / {
    add_header Cache-Control no-cache;
    try_files $uri $uri/ /index.html;
}
