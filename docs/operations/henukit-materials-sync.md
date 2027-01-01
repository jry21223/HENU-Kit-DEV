# HENU Kit 资料库同步（HENU-Final-Review → henukit.cn）

仓库能力不等于生产已启用。以下是 #306 唯一受支持的生产路径；启用 watcher 前仍须完成
主机配置、Nginx 检查、数据库 schema 预检和受控 smoke。

## 正常入口与信任边界

| 边界 | 固定值 |
| --- | --- |
| Webhook URL | `https://henukit.cn/webhooks/materials` |
| Listener | `henukit-materials-webhook.service`，`127.0.0.1:10088` |
| Secret | systemd credential `/etc/henukit-deploy/materials-webhook-secret` |
| Queue | `/var/lib/henukit-materials-webhook` latest-arrival：最多一个 running、一个 waiting |
| Runner | `henukit-materials-runner.service`（root、固定 orchestrator） |
| Runner control | `/usr/local/libexec/henukit/henukit-materials-control run`（领取队列前取得共同锁） |
| Public root | `/opt/henukit-materials/public` |
| Sealed root | `/opt/henukit-materials/sealed` |

本轮产品边界是 **OSS 原文件下载 only**：prepare/seal/activate 不调用 Python、LibreOffice 或
Slides converter，不生成在线预览页。`slides/` 必须为空，`derived-inventory.json` 必须是空
`assets`；Library owner snapshot 不保存任何在线预览字段。Portal 详情页只导航到同源 owner façade
`/api/v1/library/materials/<id>/download`；Gateway 从 Library 获取最长 60 秒、固定 OSS public
host 的 grant 后返回 `303`。浏览器页面不接收、不保存也不拼接 OSS URL，不提供任何资料的
在线 reader、Slides viewer、“立即阅读”或“免费试读”。旧 `/library/read/<id>` 与
`/library/slides/<id>` 路由只重定向回资料详情。

接收器以 `henukit-deploy` 运行，恒定时间校验 GitHub HMAC，并只接受配置仓库与目标 ref。
root runner 不接受 payload 指定命令、路径或数据库：它核对 root-owned 配置和 webhook
携带的 exact SHA 后，将准备步骤降权给 `henukit-deploy`，再依次 seal、完整 OSS publish 和
Library owner activate。不要运行退休的
`sync-henukit-materials.sh` 或 `henukit-materials-sync.sh`，也不要建立第二套 webhook/service。

准备阶段的 detached checkout 与 reviewed-asset mirror 只是临时校验字节，不是审计或恢复依据。
非特权 prepare wrapper 在成功和失败路径都会删除本次 exact direct-child
`.attempt.<10 位字母数字>`，确认删除后才向 root runner 返回 locator；清理失败必须阻断 seal、
OSS publish 和 Library activation。C0 仍按 authenticated SHA 独立拉取并校验源仓库，sealed
`.audit` 只保留 locator 与 release/receipt 的相关性。因此 runner 空闲时
`/var/lib/henukit-materials-webhook/candidates` 应为空。

### 资料准备对照（仅证据，不发布）

审核员可以把获准节点产生的 `remote-prepared` evidence 与云端原流程产生的
`cloud-original` evidence 交给 `scripts/ops/compare-henukit-materials.mjs`。两份证据都必须
绑定同一 repository、完整 `refs/heads/...`、精确 SHA 和 manifest SHA-256，并记录各自独立拉取
的网络字节与临时磁盘字节；清单逐项核对路径、字节、SHA-256、资料类型、隐私级别和教材许可。
ref 漂移、漏项、多项、异常/重复路径、相同内容换路径或摘要变化都会拒绝或列入差异清单。

比较器只读取 JSON 证据并输出 `materials-preparation-comparison`，明确记录云端仍需独立重拉
和复核，且 `formal_publish_requested`、`activation_requested` 均为 `false`。它不接收候选目录，
不读产品数据库或发布锁，也不调用 seal、OSS publish、activate；因此云端独立校验、正式发布
和既有 previous-receipt rollback 边界保持不变。对照结果不是发布凭证，必须由现有云端 prepare →
seal → complete OSS publish → activate 流程重新核验。

### 受控准备结果接驳（默认关闭，仅隔离验证）

隔离环境可通过 `services/deploy-webhook/internal/prepbridge` 与
`scripts/ops/intake-henukit-materials-preparation.mjs` 验证以受控准备证据替代无特权准备步骤
（见草案 `docs/adr/0062-controlled-materials-preparation-intake.md`）：

- **默认关闭与获准样本**：试验路径默认关闭（Node 接驳脚本需显式同时传入
  `--enable-experimental-remote-prep` 与 `HENUKIT_EXPERIMENTAL_CONTROLLED_REMOTE_PREP=1`，
  Go 协调器 `Config.Enabled` 默认为 `false`）；未启用时保持原云端 `prepare-henukit-materials.mjs`
  链路完全不变。生产已签名 runtime 与配置文件不作改动。
- **真实交付对账与互斥**：桥接只接受经 GitHub HMAC 验签并进入 `materials-latest-arrival`
  队列的真实 delivery（保留一运行一等待及 `superseded/` 终态），断电恢复不伪造交付；存在未决
  `admin-resync/active` 或 `--admin-request` 时拒绝进入试验路径。
- **无全局锁等待与按代次收回**：协调器不持有 `/opt/henukit-materials/orchestration.lock` 等待
  远端节点；节点离线或回执过期时立即递增 `routing_generation` 并收回准备权，此后只允许云端原路径
  接管，旧代次迟到回执被拒绝。
- **严校验与独立封存激活**：接驳端严格拒绝未知字段（含候选目录路径与消息指定的发布目标）、
  摘要篡改、越界/重复路径、非获准节点或样本、来源/ref/SHA/manifest 漂移与未通过的 `#738` 对照报告。
  通过后仅产出受限 `.attempt.<10 位字母数字>` 关联句柄；正式 `seal-henukit-materials.mjs`
  仍独立拉取固定源，`materialsoss.PublishRelease` 写齐 `release-commit.json` 精确版本后才允许
  `activate-henukit-materials.mjs` 与 Library owner 激活（仅有单对象回执或旧 ref 时保持原活动目录）。
- **切换中断保护与前向回滚验证（#740）**：当 `public/.maintenance` 或
  `public/activation-journal.json` 存在未决切换恢复标记时，配置了 `PublicRoot` 的 Go 协调器
  （返回 `ErrActivationRecoveryPending`）与传入 `--public-root` 的接驳脚本均 fail-closed，
  保留维护围栏和 journal 不变，禁止切换其他目标或对 `materials-latest-arrival` 执行通用重试；
  发布者必须按原激活手册以同一 `release_id` 和 `receipt_sha256` 恢复。隔离回归验证
  （`scripts/ops/tests/materials-switch-interruption-rollback.test.mjs`、
  `services/deploy-webhook/internal/prepbridge/interruption_rollback_test.go` 与
  `services/library/activation_recovery_test.go`）覆盖：维护前拒绝（数据库不可达、跨挂载
  `EXDEV`、超过 1,000 份、超过 500 份且编码响应超 4 MiB、部分 OSS 回执）及合规边界样本
  （0 / 509 / 1,000 份）；Library 可能已提交时丢响应后的同身份恢复与目录/静态树/指针/计数/
  原件摘要/审计六维对账；以及保留上一版本的前向回滚与再恢复期间，投稿贡献净额随在架状态变化、
  原赛季保持不变、重复与乱序回调不重发首次发布通知、未审核投稿不计分且历史 OSS 对象与回执不删除。

## 启用前

1. 只使用 `docs/operations/henukit-artifact-deployment.md` 的正式流程部署签名 runtime；生产侧
   `scripts/ops/deploy-henukit-artifact.sh` 会在验签和 SHA-256 校验后调用 artifact 内的
   `materials-runtime/install.sh`，以预构建 Linux/amd64 binary-only 方式安装 wrapper、unit 和
   Library activation binary。禁止运行已退休的 `install.sh --enable-materials-sync`，也不得在生产执行
   `go build`、Python、`python3-pptx`、LibreOffice 或 Slides converter。
2. 核对 `/etc/henukit-deploy/materials-seal.env` 的 repository 和 ref 与
   `materials-webhook.env` 一致。精确 SHA 只能来自已验签并入队的 push 事件；配置中没有
   可人工漂移的 `HENUKIT_MATERIALS_SOURCE_SHA`。
3. `materials-activate.env` 只保留 sealed/public/OSS audit/activation staging 路径、Library
   数据库 URL 与 Library OSS RAM role；不得恢复 Study importer、psql service 或 legacy inventory。
   public root 必须是宿主的 `/opt/henukit-materials/public`，不是容器内 `/srv/materials`。
4. 验证配置均为 root-owned、不可被 group/other 写；secret 为 `root:root 0400`。
5. 安装 `infra/nginx/henukit.conf.example`，运行 `nginx -t`。Compose 只读挂载 public root
   到 `/srv/materials`，仅用于 Library API 激活维护围栏；Nginx 对所有 `/materials/**`（包括
   release-prefixed 和 legacy URL）固定返回 no-store `404`，不得映射或回退到本地文件。
6. 先保持 `henukit-materials-webhook.path` disabled；完成 Library schema 核验、备份和回滚演练后
   才 `systemctl enable --now henukit-materials-webhook.path`。
7. 按 manifest 中非待复核资料的 `bytes` 总和核对磁盘峰值；prepare 与 seal 都会独立拉取并
   校验 exact SHA，且激活前必须同时保留上一 sealed/public release。若 idle candidate root
   存在旧 `.attempt.*`，先保持 path/runner 停用，证明没有 running event、进程或打开文件，
   再只以 `henukit-deploy` 身份删除已核对的 direct child。不得删除 candidate root、queue、
   processed/failed、sealed `.audit`、`ACTIVE_RELEASE`、journal、fence 或当前 public release。
8. `henukit-materials-runner.service` 必须保留 `NoNewPrivileges=yes`、`PrivateDevices=yes` 和
   `RestrictSUIDSGID=yes`，同时不能声明 `User=root`。system service 未声明 `User` 时本就默认
   以 root 启动；生产 systemd 在显式 `User=root` 与 `PrivateDevices` 的 seccomp hardening 组合
   下会在 `ExecStart` 前从 effective/permitted capability 中移除 `CAP_SETUID`，而
   `NoNewPrivileges` 会正确阻止后续 `exec` 重新取得该 capability。固定 orchestrator 因此无法
   通过 `runuser` 单向降权执行 prepare，并在 Git、OSS 与数据库操作之前以 `EPERM` 失败。
   `Group=root` 也按默认身份省略，但它不是该 capability drop 的必要条件。CI 必须安装真实 unit
   并执行一次 root 到 `henukit-deploy` 的 UID 转换，不能只静态检查 unit 文本。receiver 仍保留
   自己的完整非特权沙箱。

## 激活、故障恢复与维护围栏

激活持有 `/run/henukit-materials-activate.lock`。它先创建
`/opt/henukit-materials/public/.maintenance`；此时 Portal Library API 与 Console Library API
返回 503，而 Nginx 对 `/materials/**` 仍始终返回 no-store 404。随后
`activation-journal.json` 依次记录：

1. `prepared`：目标 release 的文件和目录已校验并持久化；
2. `static_switched`：`current` 已指向目标公开树；
3. `library_running`：Library owner 事务结果可能未知；
4. `library_committed`：Library owner catalog 已原子提交；
5. 写入 `ACTIVE_RELEASE`，删除 journal，最后删除 fence。

`prepared` 或 `static_switched` 阶段失败会恢复旧 pointer/marker。`library_running` 结果未知时
保持 503，并只允许用同一 release ID 和 receipt digest 重试；Library activation 按 release
identity 幂等收敛。历史 `database_running` journal 不会恢复已退役 Study importer，必须保持
围栏并人工核对；历史 `database_committed` 只允许完成 marker。不要手工删除 fence、journal 或修改
`current`，否则会丢失恢复依据。

围栏之前的安装步骤不复制资料字节：激活脚本把 sealed 资产流式读取并校验一遍，再硬链接到
`public/releases/<release-id>`，安装树与 sealed release 共用同一份文件。因此：

- `sealed` 与 `public` 必须位于同一个文件系统挂载点。分开挂载时激活在围栏之前失败，不会退回整份复制。
- 不要直接修改或 chmod `public/releases` 下的文件，这会同时改动 sealed release。
- 回退到旧版脚本安装的 release（整份副本）时，脚本会逐个换成已校验 sealed 文件的硬链接，不再重读副本。
- 上次激活在安装途中被杀留下的 stage 目录（`public/releases/` 下名为 `.incoming.` 加 6 位字母或数字的
  真实目录），由下一次激活在持有激活锁且没有 journal 时自动清理；存在 journal 时保留。其他名称的条目和
  符号链接一律不动。

在 `ACTIVE_RELEASE` 写入且 `activation-journal.json` 与 `.maintenance` 均已删除后，激活脚本会
自动执行旧 release 轮转清理（keep-2 保留策略）：

- **清理范围**：在 `/opt/henukit-materials/sealed` 与 `/opt/henukit-materials/public/releases`
  中，删除保留集合之外**所有**匹配 `^[a-f0-9]{40}-[a-f0-9]{16}$` 的目录——这**包括已封存但尚未激活的
  sealed release**（例如 `henukit-materials-publish-oss` 产出的 canary release，或因 OSS publish
  失败等待重试的 release）。
- **保留集合与同版本重放**：保留集合仅包含**本次激活的 release ID** 与**激活前 `ACTIVE_RELEASE`
  记录的 release（恢复 journal 时取其中记录的 `previous_release`）**（仅当非空且符合 release
  格式时加入），绝不按文件系统 `mtime` 判断。若两者相同（同版本重放，无论是否经由 journal 恢复），
  本次激活不删除任何 release，以确保既有的上一个可回退版本不被误删。
- **单步回退约束与排障前置动作**：系统最多只保留一个可回退版本；更早的 release 一旦被删除即无法再次
  激活，且 `admin resync` 只接受当前上游 `main` 的最新 SHA。因此，在触发任何其他激活之前，必须先
  保存待重试发布或 canary sealed release 的诊断证据。
- **权限与安全边界**：删除只读安装树前只递归恢复真实目录的属主写/执行权限，不改文件权限（安装树与
  sealed release 共用文件），也不跟随符号链接。绝不触碰或删除 `.audit`、`ACTIVE_RELEASE`、`current`、`retired/`、
  任何非 release 命名条目或符号链接（遇到匹配命名的符号链接会向 `stderr` 输出警告并跳过）。
- **失败行为**：清理属于 best-effort；任何权限或 I/O 失败只向 `stderr` 输出结构化警告并保持退出码
  `0`，不会回滚已提交的激活、不会重新创建 `.maintenance` 围栏，也不会导致上线失败。

若 runner 在 prepare 开始前因 unit/sandbox 故障退出，latest-arrival Store 会把原事件及错误
保留到 `failed/`，不会把它伪装成成功。修复并部署 unit 后，保持 path 停用，确认
queue/running 为空、HENU-Final `main` 仍是该 exact SHA，随后只在 GitHub 仓库 Webhooks 的
原 push delivery 上执行 **Redeliver**。GitHub 重投会保留原 `X-GitHub-Delivery` 并重新携带
有效 HMAC；failed 记录不参与 receiver dedupe，因此同一真实事件可重新入队且原失败审计仍
保留。不得运行 generic `retry`、复制/编辑 queue JSON、删除 failed marker、伪造 webhook，
也不得用空提交代替真实重投。重投到达后、重新启用 path 前，必须确认 receiver 返回
`queued=true`、`duplicate=false`，queue latest 仍是该 exact delivery GUID 与 SHA，并再次确认
HENU-Final `main` 仍是同一 SHA；任一项不一致都保持 path 停用并人工核对。启用后继续核对
runner 日志中的 delivery 与 SHA。

### 原投递超过 GitHub 重投窗口

ADR-0048 提供独立的 root 管理员恢复边界；它不是 GitHub delivery，也不向 webhook
queue 写入任何内容。只能在该变更完成评审、合并 current main、构建签名 runtime 并按正式
发布流程安装后使用。不要在生产复制未合并的脚本作为临时入口。

1. 记录 current/previous release、receipt、服务健康和可回退版本；使用已有发布流程获取
   新的 Library 数据库备份并验证归档可读。需要磁盘操作时另保留可恢复的系统盘备份。
2. 确认 runner MainPID 为 0，才停用 `henukit-materials-webhook.path`，不得停止正在发布的
   runner。确认 running、waiting、candidate、fence 和 journal 为空。保留 receiver 和失败审计。
3. 从真实上游核对完整 source SHA 和 manifest SHA256，审核公开/待复核边界。生成一个新的
   请求 UUID。operator 是说明性标签；请求另记录实际 OS UID，标签不是认证依据。
4. 运行只读预检，核对 public/review 数量、manifest、磁盘峰值与 previous receipt：

   ```bash
   sudo /usr/local/libexec/henukit/henukit-materials-control resync \
     --sha <approved-current-materials-main-sha> \
     --manifest-sha256 <approved-full-manifest-sha256> \
     --request-id <new-lowercase-v4-uuid> \
     --operator <operator-label> --reason 'recover expired materials delivery' \
     --preflight
   ```

   用相同参数把 `--preflight` 改为 `--execute` 才执行已批准的同步。入口重做预检，固定
   prepare → seal → complete OSS publish → activate 顺序，并在首次 Put 前核对完整 manifest
   摘要。请求及阶段凭据位于 `/opt/henukit-materials/admin-resync/<uuid>`，不覆盖旧请求。
   成功后仍须完成本 runbook 的生产下载、两侧 API、数量和 audit 验收。
5. 控制命令与正常 runner 共同持有 `/opt/henukit-materials/orchestration.lock`。失败或崩溃
   保留 `admin-resync/active`；正常 runner 在领取真实事件前拒绝运行。不得删 active 文件
   或换 UUID 绕过未决请求。
6. 核对已封存 receipt、完整 OSS commit、数据库、marker、fence/journal 后，使用正式收敛：

   ```bash
   sudo /usr/local/libexec/henukit/henukit-materials-control reconcile \
     --request-id <pending-uuid> --outcome finish \
     --operator <operator-label> --reason 'complete the approved sealed release' \
     --preflight
   ```

   相同参数改为 `--execute`；`finish` 只重新激活该请求已封存的精确 release/receipt。
   `--outcome rollback` 则通过同一完整 activator 恢复请求中捕获的 previous release/receipt。
   Library 结果未知时仍遵循同 release/digest journal 门禁，不能以 rollback 强行覆盖。
   请求会写不可覆盖的 resolution 后才解除 active；若只在解除前崩溃，重跑同一收敛仅验证
   并完成解除，不再次激活。收敛允许新的真实 waiting 事件保留在队列，绝不编辑或领取它。
7. 核对真实 waiting 事件及当前上游版本，再恢复此前批准的 watcher 状态。

恢复机制不新增 HTTP 入口、账号、凭据、RAM/IAM 权限、ACL、自动快照或购买项。runtime
回滚按 artifact runbook 恢复旧 unit/脚本；若旧 runtime 没有新 control/helper，另按其
“candidate 新建文件”规则核对这两个目标。保留 admin 审计和稳定 lock inode，不用删除它们
掩盖失败。GitHub 超期规则见
<https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/redelivering-webhooks>。

激活前必须验证 sealed receipt 的 `slides.status` 为 `disabled`，派生目录为空且 canonical
digest 等于空列表；任一派生预览资产、converter 参数或旧 `--slides-dir` 参数都必须失败关闭。
这不是“转换失败后降级”，而是明确不提供在线预览的发布契约。

固定 orchestrator 的成功顺序必须是 prepare → seal → complete OSS release publish → activate。
complete publisher 只有在所有声明对象均已 Put、按固定版本重新读取并核对 bytes/SHA-256 后，才会
原子写入 `oss-audit/<release-id>/release-commit.json`；activate 必须以该 commit 构建 Library
bundle。publisher stdout 只返回固定长度的 commit attestation，不返回完整 assets；逐对象版本清单
只保存在 root-owned `release-commit.json`。publisher 缺失、退出失败或 commit 不存在时必须停在
public pointer、maintenance fence 和 Library transaction 之前，不得把 seal 成功误当成可激活。

Catalog 的 `object_key` 带不可变 release/receipt/SHA 前缀并绑定精确 OSS VersionId，因此浏览器
的一天缓存不会把旧文件伪装成新 catalog 内容。Library 数据库 URL 和 OSS RAM role 只从
root-owned activation 配置传给固定 Library activator；不得出现在调用参数或日志中。

## 显式 rollback

Rollback 是把上一个仍保留的 sealed release 再做一次完整激活，而不是单独回退文件（自动 keep-2
保留策略仅保留当前激活版本与上一个可回退版本，供本流程使用；非同版本重放的激活成功后会清理保留集合
之外所有匹配 release 命名的目录，包括未激活的 sealed release）：

```bash
sudo /usr/local/libexec/henukit/henukit-materials-activate \
  --release-id <previous-release-id> \
  --receipt-sha256 <previous-sealed-receipt-sha256>
```

该命令使用相同 lock、fence、journal、catalog 事务和恢复规则。执行前必须先确认
`henukit-materials-runner.service` 的 `MainPID` 为 `0` 且 `henukit-materials-webhook.path`
已停用（避免自动 keep-2 清理与正在执行中的新 release 发布竞争 `sealed/<id>`），再核对 previous
release、receipt、数据库备份及当前 `ACTIVE_RELEASE`；完成后同时验证资料 URL、Library API
catalog 和 `ACTIVE_RELEASE`，再恢复 `henukit-materials-webhook.path`。禁止只改 symlink、只跑
SQL 或恢复旧同步脚本。

## 验证

```bash
go test -race -count=1 ./... # cwd: services/deploy-webhook
node --test scripts/ops/tests/deploy-webhook-materials-ci.test.mjs \
  scripts/ops/tests/activate-henukit-materials.test.mjs \
  scripts/ops/tests/henukit-materials-nginx.test.mjs \
  scripts/ops/tests/henukit-materials-orchestrate.test.mjs \
  scripts/ops/tests/henukit-materials-activate-wrapper.test.mjs
docker compose -f docker-compose.henukit.yml config --quiet
docker run --rm \
  -v "$PWD/infra/nginx/henukit.conf.example:/etc/nginx/conf.d/default.conf:ro" \
  nginx:1.27-alpine nginx -t
```

下载 smoke 必须从 Portal 资料详情的同源 download URL 开始，先观察 `303`，只记录重定向的
host、path、TTL/状态而不输出完整 query，再跟随 grant 下载并将 bytes/SHA-256 与 sealed
manifest 对账。同时确认页面没有“浏览幻灯片”动作、旧 slides URL 回到详情页、数据库
active release 的 `library_public_material_snapshots.material_type` 只包含
`handout/exam/slides/exercise/answer/note/textbook`，且本次授权教材以 `textbook` 出现。
直接公开 Bucket/Object URL、在 Portal 注入签名 URL、或用本地 `/materials/` 作为成功证据均不合格。

生产完成证据还必须包含 webhook delivery、queue drain、runner 日志、目标 SHA/release/receipt、
无 fence/journal 残留、真实资料下载、两侧 Library API 和 rollback 演练结果。
