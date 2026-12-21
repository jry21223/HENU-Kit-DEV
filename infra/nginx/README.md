# Nginx

`final-review.conf.example` is a production-style reverse-proxy template.

`henukit-host.conf.example` is the host-side canonical entry for
`henukit.cn`. It terminates TLS, redirects `www` with HTTP 308, applies the
HENU Kit 32 MB edge limit, and proxies the single public origin to the Compose
edge on `127.0.0.1:8088`. Keep the legacy host in a separate enabled vhost
until the rollback window closes.

It expects:

- `review.example.com` for the student-facing Web app.
- `admin.review.example.com` for the Vue Admin app.
- `/api/` on both domains proxied to the Go API.
- TLS certificates mounted at `/etc/nginx/certs/<domain>/fullchain.pem` and `/etc/nginx/certs/<domain>/privkey.pem`.

Before use:

1. Replace `review.example.com` and `admin.review.example.com`.
2. Mount real TLS certificates from ignored `certs/tls/`.
3. Confirm `CORS_ALLOWED_ORIGINS` in `.env.production` exactly matches the HTTPS origins.
4. Run `docker compose --env-file .env.production -f docker-compose.prod.example.yml config --quiet`.

`final-review.conf.example` includes baseline security headers and a 25 MB
upload limit matching the Final Review API upload limit. The HENU Kit host
template intentionally keeps its independently verified 32 MB production edge
contract.

Current hardening in `final-review.conf.example`:

- HTTP to HTTPS redirect, with ACME challenge pass-through.
- HSTS, CSP, frame denial, content-type sniffing protection, referrer policy, permissions policy, and cross-origin opener policy.
- `proxy_cookie_flags` to mark API cookies `Secure`, `HttpOnly`, and `SameSite=Lax` at the edge.
- 25 MB request body limit and explicit proxy timeouts for API/Web/Admin traffic.
- hidden dotfile requests are denied except `/.well-known`.
- `/uploads/` requests return 404 on both public domains. Runtime upload
  volumes must not be mounted into Nginx/Web/Admin as static files; materials
  and moment images are served through Go API endpoints so permission and
  visibility checks always run.

After editing the template, run an `nginx -t` check with real or temporary certificates before deployment. The release checklist in `docs/operations/deployment.md` includes a Docker-based example.

## 学生助手

- 仅在 CI 或本地按 henubot 的 student-web 发布流程生成静态 `out/`，禁止在 3.6G 生产机编译。将完整目录交付到 `HENUKIT_ASSISTANT_OUT`（默认 `/opt/henukit-assistant/out`）。容器只读挂载到 `/srv/assistant`，目录下直接放 `index.html` 和 `_next/`。不要打包开发环境文件、服务端代码或密钥。
- 同步检查宿主 TLS 和容器两层 Nginx 模板的聊天专用路由。登录使用 `/api/v1/auth/login?return_to=%2Fassistant`，OAuth 回到 `/assistant` 后相对 308 到 `/assistant/`。确认首页可重验证、带哈希的资源命中长期缓存、缺失资源返回 404，绑定入口保留 `/account/mcp#mcp-campus-title`。
- 通过私有配置向 portal-gateway 提供容器可达的内网 Next 服务根地址 `ASSISTANT_UPSTREAM_URL`（不含路径）和独立随机密钥 `ASSISTANT_GATEWAY_KEY`（至少 32 字节，与 Next 的 `HENUBOT_STUDENT_GATEWAY_KEY` 一致）。Next 使用 student 模式，`HENUBOT_STUDENT_ORIGIN` 和网关 `PORTAL_ORIGIN` 均为 `https://henukit.cn`。缺少配置或 Redis 不可用时聊天返回 503。每个登录用户 60 秒限 6 次，单次最多 6 MiB。禁止记录请求体和凭据头。
- 现有 MCP 列表仅提供令牌元数据。当前聊天不代发个人令牌，普通聊天与公开资料可用性取决于上游，个人卡片降级。接入前须验证本人 campus:read 授权、续期、撤销和跨用户隔离，禁止共享或自动签发令牌。
- 放行前用授权测试账号验证登录回跳、SSE 首包和主动取消。保留上一版静态目录及镜像。回滚时关闭聊天配置，恢复上一版模板、挂载与镜像，重新创建对应容器，不动 MCP 数据。
