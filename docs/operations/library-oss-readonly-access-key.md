# Library 只读 OSS AccessKey 运维手册（ADR-0063）

本手册说明 Library 离开阿里云 ECS 后，如何用一把只读、最小权限的 RAM 用户 AccessKey 继续签发资料下载链接。决策和风险见 [ADR-0063](../adr/0063-library-readonly-oss-access-key-exception.md)。

> [!IMPORTANT]
> - 默认方式仍是 ECS RAM 角色（`LIBRARY_OSS_ECS_RAM_ROLE`）。只要 Library 还在 ECS 上运行，就不需要做本手册里的任何操作。
> - 是否迁移、迁到哪台机器，由所有者另行决定。本手册不代表已经选定新主机，也不改变当前的生产配置。
> - 本手册和仓库里都不含任何密钥值。AccessKey 只在阿里云控制台和目标机器之间传递，不经过个人电脑、聊天、Issue、PR 或日志。

## 1. 这种方式能做什么、不能做什么

所有者同意的范围只有只读，所以只读密钥只覆盖资料下载和激活前的校验。下表按代码实际发出的 OSS 请求，列出每处用法需要的最小权限，以及换成只读密钥后会怎样。

| 用途 | 代码位置 | 实际 OSS 请求 | 最小权限（Bucket `henukit`） | 使用只读密钥时 |
| --- | --- | --- | --- | --- |
| 资料下载链接 | `services/library/downloads.go` | 指定 VersionId 的 `HeadObject`；为同一版本预签名 `GetObject`（60 秒内有效）；匿名 `GET` 确认对象是私有的 | `releases/*` 上的 `oss:GetObject`、`oss:GetObjectVersion` | **支持** |
| 激活时校验对象（Library CLI） | `services/library/cmd/activate-public-release` | 对每份资料做指定 VersionId 的 `HeadObject`，再做匿名 `GET` | `releases/*` 上的 `oss:GetObject` | **Go CLI 支持**（走公网 endpoint）。但 root 包装脚本 `henukit-materials-activate` 和 `scripts/ops/activate-henukit-materials.mjs` 只把 `LIBRARY_OSS_ECS_RAM_ROLE` 传给 CLI，所以离开 ECS 后激活会**明确失败**，要等后续改动 |
| 投稿上传（预签名 PUT） | `services/library/oss_submissions.go` `PresignSubmissionPut` | 预签名 `PutObject`（SSE AES256），10 分钟内有效 | `submissions/pending/*` 上的 `oss:PutObject` | **关闭**：返回 `503`，不会写入投稿记录 |
| 投稿提交确认 | `finalizeSubmission` | 不带版本的 `HeadObject`，再流式 `GetObject` 计算 SHA-256 | `submissions/pending/*` 上的 `oss:GetObject` | **关闭**：返回 `503`，投稿停在 `uploading` |
| Console 审核下载 | `createConsoleSubmissionDownloadGrant` | 指定 VersionId 的 `HeadObject`；为同一版本预签名 `GetObject`（60 秒内有效） | `submissions/pending/*` 上的 `oss:GetObject`、`oss:GetObjectVersion` | **关闭**：返回 `503` |
| GitHub Actions 取投稿文件 | `consumeInternalSubmissionIngestPayload` | 为指定版本预签名 `GetObject`（5 分钟内有效） | `submissions/pending/*` 上的 `oss:GetObject`、`oss:GetObjectVersion` | **关闭**：返回 `503`，ingest token 不会被消耗，之后可以用 `retry-pr` 重试 |
| 资料发布 `materials-oss-release` 和 canary `materials-oss-canary` | `services/deploy-webhook/internal/materialsoss` | `GetBucketInfo`；`HeadObject`；`PutObject`（SSE AES256，带 sha256 元数据）；按 VersionId 用 `GetObject` 读回校验；经内网 host 做匿名 `GET` | Bucket 上的 `oss:GetBucketInfo`；`releases/*` 上的 `oss:PutObject`、`oss:GetObject`、`oss:GetObjectVersion` | **本次不改**：仍固定使用 ECS 角色和内网 endpoint。离开 ECS 后第一次取凭证就会**明确失败**，新资料无法发布 |

投稿相关的四处都需要读写 `submissions/pending/*`，超出了同意的范围。Library 在只读密钥模式下会在发出任何 OSS 请求之前关闭它们（返回 `503 DEPENDENCY_UNAVAILABLE`），并在启动日志里写明。Portal 对这个错误显示通用的失败提示。要在 ECS 之外恢复投稿或资料发布，需要所有者另行决定，并给出单独的凭证方案。

## 2. 所有者在阿里云控制台要做的事

下面的权限名称和写法以阿里云官方文档为准：[OSS 的 RAM Policy](https://help.aliyun.com/zh/oss/user-guide/ram-policy/)、[OSS 授权语法与元素](https://help.aliyun.com/zh/oss/user-guide/authorization-syntax-and-elements)、[GetObject 权限要求](https://help.aliyun.com/zh/oss/developer-reference/getobject)、[HeadObject 权限要求](https://help.aliyun.com/zh/oss/developer-reference/headobject)、[限制只能通过 HTTPS 访问](https://help.aliyun.com/en/oss/tutorial-use-a-ram-policy-to-allow-a-user-to-access-oss-resources-only-over-https)。

1. **创建自定义权限策略**：RAM 控制台 → 权限管理 → 权限策略 → 创建权限策略 → 脚本编辑。名称建议 `henukit-library-oss-readonly`，内容如下：

   ```json
   {
     "Version": "1",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": ["oss:GetObject", "oss:GetObjectVersion"],
         "Resource": ["acs:oss:*:*:henukit/releases/*"],
         "Condition": {
           "Bool": {
             "acs:SecureTransport": "true"
           }
         }
       }
     ]
   }
   ```

   - `HeadObject` 用的就是 `oss:GetObject` 权限。按 VersionId 下载需要额外的 `oss:GetObjectVersion`。
   - Bucket 使用 SSE-OSS（AES256），不需要 `kms:Decrypt`。
   - 不要加 `oss:ListObjects`、`oss:PutObject`、`oss:DeleteObject`、ACL、Bucket 配置或 `submissions/pending/*` 相关的任何权限。
   - 可以把 Resource 里的第二个 `*` 换成主账号 ID，范围会更窄。
2. **创建专用 RAM 用户**：身份管理 → 用户 → 创建用户。名称建议 `henukit-library-oss-readonly`。访问方式**只勾选** OpenAPI 调用访问（使用永久 AccessKey），**不勾选**控制台访问。
3. **授权**：只给这个用户添加第 1 步的自定义策略。确认它不在任何用户组里，也没有其他直接授权。
4. **不要给这把 AccessKey 设置来源 IP 限制**：下载链接是由用户的浏览器直接访问 OSS 的，限制来源 IP 会让所有下载失败。
5. **创建 AccessKey**：只在确定要启用的那台机器上，按第 3 节把 Secret 写进文件。Secret 只显示一次。不要保存 CSV，也不要截图或转发。记下 AccessKey ID（它不是密钥）和创建日期，用于轮换。
6. **（推荐）开启 OSS 访问日志或操作审计**，以便发现异常读取。

## 3. 在目标机器上放置密钥文件

Library 容器以 distroless `nonroot` 用户（UID/GID `65532`）运行。密钥文件必须是普通文件，不能是符号链接，属主是 `65532:65532`，权限正好是 `0400`，大小不超过 1 KiB。权限更宽，或者文件缺失、格式不对时，Library 会拒绝启动。

```bash
sudo install -d -o root -g root -m 0755 /etc/henukit
sudo install -o 65532 -g 65532 -m 0600 /dev/null /etc/henukit/library-oss-access-key
sudoedit /etc/henukit/library-oss-access-key     # 用编辑器写入，不要用 echo 把 Secret 留在 shell 历史里
sudo chmod 0400 /etc/henukit/library-oss-access-key
sudo stat -c '%u:%g %a %s' /etc/henukit/library-oss-access-key   # 期望：65532:65532 400 <字节数>
```

文件内容只有两行，顺序不限：

```text
access_key_id=<AccessKey ID>
access_key_secret=<AccessKey Secret>
```

不要把这两个值写进 `.env`、Compose 文件、systemd unit、镜像、仓库或任何日志。

## 4. 启用（只在决定迁移的那台机器上）

自动发布（`deploy-henukit-artifact.sh` 和自动部署调度器）只使用 `docker-compose.henukit.release.yml`，**不会带上本节的 overlay**。一旦自动发布重建了 Library，Library 会退回 ECS 角色，在 ECS 之外所有下载都会失败。所以在发布流程支持这个 overlay 之前，这台机器上不能启用 Library 的无人值守自动发布。

1. 在 env 文件里保留 `LIBRARY_OSS_ECS_RAM_ROLE`，因为发布用的 Compose 文件要求它非空；overlay 会在容器内把它清空。然后加一行文件路径（这是路径，不是密钥）：

   ```text
   LIBRARY_OSS_ACCESS_KEY_HOST_FILE=/etc/henukit/library-oss-access-key
   ```
2. 从与当前发布 SHA 相同的源码里取出 `docker-compose.henukit.library-oss-access-key.yml`，放到运行目录旁边，然后只重建 Library：

   ```bash
   docker compose --env-file <env-file> \
     -f <runtime>/docker-compose.henukit.release.yml \
     -f <runtime>/docker-compose.henukit.library-oss-access-key.yml \
     up -d --no-deps library
   ```

   overlay 会把文件只读挂载到 `/run/secrets/library-oss-access-key`，设置 `LIBRARY_OSS_ACCESS_KEY_FILE`，并把服务端请求的 endpoint 改为 `https://oss-cn-beijing.aliyuncs.com`。仍然只用 HTTPS，下载链接的 host 校验不变。
3. 确认启动日志里有这一行，并且没有其他 OSS 错误：

   ```text
   Library OSS credentials: read-only RAM user AccessKey file (ADR-0063); submission staging is disabled, ...
   ```

## 5. 验收

- 用一份已发布资料的 ID，经 Portal 的正式入口请求下载，只记录状态码和跳转的 host，不要把完整的跳转地址贴到任何地方（里面有 AccessKey ID 和签名）：

  ```bash
  curl -sS -o /dev/null -D - "https://<站点>/api/v1/library/materials/<material_id>/download" \
    | awk 'NR==1{print $2} tolower($1)=="location:"{split($2,u,"/"); print u[3]}'
  ```

  期望两行输出：`303` 和 `henukit.oss-cn-beijing.aliyuncs.com`。
- 用浏览器真实下载这份资料，把字节数和 SHA-256 与封存证据比对（ADR-0031）。
- 确认 Portal 发起资料投稿时得到失败提示，Library 返回 `503`。这是只读模式下的预期行为。

## 6. 轮换（至少每 90 天一次，怀疑泄露时立即轮换）

1. 在 RAM 控制台给同一个用户创建第二把 AccessKey。
2. 在目标机器上按第 3 节写一个新文件，属主和权限同上，然后用 `mv` 原子替换旧文件。
3. 按第 4 节第 2 步重启 Library，再按第 5 节验收。
4. 确认新密钥生效后，先禁用旧 AccessKey，观察一段时间，再删除。

## 7. 撤销

1. 在 RAM 控制台禁用这把 AccessKey，然后删除。禁用后，用它签发的下载链接全部失效。
2. 删除机器上的密钥文件，然后用另一种已获批准的凭证重启 Library，或者先停掉 Library。在此之前资料下载不可用。
3. 不再需要这个例外时，删除 RAM 用户和自定义策略。

## 8. 回到 ECS 角色

仍在 ECS 上运行时：不带 overlay，按正常发布流程重建 Library 即可（env 文件里的 `LIBRARY_OSS_ECS_RAM_ROLE` 和内网 endpoint 保持原值）。

## 9. 尚不支持、需要后续处理的事项

- 发布制品和自动部署还不包含这个 overlay。
- root 激活包装脚本和 `scripts/ops/activate-henukit-materials.mjs` 只传 ECS 角色，离开 ECS 后无法激活新的资料 release。
- `materials-oss-release` 和 `materials-oss-canary` 只能在 ECS 上运行，需要写权限。
- 投稿暂存需要 `submissions/pending/*` 的读写权限，在只读模式下保持关闭。
- 长期方向是改用 STS `AssumeRoleWithOIDC` 或 `AssumeRole` 取得临时凭证，然后撤销本例外（见 ADR-0063）。
