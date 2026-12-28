# Include inside the HTTPS server or its HTTPS-only tunnel origin.
location = /link/wait {
    include /etc/lifeagent-relay/nginx-link.inc;
    proxy_set_header Authorization $http_authorization;
    proxy_set_header Sec-WebSocket-Protocol $http_sec_websocket_protocol;
}
location = /link/join {
    include /etc/lifeagent-relay/nginx-link.inc;
}
