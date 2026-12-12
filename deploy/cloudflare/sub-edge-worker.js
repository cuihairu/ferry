/**
 * ferry 订阅边缘 Worker —— 合规用法:只对你自己的面板域名做 HTTP 反代。
 *
 * 它解决三件事,不做第四件:
 *   1) 订阅链接里不出现面板真实 IP(换机、被墙只改这里一个变量);
 *   2) 边缘挡掉 /sub/ 以外的所有路径,面板 API 不随订阅域名暴露;
 *   3) 把客户端真实 IP 传给源站,让面板的订阅限流/审计按人算而不是按 CF 出口算。
 * 它不做的:不把流量转给第三方目的地址,不做隧道,不缓存订阅正文。
 *
 * 为什么不能缓存正文(重要):/sub/:token 的响应带 Subscription-Userinfo(实时用量)
 * 和 Cache-Control: no-cache + ETag,正文随流量变化。缓存会让用户看到过期用量,
 * 或者更糟——看到别的 token 的内容(cache key 不含 token 时)。
 *
 * 部署:见同目录 README.md。
 */

export default {
  async fetch(req, env) {
    const url = new URL(req.url);

    // 白名单前缀:订阅入口。/sub/x/:token(带过滤的订阅)也在这个前缀下。
    if (!url.pathname.startsWith("/sub/")) return notFound();
    if (req.method !== "GET" && req.method !== "HEAD") {
      return new Response("method not allowed", {
        status: 405,
        headers: { allow: "GET, HEAD" },
      });
    }

    const origin = requiredOrigin(env);
    const target = new URL(url.pathname + url.search, origin);

    const headers = new Headers();
    // UA 决定订阅格式(v2ray / clash / sing-box),必须原样带到源站。
    const ua = req.headers.get("User-Agent");
    if (ua) headers.set("User-Agent", ua);
    headers.set("Accept-Encoding", req.headers.get("Accept-Encoding") || "gzip");
    // 真实客户端 IP:源站侧需要把 Cloudflare 段加进 FERRY_TRUSTED_PROXIES 才会采信。
    const clientIP = req.headers.get("CF-Connecting-IP");
    if (clientIP) {
      headers.set("X-Forwarded-For", clientIP);
      headers.set("X-Real-IP", clientIP);
    }

    const upstream = await fetch(target.toString(), {
      method: req.method,
      headers,
      redirect: "manual",
      cf: { cacheTtl: 0, cacheEverything: false },
    });

    const out = new Headers();
    // 只放行订阅客户端真正要读的头;Set-Cookie、Server 之类一律不外泄。
    for (const name of [
      "content-type",
      "subscription-userinfo",
      "profile-title",
      "profile-update-interval",
      "etag",
      "last-modified",
    ]) {
      const v = upstream.headers.get(name);
      if (v) out.set(name, v);
    }
    out.set("cache-control", "no-store");

    return new Response(req.method === "HEAD" ? null : upstream.body, {
      status: upstream.status,
      headers: out,
    });
  },
};

function notFound() {
  return new Response("not found", {
    status: 404,
    headers: { "content-type": "text/plain; charset=utf-8" },
  });
}

function requiredOrigin(env) {
  const raw = env.ORIGIN;
  if (!raw) throw new Error("ORIGIN 未配置(例如 https://panel.example.com)");
  return new URL(raw);
}
