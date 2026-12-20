# HENU Kit 服务状态与错误码速查

## 查询状态

`GET https://henukit.cn/api/v1/status` 公开只读，无需登录、参数或令牌。浏览器可跨域直接 GET，使用 `credentials: "omit"`，不要添加自定义请求头。建议每 10–30 秒刷新一次，失败时逐步延长间隔。

```sh
curl -i https://henukit.cn/api/v1/status
```

HTTP 200 表示已取得快照。展示整体状态请读 `overall_status`，展示单项请按 `modules[].id` 匹配，缺少的模块显示“未监测”。例如刷题服务不可用时，其他模块仍可显示正常。

```json
{
  "overall_status": "degraded",
  "checked_at": "2026-12-20T17:28:53.510618Z",
  "modules": [
    {"id": "gateway", "name": "门户网关", "status": "operational", "reason_code": "OK"},
    {"id": "identity", "name": "登录认证", "status": "operational", "reason_code": "OK"},
    {"id": "portal", "name": "门户数据", "status": "operational", "reason_code": "OK"},
    {"id": "account", "name": "个人账户", "status": "operational", "reason_code": "OK"},
    {"id": "library", "name": "资料库", "status": "operational", "reason_code": "OK"},
    {"id": "practice", "name": "刷题", "status": "outage", "reason_code": "UPSTREAM_UNAVAILABLE"},
    {"id": "food", "name": "美食", "status": "operational", "reason_code": "OK"},
    {"id": "career", "name": "就业", "status": "operational", "reason_code": "OK"},
    {"id": "notice", "name": "通知", "status": "operational", "reason_code": "OK"}
  ],
  "cache_ttl_seconds": 5,
  "request_id": "req_1fce9ca269974e6a89625cdf563a934c",
  "http_status_guide": {
    "auth_required": [
      401
    ],
    "client_error": [
      400,
      404,
      409,
      422
    ],
    "forbidden": [
      403
    ],
    "rate_limited": [
      429
    ],
    "server_error": [
      500,
      502,
      503,
      504,
      520,
      521,
      522,
      523,
      524,
      525
    ]
  }
}
```

## 如何解读快照

| 模块状态 | reason_code | 含义 |
| --- | --- | --- |
| operational | OK | 探针返回 200 |
| degraded | DEPENDENCY_DEGRADED | 探针受到限流，服务能力可能受限 |
| outage | UPSTREAM_TIMEOUT | 1.5 秒内未收到响应头 |
| outage | UPSTREAM_UNAVAILABLE | 连接失败或收到其他非 200 响应 |

所有模块正常时整体为 `operational`。登录认证（`identity`）不可用时整体为 `outage`，其他异常均为 `degraded`。如果状态接口本身不可达，请显示“状态暂时未知”并保留最后成功时间。

`checked_at` 是本轮探测完成时间（RFC3339，UTC）。网关每个实例按需并行探测，结果复用 5 秒（`cache_ttl_seconds`）。响应使用 `Cache-Control: no-store`，每次调用都有独立编号。

网关状态表示本次请求可达。登录认证与刷题检查就绪状态，其他模块检查健康端点。通知与门户数据共用服务时，两项反映同一次健康检查。探针无法验证每笔业务、资料下载、通知送达或个人权限。

## 业务请求失败时先看 HTTP 状态码

| HTTP | 分类 | 下一步 |
| --- | --- | --- |
| 500、502、503、504、520–525 等 5xx | server_error | 优先排查服务端、代理或链路。只读请求可退避重试，提交或支付先核对结果，避免重复操作。 |
| 401 | auth_required | 登录或刷新会话后重试。 |
| 403 | forbidden | 核对账号权限和访问策略。 |
| 400、404、409、422 | client_error | 分别检查请求格式、资源路径、当前状态冲突和字段取值，修正后重试。 |
| 429 | rate_limited | 降低频率，有 Retry-After 时按其提示等待。 |

`http_status_guide` 列出常见码。4xx 通常需先检查请求条件，单凭状态码无法确定根因。若业务响应有 `error`，用它识别具体错误，`message` 可辅助理解。快照中的 `reason_code` 只解释模块探测结果。

反馈故障时，提供**失败的那次业务请求**的时间（注明时区）、方法、路径（去掉查询参数）、HTTP 状态码和响应头 `X-Request-Id` 或响应体 `request_id`。状态查询的编号只追踪查询本身。边缘错误可能没有 JSON 或编号，无 HTTP 响应时记录超时或连接错误。请勿发送 Cookie、令牌或个人信息。
