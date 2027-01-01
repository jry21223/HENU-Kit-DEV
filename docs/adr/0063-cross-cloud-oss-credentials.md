# 0063 跨云访问私有资料桶

迁出阿里云 ECS 后，Library 和发布命令不能依赖实例元数据或北京内网。保留 ADR-0031 的下载边界、对象版本校验和匿名拒绝检查。桶仍为 `henukit`，区域仍为 `cn-beijing`。签名 URL 只允许北京公网 HTTPS，服务端请求可选同一公网端点或原北京内网端点。

## 身份与配置

每个用途优先读取指定的绝对路径。文件必须为普通文件，权限恰为 `0400`，最多 4096 字节。第一行为 AccessKey ID，第二行为 AccessKey Secret，使用 LF 分行，可有末尾换行。禁止空白、注释和环境变量赋值语法。不要把文件放入仓库、镜像或日志。文件无效即失败。未指定文件时使用原 ECS RAM Role，继续禁用 IMDSv1。

| 用途 | 文件变量 | ECS 回退与权限范围 |
| --- | --- | --- |
| 下载、封面读取、封面原件 | `LIBRARY_OSS_ACCESS_KEY_FILE` | `LIBRARY_OSS_ECS_RAM_ROLE`，仅读取 releases 和 covers |
| 投稿、封面试点 | `LIBRARY_OSS_WRITE_ACCESS_KEY_FILE` | 同一 ECS 角色。静态身份须独立，按投稿及封面前缀限制读写，列举和清理限封面暂存区 |
| 发布与 canary | `HENUKIT_MATERIALS_OSS_ACCESS_KEY_FILE` | `HENUKIT_MATERIALS_OSS_RAM_ROLE`，限桶属性检查及发布对象的写入与校验 |
| 激活 | `HENUKIT_MATERIALS_OSS_ACCESS_KEY_FILE` | `LIBRARY_OSS_ECS_RAM_ROLE`，激活独立配置中使用仅能校验发布对象的身份 |

跨云运行时将 `LIBRARY_OSS_INTERNAL_ENDPOINT` 和 `LIBRARY_OSS_PUBLIC_ENDPOINT` 均设为 `https://oss-cn-beijing.aliyuncs.com`，清空 ECS 角色，设置两个不同的宿主机文件路径。文件属主须匹配 Library 容器用户（当前 distroless nonroot，UID 65532）。Compose 只向 Library 只读挂载，未配置时挂载 /dev/null 且容器路径变量为空。无写身份时不提供投稿与封面写入。Library 与 Portal Gateway 同时设置 `LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED=1` 才启用无临时令牌的下载和封面授权。网关无需密钥。普通下载保留 V4，封面另接受静态 V1。两端均检查有效期不超过 60 秒，OSS 验证签名。

发布与激活分别在各自的 root 管理配置中指定 root 所有的密钥文件，并设置 `HENUKIT_MATERIALS_OSS_ENDPOINT=oss-cn-beijing.aliyuncs.com`（无协议）。删除对应角色行。密钥内容不进入命令行和环境。轮换时替换文件并重建 Library 容器，命令在下次执行时重读。回退 ECS 时恢复原角色和内网端点，移除文件变量并关闭静态授权开关。无需数据库迁移。
