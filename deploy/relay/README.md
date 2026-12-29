# Linux 上的独立 HTTPS 中继

适用于有独立域名、可以直达 TCP 443 的 Linux 主机。已在 Ubuntu 24.04 上用 Caddy 2.11.9 和本机测试 CA 验证。中继只监听回环地址。独立的 Caddy 进程负责 HTTPS，使用 TLS-ALPN-01 申请和续期证书，不监听 80。仅转发 `GET /link/wait` 和 `GET /link/join`。

如果已有 HTTPS 反向代理或隧道可用，可以[复用已有 Nginx 入口](#复用已有-nginx-入口)或按[配对指南](../../docs/pairing.md#自建公网中继)设置转发，不要再启动第二个代理占用同一地址。

## 准备

1. 选用空闲子域名，添加指向主机公网 IP 的 A 记录。只有 IPv6 也可直达时才添加 AAAA。直连会公开服务器地址。优先使用固定公网 IP。
2. 确认入站 TCP 443 仅对目标主机放行。用 `ip -br address` 和 `sudo ss -ltnp 'sport = :443'` 核对本地网卡及端口。云平台做地址转换时，绑定网卡实际持有的内网地址。若其他服务已绑定通配地址或同一网卡的 443，先解决冲突，保留既有服务。
3. 在服务器的同一目录准备与平台匹配的 `lifeagent`、经官方校验的 `caddy`、本目录中的 Caddyfile 和两个 service 文件。首次启动代理前确认接受所用证书机构的服务条款。

## 首次安装

以下命令仅用于全新部署。先检查是否有同名目录或服务。已有部署升级前备份二进制和配置，复用注册密钥和证书目录。

```sh
sudo install -d -m 755 /opt/lifeagent-relay /etc/lifeagent-relay
sudo install -m 755 lifeagent caddy /opt/lifeagent-relay/
sudo install -m 644 Caddyfile /etc/lifeagent-relay/
sudo install -m 644 lifeagent-relay.service lifeagent-relay-https.service /etc/systemd/system/
sudo sh -ec 'umask 077
  set -C
  key=$(openssl rand -hex 32)
  printf "LIFEAGENT_RELAY_SECRET=%s\n" "$key" > /etc/lifeagent-relay/relay.env'
sudoedit /etc/lifeagent-relay/domain.env
```

在 `domain.env` 中替换以下示例域名与本地网卡地址。只填域名，不含协议或路径。注册密钥只放在 `relay.env`，仅分发给受信任的 Hub 管理员。

```ini
LIFEAGENT_RELAY_HOST=relay.example.org
LIFEAGENT_RELAY_BIND=192.0.2.10
```

```sh
sudo systemctl daemon-reload
sudo systemctl start lifeagent-relay lifeagent-relay-https
sudo systemctl is-active lifeagent-relay lifeagent-relay-https
sudo journalctl -u lifeagent-relay-https -n 30 --no-pager
```

## 验收和回退

从外网用实际域名检查证书，保留 curl 默认的证书验证。管理页面预期返回 404，缺少注册密钥的请求预期返回 403。

```sh
url=https://relay.example.org
curl -sS -o /dev/null -w '%{http_code}\n' "$url/pairing"
curl -sS -o /dev/null -w '%{http_code}\n' -H 'X-Pair-Route: 123456789' "$url/link/wait"
```

从[工作台设备配对](../../docs/pairing.md#自建公网中继)完成注册、两端核对和连接。确认目标 Hub 能读取测试记录并在撤销后失去访问。仅在需要长期运行且验收通过后执行 `sudo systemctl enable lifeagent-relay lifeagent-relay-https`。

停用时执行 `sudo systemctl disable --now lifeagent-relay-https lifeagent-relay`。保留 `/etc/lifeagent-relay` 和 `/var/lib/lifeagent-relay-https` 供恢复。永久撤下主机前移除专用 DNS 记录和防火墙规则，避免公网 IP 被重新分配后仍收到请求。

## 复用已有 Nginx 入口

适用于有注册密钥的自建中继。可以复用自己的 HTTPS 站点，也可以让固定域名的 HTTPS 隧道回源到已有的回环 Nginx。先确认目标站点的 `/link/wait` 和 `/link/join` 没有其他用途，记录原站点和管理入口的响应并备份配置。中继仍只监听回环。选这条路径时，无需运行 Caddy 或改动入站规则。

1. 在上面的首次安装步骤中只安装 `lifeagent`、`lifeagent-relay.service` 和 `relay.env`，然后执行 `sudo systemctl daemon-reload` 和 `sudo systemctl start lifeagent-relay`。已有密钥必须保留。
2. 将 [nginx-http.inc](nginx-http.inc)、[nginx-server.inc](nginx-server.inc) 和 [nginx-link.inc](nginx-link.inc) 放在 `/etc/lifeagent-relay/`。只让 Nginx 读取这三份配置，密钥文件保持 root 所有、权限 0600。在现有配置的两个位置各加入一行。

   | 位置 | 增加的配置 |
   | --- | --- |
   | `http` 内、加载目标站点前 | `include /etc/lifeagent-relay/nginx-http.inc;` |
   | 仅接收 HTTPS 流量的目标 `server` 内 | `include /etc/lifeagent-relay/nginx-server.inc;` |

   两个精确匹配的 GET 入口共享每站点 96 个并发连接、每秒 30 次握手和 48 次突发额度。数字是这份示例的上限。核对站点继承的请求限制、响应头和访问控制。只把注册请求的 Authorization 传给中继，保留 Origin 供其校验，不转发站点 Cookie。参阅 [Nginx WebSocket 配置](https://nginx.org/en/docs/http/websocket.html)。
3. 用**该实例**的用户、前缀和配置文件执行 `nginx -t`。通过后仅向该实例主进程[发送 HUP 平滑加载](https://nginx.org/en/docs/control.html)。机器上有多个 Nginx 时，默认配置可能对应另一个站点。
4. 按[自建中继](../../docs/pairing.md#自建公网中继)配置工作台，地址填 HTTPS 根地址。检查缺密钥注册返回 403、错误方法返回 405、其他路径仍归原站点。共享站点的管理入口可能维持原有 401。核对工作台的中继自测，使用仅中继的设备配对并读取一条任务，重启中继后再读，撤销后确认拒绝访问。保持运行时执行 `sudo systemctl enable lifeagent-relay`。

`/link/wait` 保留 `Sec-WebSocket-Protocol`，由自建中继和工作台协商 `moki.phone-pool.v1`。沿用原子协议名，电脑和手机固定路由分别协商，各补足最多 12 个等待连接。临时邀请、短码和未协商成功的路由保持单连接。旧代理若过滤该头，单次自测仍可能通过，笔记本工作台并发读列表或手机加载首屏仍可能失败。更新时先加载代理配置并更新中继，再更新 Hub。核对[每台 Hub 的连接占用](../../docs/pairing.md#自建公网中继)，为已接通的链路预留容量。

回退时先确认有可用的其他线路，在工作台停用中继。删除这两行 include，检查并平滑加载同一实例，确认原站点响应恢复，再停用中继服务。不要用旧的整份配置覆盖期间的其他修改。

## 提供默认中继

仅供获得域名、主机和公网流量授权的运营者。用户只在电脑启用已配置的地址，扫码或粘贴完整邀请即可。当前源码没有捆绑已上线的公共服务。请勿把调试域名、临时隧道或未取得运营方同意的第三方服务填入发行版。

**选择独立实例。** 既有自建中继继续要求注册密钥。默认服务允许持有自己设备身份的客户端登记，不限制为某几名持有密钥的管理员。两者不能混用或共用原有私有服务的地址。准备与上节相同的空闲主机、域名、HTTPS 代理和新版二进制，在单独的实例安装两个 service 和 Caddyfile，按上节配置 `domain.env`。这个实例无需创建 `relay.env`。启动前安装同目录的 [managed.conf](managed.conf)。

```sh
sudo install -D -m 644 managed.conf /etc/systemd/system/lifeagent-relay.service.d/managed.conf
sudo systemctl daemon-reload
sudo systemctl start lifeagent-relay lifeagent-relay-https
sudo systemctl is-active lifeagent-relay lifeagent-relay-https
```

独立进程等价于 `lifeagent relay -managed -listen 127.0.0.1:7790`。命令行拒绝公网监听和混入注册密钥。代理只转发上述两条 WebSocket 路径，覆盖写入真实来源 `X-Real-IP`，不要直接信任外部传来的同名头。保留外层 HTTPS。若前面还有负载均衡，确认限流看到的是真实来源。代理和运营日志不保存邀请、路由头或凭据。

**上线前验证。**

1. 用独立配置的测试电脑，以 `LIFEAGENT_DEFAULT_RELAY=https://relay.example.org` 启动新 Hub。替换成已批准并通过证书检查的实际根地址。该变量仅覆盖桌面启动时提供的候选地址，不切换已启用的中继。核对打开「设备配对」未自动启用或产生邀请。
2. 点「跨网连接 → 启用默认中继」，等待接入自测通过。外部访问 `/pairing` 应返回 404。普通 HTTP 请求不能验证登记状态。带 Cookie 或 Authorization 的外层登记应被拒绝。中继对每个等待连接发送新挑战，验证现有设备身份后才允许登记。邀请只在本机授权时生效。
3. 分别用手机流量和另一台电脑的不同网络扫码、粘贴和核对。确认工作台可读、撤销后旧授权失效。停掉测试中继确认页面不再发码，恢复后重新测。只在两端安装包都配置相同的默认入口时，另测纯 9 位码。上线前明确值班、域名续期、服务可用性、滥用应对、流量预算和隐私说明。回环测试不覆盖这些条件。
4. 验收后将单行 `https://` 根地址写入 [default-relay.txt](../../pkg/pairing/default-relay.txt)，同一提交重新构建桌面、Android 和 iOS。这里不放令牌、路径、查询或注册密钥。另行履行签名、发布和部署审批。默认地址更新后，原有用户仍使用之前启用的地址。换运营者需先确保有回退线路，再停用原地址并重新启用。

**容量和回退。** 单进程在内存维护等待连接，当前上限为 256 个外层连接。每个来源 IP（IPv6 按 /64）最多同时 48 个，每分钟 360 次连接尝试。最多保留 4096 组限流记录和 1024 个短码预留，预留 4 分钟防止不同设备抢占，Hub 的邀请本身仍只有效 3 分钟。每台 Hub 平时占两个等待连接，发码时另占两个，每条已接通的链路再占两个。没有跨进程协调或流量计费。需在运营层管理带宽、容量和高可用性。

回退时先让用户切换至直连或其他已确认可用的服务。仅针对新建实例按上节停用，在下一次构建清空候选地址。不要将默认服务改成接受旧的共享密钥，也不要把旧私有实例转换为公共实例。
