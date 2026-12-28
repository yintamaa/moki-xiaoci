# Include in the two exact locations of the private relay only.
if ($request_method != GET) { return 405; }
if ($request_uri != $uri) { return 404; }

limit_conn moki_sockets 96;
limit_req zone=moki_handshakes burst=48 nodelay;
limit_conn_status 429;
limit_req_status 429;
access_log off;
add_header Cache-Control "no-store" always;

proxy_pass http://127.0.0.1:7790;
proxy_http_version 1.1;
proxy_pass_request_headers off;
proxy_pass_request_body off;
proxy_set_header Content-Length "";
proxy_set_header Upgrade $http_upgrade;
proxy_set_header Connection "upgrade";
proxy_set_header Sec-WebSocket-Key $http_sec_websocket_key;
proxy_set_header Sec-WebSocket-Version $http_sec_websocket_version;
proxy_set_header Origin $http_origin;
proxy_set_header X-Pair-Route $http_x_pair_route;
proxy_read_timeout 180s;
proxy_send_timeout 180s;
proxy_buffering off;
proxy_cache off;
