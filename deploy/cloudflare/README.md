# Cloudflare Worker 边缘接入(合规用法)

两个 Worker,只做"把你自己域名上的流量转发到你自己的源站"这一件事:

| 文件 | 作用 | 典型 hostname |
|---|---|---|
| `sub-edge-worker.js` | 订阅反代:隐藏面板 IP,只放行 `/sub/` 前缀 | `sub.example.com` |
| `entry-ws-worker.js` | 入口 WS 前置:只回源 WebSocket,其余回伪装页 | `entry.example.com` |

## 合规边界(先读这段)

这套东西**不是**"用 Workers 当节点"。它不接触 Cloudflare 禁止的那条线,因为:

- 目的地址是**固定的、你自己的源站**(写在 `ORIGIN` 变量里),请求里没有任何"我要连哪里"的字段,不存在被当跳板的条件;
- 不做通用隧道、不做 UDP、不转发第三方目的地址;
- Worker 只做 HTTP/WebSocket 反代 —— 这和"给网站开橙云"是同一类用法,只是多了路径白名单与伪装回退。

反过来说:把 Worker 本身做成代理出口(社区那些 `worker-vless` 脚本)是另一回事,违反 Cloudflare 服务条款,且有封号、10ms CPU 超限、无 UDP 三个硬伤。**ferry 不提供、也不支持那条路径。**

## 前提

1. 域名 zone 已托管在 Cloudflare(免费计划足够);
2. 源站证书有效 —— CF 到源站走 TLS,自签证书会 **525/526**;
3. 源站真实 IP 没有从别处泄露(别在 DNS 里留一条灰云记录直指它,否则 Worker 白加);
4. 面板/节点直连能正常访问(先证明链路本身是通的,再套边缘)。

## 部署订阅边缘

```sh
cd deploy/cloudflare
cp wrangler.sub-edge.toml.example wrangler.toml
# 改三处:name、routes.pattern/zone_name、vars.ORIGIN
npx wrangler deploy
```

部署后订阅地址变成 `https://sub.example.com/sub/<token>`,面板地址不出现在链接里。换机时只改 `ORIGIN` 再 `npx wrangler deploy`,所有老订阅链接继续有效。

## 部署入口 WS 前置

```sh
cp wrangler.entry-ws.toml.example wrangler.toml
# 改 ORIGIN 为入口节点地址;CAMOUFLAGE_URL 填一个普通站点
npx wrangler deploy
```

客户端节点地址填 `entry.example.com:443`,传输 `ws + tls`,**path 必须与源站 xray/sing-box 的 ws path 一致**(Worker 原样透传 path 和 query)。

## 面板侧必做:`FERRY_TRUSTED_PROXIES` 要加 Cloudflare 段

这是全套里最容易踩的坑。Worker 回源时,源站看到的连接来自 **Cloudflare 的出口 IP**,链路是:

```
客户端 → CF(Worker) → Caddy(源站) → ferry
        ↑ 这里带上真实 IP     ↑ 这里追加了 CF 的 IP
```

如果不把 CF 段加进信任列表,ferry 的 `ClientIP` 会取到 CF 的出口 IP,后果是:**订阅限流、登录爆破锁定、审计日志全部按 CF 的 IP 算** —— 一个人触发限流,所有人一起被挡。

```sh
# 取当前 CF 网段
curl -s https://www.cloudflare.com/ips-v4 https://www.cloudflare.com/ips-v6 | paste -sd, -
```

写进 `.env`(保留原有的 docker 网段):

```sh
FERRY_TRUSTED_PROXIES=172.16.0.0/12,<上面输出的逗号分隔网段>
```

改完重启 server 生效。验证:`/admin/logs` 或审计页里看到的应该是真实客户端 IP,不是 `104.x` / `172.6x.x`。

## 必须关掉的日志面

订阅 URL 里带 token,是天然凭证。三件事:

- 不给这两个 Worker 配 **Logpush / Tail**(会记录完整 URL);
- `sub.example.com` 这个 hostname **不要开启 Web Analytics**;
- Workers 面板的 Analytics 只做计数聚合,不含 URL,可以留。

怀疑 token 泄露时的处置:面板里对该用户重置 `sub_token`,老链接立即失效。

## 免费额度与硬限制

| 项 | 免费版 | 对这套方案的影响 |
|---|---|---|
| 请求数 | 100,000/天(所有 Worker 共用) | WebSocket 建连算 1 次,消息不计 |
| CPU | 10ms/请求 | 纯转发等 I/O 不计 CPU,碰不到上限 |
| 并发连接 | 每请求 6 条 | 单连接转发无影响 |
| 端口 | 仅 80/443/8080/8443 等 | 自定义端口回不了源 |
| UDP | 不支持 | **hysteria2 / QUIC 无法经 CF** |

容量估个底:50 个用户、每人每天 20 次订阅刷新 = 1000 请求/天,占额度 1%;真正吃额度的是 WebSocket 建连数(客户端重连频繁时)。

## 验收

```sh
# 订阅:期望 200 + subscription-userinfo 头
curl -sI https://sub.example.com/sub/<token> | head -8

# 白名单生效:期望 404(面板 API 不随订阅域名暴露)
curl -s -o /dev/null -w '%{http_code}\n' https://sub.example.com/api/nodes

# 入口:普通 HTTP 期望 200/302 伪装页
curl -sI https://entry.example.com | head -3

# 入口:WS 升级期望 101
curl -si -N --max-time 3 \
  -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
  -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' \
  https://entry.example.com/ws | head -1
```

## 故障对照

| 症状 | 原因 | 处置 |
|---|---|---|
| 525 / 526 | 源站证书不可信 | 换 Let's Encrypt/certbot 证书;CF SSL 模式 Full (strict) |
| 所有用户同时被限流 | `FERRY_TRUSTED_PROXIES` 没加 CF 段 | 按上一节补上并重启 |
| 用量显示不更新 | 上游另有缓存层 | 本 Worker 强制 `no-store`;检查 CF 的 Cache Rules / 整站缓存是否覆盖了 `/sub/*` |
| WS 101 后立刻断开 | path 与源站不一致,或源站没开 ws | 对齐 path;`curl` 直连源站验证 101 |
| agent 周期性掉线 | 心跳间隔大于 CF 空闲超时(~100s) | 保持 `FERRY_HEARTBEAT_SEC` ≤ 60 |
| 1101 / 1102 | Worker 超出 CPU/资源 | 本方案不应出现;出现说明脚本被改动了 |

## 什么时候根本不需要 Worker

只想隐藏源站、不关心路径逻辑 —— 直接给域名开**橙云**就行,CF 自己会代理 WebSocket,零代码零维护。Worker 的价值只在:路径白名单、非 WS 请求的伪装回退、以及"换机不动订阅链接"这种运维便利。
