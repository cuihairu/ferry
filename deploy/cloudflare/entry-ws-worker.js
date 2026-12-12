/**
 * ferry 入口 WS 前置 Worker —— 合规用法:只把你自己的 WebSocket 服务反代出去。
 *
 * 它是"橙云代理"的加强版,不是隧道:
 *   - 只有 Upgrade: websocket 的请求回源,其余一律返回伪装页(扫描器看不到什么);
 *   - 目的地址固定是你自己的源站(ORIGIN),请求里没有任何"我要连哪里"的字段,
 *     所以它不是通用代理,也不存在被当成跳板的条件;
 *   - 路径与查询原样透传,源站 xray/sing-box 的 ws path 必须与此一致。
 *
 * 免费版能不能用:能。WebSocket 建连只算 1 次请求,消息不计请求数;
 * 受 100,000 请求/天 与 10ms CPU/请求 约束,转发几乎不吃 CPU。
 * 不能用的场景(硬限制):UDP(hysteria2/QUIC 过不去)、非 HTTP 端口。
 *
 * 空闲连接:Cloudflare 会断开长时间空闲的 WebSocket(常见口径 ~100s)。
 * ferry 的 agent 心跳默认 30s(FERRY_HEARTBEAT_SEC),低于该值,所以控制面连接能活;
 * 如果你把心跳调到 100s 以上,经 CF 的 agent 会周期性断开——这是配置面要注意的。
 *
 * 部署:见同目录 README.md。
 */

export default {
  async fetch(req, env) {
    const upgrade = (req.headers.get("Upgrade") || "").toLowerCase();
    if (upgrade !== "websocket") return camouflage(req, env);

    const url = new URL(req.url);
    const origin = requiredOrigin(env);
    const target = new URL(url.pathname + url.search, origin);

    const headers = new Headers(req.headers);
    // Host 由运行时按 target 生成,别把 Worker 自己的域名带过去。
    headers.delete("host");
    // 真实客户端 IP 传给源站(源站要信任 Cloudflare 段才会采信)。
    const clientIP = req.headers.get("CF-Connecting-IP");
    if (clientIP) {
      headers.set("X-Forwarded-For", clientIP);
      headers.set("X-Real-IP", clientIP);
    }
    headers.delete("cf-connecting-ip");
    // 别让浏览器缓存的升级请求串到另一个源站。
    headers.delete("cookie");

    // 101 与双向流由运行时接管:直接返回上游响应,不要自己读 body。
    return fetch(target.toString(), {
      method: req.method,
      headers,
      redirect: "manual",
    });
  },
};

/**
 * 伪装回退:非 WebSocket 请求不暴露任何信息。
 * 配了 CAMOUFLAGE_URL 就 302 过去(看起来像个普通站点);没配就回一张静态页。
 */
function camouflage(req, env) {
  if (env.CAMOUFLAGE_URL) {
    return Response.redirect(env.CAMOUFLAGE_URL, 302);
  }
  return new Response(
    "<!doctype html><html><head><meta charset=\"utf-8\"><title>Welcome to nginx!</title></head>" +
      "<body style=\"font-family:sans-serif;padding:3rem\"><h1>Welcome to nginx!</h1>" +
      "<p>If you see this page, the nginx web server is successfully installed and working.</p></body></html>",
    { status: 200, headers: { "content-type": "text/html; charset=utf-8" } },
  );
}

function requiredOrigin(env) {
  const raw = env.ORIGIN;
  if (!raw) throw new Error("ORIGIN 未配置(例如 https://entry.example.com)");
  return new URL(raw);
}
