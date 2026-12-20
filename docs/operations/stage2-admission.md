# Stage 2 准入补充与宿主备份

本页补充 #750 的历史评估。合入不自动开启试点。生产不得运行 probe，也不得沿用节点凭据登录 Console。

## 独立的宿主 PostgreSQL 16

QuizCraft 使用宿主机 5432 的 quizcraft_v2，Compose 的 quizcraft 无法代替。先核对 host-gateway、桥接网段、HBA、实际库名、版本和 owner。5432 仅限回环和指定 Docker 网桥，5433 仅回环。不得为测试对公网开放数据库。

在完成变更授权与配置快照后，先把以下文件从已核验的固定版本安装到宿主机，再更新 watcher。系统需有 PG16 工具和 postgres 本机 peer 登录。以下为 root 命令。

```sh
install -d -o root -g root -m 0700 /var/backups/henukit-quizcraft
install -m 0755 scripts/ops/backup-quizcraft-v2.sh /usr/local/sbin/
install -m 0644 scripts/ops/systemd/henukit-quizcraft-backup.{service,timer} /etc/systemd/system/
systemctl daemon-reload
systemctl start henukit-quizcraft-backup.service
systemctl enable --now henukit-quizcraft-backup.timer
systemctl list-timers henukit-quizcraft-backup.timer
```

每日上海时间 03:20 起随机延迟至多 10 分钟。只读事务、5 秒锁等待、私有目录、独占锁、临时目录和原子发布。每次成功后仅清理满 14 天的时间戳目录。失败时检查 systemd 状态、磁盘、身份查询、目录权限和校验，保留上一份成功备份。每次配置了 QUIZCRAFT_V2_DATABASE_URL 的 watcher 备份准备也必须成功调用此服务。原整栈迁移脚本的快照和独立还原对账继续生效。回退先恢复旧 watcher，再禁用 timer，保留备份。

在选定归档目录执行 `sha256sum -c SHA256SUMS`、`pg_restore --list quizcraft_v2.dump`、`pg_restore --exit-on-error --file=/dev/null quizcraft_v2.dump`。只在授权且隔离的 PG16 恢复环境创建全新空库，核实目标后用 `pg_restore --single-transaction --no-owner --no-privileges -d quizcraft_restore_check quizcraft_v2.dump`。按来源快照比对表、行数、序列和关键业务记录，另行恢复角色与授权并验证应用。禁止直接覆盖在线库或将真实归档带入合成测试。单机归档不具备异地容灾能力。

## 节点资格和认证

Platform Core 的 GET /api/v1/internal/platform-nodes/{node_id}/eligibility 按 UUID 与单一 capability 查询，收到心跳超过 30 秒、撤销、暂停、排空、无空位、同节点同能力多进程无法区分时拒绝新领取。已有租约仍需通过所属节点、代次和时效检查。每个节点每种能力只安排一个进程，进程内用 slots 表示并发。

| 用途 | Platform Core 读取凭据 | 调用端 |
|---|---|---|
| cover.render | PLATFORM_COVER_ELIGIBILITY_TOKEN | LIBRARY_NODE_ELIGIBILITY_URL 和 LIBRARY_NODE_ELIGIBILITY_TOKEN |
| quizcraft.precheck.json | PLATFORM_PRECHECK_ELIGIBILITY_TOKEN | QUIZCRAFT_NODE_PRECHECK_ELIGIBILITY_URL 和 QUIZCRAFT_NODE_PRECHECK_ELIGIBILITY_TOKEN |

两项各自使用独立的至少 32 字节 Bearer，只允许读对应能力。禁止复用 Worker、Console 或部署密钥。调用地址用受信内网服务根地址，禁止公开代理该路由。POST /api/v1/platform-nodes/heartbeats 仍要求 Basic、HMAC、有效会话交换与 platform.operations.write。由可信控制面绑定节点和进程 UUID，再代报心跳，每 10 秒一次，最多 20 个进程，预期 202。Worker 自身的服务签名和 X-Node-Id 不能直接代替该授权。当前未配置生产代报器，也未证明共享 Worker 密钥能唯一绑定机器，启用前须补独立节点身份、撤销和隔离验证。

QuizCraft 的 QUIZCRAFT_NODE_PRECHECK_ENABLED 缺省、0 或 false 保持 #741。仅在隔离环境显式设为 1 或 true，同时设置同前缀 CLIENT_ID、KEY_ID、SECRET、ELIGIBILITY_URL、ELIGIBILITY_TOKEN、ALLOWED_BANKS。最后一项按逗号分隔，限 synthetic- 开头的合成题库。不得用真实数据做演练。默认 Compose 不注入这些试点凭据。关闭后重启对应隔离服务，核查节点接口 404，保留本地只读预检。

## 发布证据

先安装受信材料运行时，确认 /opt/henukit-materials/evidence 为 root:root 0755 专用目录，再启动新 prebuilt Library。runner 的 HENUKIT_MATERIALS_EVIDENCE_PROJECTION_FILE 指向该目录下的 projection.json，禁止在旧 EnvironmentFile 中覆盖。仅投影目录以只读方式挂入 Library 的 /run/materials-evidence，LIBRARY_RELEASE_EVIDENCE_PROJECTION_PATH 指向其中的同名文件。不得挂载封存、原始回执、密钥或 webhook 状态目录。替换 JSON 时目录挂载可看见新 inode。投影缺失或写失败不阻塞材料发布。用隔离投递和有权 Console 会话核对 delivery_id、阶段、脱敏、文件更新及未授权拒绝。回退用上一固定版本 runner 和 Library，保留回执及投影。

#748、#749、#750 的双节点断电、切回、预算、浏览器验收和 ADR-0031/0061 例外、ADR-0062 独立审查仍分别执行。合成回执、CI 和单机压测均不能替代剩余证据。
