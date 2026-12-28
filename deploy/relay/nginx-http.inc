# Include once in http, before the server that includes nginx-server.inc.
limit_conn_zone $server_name zone=moki_sockets:1m;
limit_req_zone $server_name zone=moki_handshakes:1m rate=30r/s;
