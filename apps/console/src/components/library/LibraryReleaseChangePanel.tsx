import { LockOutlined, ReloadOutlined, SafetyCertificateOutlined } from "@ant-design/icons";
import { Alert, Button, Card, Descriptions, Drawer, Form, Input, Select, Space, Tag, Typography } from "antd";
import { useEffect, useMemo, useRef, useState } from "react";
import { hasConsoleAccess, useConsole } from "@/lib/console-context";
import { localDateTimeSeconds } from "@/lib/format";
import {
  dryRunReleaseChangeRequest,
  fetchReleaseChangeRequestStatus,
  queueReleaseChangeRequest,
  type ReleaseChangeDryRun,
  type ReleaseChangeOperation,
  type ReleaseChangeRequestInput,
  type ReleaseChangeRequestStatus,
} from "@/lib/release-change-requests";

export interface LibraryReleaseChangePanelProps {
  /** The Stage 4C rollout gate stays false until the root-runner contract is enabled. */
  changeRequestsReady?: boolean;
}

type PanelError = { title: string; description: string };

const RELEASE_ID_PATTERN = /^[a-f0-9]{40}-[a-f0-9]{16}$/;
const SHA256_PATTERN = /^[a-f0-9]{64}$/;
const INITIAL_VALUES: ReleaseChangeRequestInput = {
  operation: "replacement",
  expected_active_release_id: "",
  expected_active_receipt_sha256: "",
  expected_retained_release_id: "",
  expected_retained_receipt_sha256: "",
};

function createIdempotencyKey(): string {
  const randomUUID = globalThis.crypto?.randomUUID;
  if (randomUUID) return randomUUID();
  return `idem_release_${Date.now()}_${Math.random().toString(36).slice(2)}`;
}


function statusMeta(status: ReleaseChangeRequestStatus["status"]): { label: string; color: string } {
  const labels: Record<ReleaseChangeRequestStatus["status"], { label: string; color: string }> = {
    pending: { label: "待根运行器领取", color: "processing" },
    claimed: { label: "根运行器已领取", color: "blue" },
    confirmed: { label: "已完成（待审计回读）", color: "success" },
    conflict: { label: "版本冲突", color: "error" },
    expired: { label: "请求已过期", color: "warning" },
    failed: { label: "根运行器失败", color: "error" },
    needs_reconcile: { label: "需要人工对账", color: "warning" },
    unknown: { label: "结果未知", color: "warning" },
  };
  return labels[status];
}

function completionMeta(result?: ReleaseChangeRequestStatus["completion_result"]): { label: string; color: string } | undefined {
  if (!result) return undefined;
  const labels: Record<NonNullable<ReleaseChangeRequestStatus["completion_result"]>, { label: string; color: string }> = {
    succeeded: { label: "根运行器已返回完成（仍需激活审计回读）", color: "success" },
    failed: { label: "根运行器执行失败", color: "error" },
    conflict: { label: "根运行器发现版本冲突", color: "error" },
    needs_reconcile: { label: "需要人工对账", color: "warning" },
  };
  return labels[result];
}

function errorForResult(result: { state: string; code?: string; message?: string }): PanelError {
  if (result.state === "conflict") {
    return { title: "请求发生冲突", description: result.message || "当前版本或幂等键已发生变化，请重新执行只读校验。" };
  }
  if (result.state === "invalid") {
    return { title: "请求内容无效", description: result.message || "请检查版本 ID 和 64 位 SHA-256 回执摘要。" };
  }
  if (result.state === "denied") {
    return { title: "没有资料库审核权限", description: "需要 library.review 权限和 Library 产品 Scope。" };
  }
  if (result.state === "signed_out") {
    return { title: "登录已过期", description: "请重新登录 Console 后再试。" };
  }
  return { title: "暂时无法读取请求结果", description: result.message || "请稍后重试。" };
}

function ReleaseIdentityDescriptions({ data }: { data: Partial<ReleaseChangeRequestInput> }) {
  return (
    <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
      <Descriptions.Item label="活动版本 ID">
        <span className="console-code-chip" title={data.expected_active_release_id}>{data.expected_active_release_id ?? "—"}</span>
      </Descriptions.Item>
      <Descriptions.Item label="活动版本回执 SHA-256">
        <span className="console-code-chip" title={data.expected_active_receipt_sha256}>{data.expected_active_receipt_sha256 ?? "—"}</span>
      </Descriptions.Item>
      <Descriptions.Item label="保留版本 ID">
        <span className="console-code-chip" title={data.expected_retained_release_id}>{data.expected_retained_release_id ?? "—"}</span>
      </Descriptions.Item>
      <Descriptions.Item label="保留版本回执 SHA-256">
        <span className="console-code-chip" title={data.expected_retained_receipt_sha256}>{data.expected_retained_receipt_sha256 ?? "—"}</span>
      </Descriptions.Item>
    </Descriptions>
  );
}

export function LibraryReleaseChangePanel({ changeRequestsReady = false }: LibraryReleaseChangePanelProps) {
  const { authState, permissions, scopes } = useConsole();
  const canReview = authState === "authenticated" && hasConsoleAccess(permissions, scopes, "library.review", "library");
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [dryRun, setDryRun] = useState<ReleaseChangeDryRun>();
  const [input, setInput] = useState<ReleaseChangeRequestInput>();
  const [status, setStatus] = useState<ReleaseChangeRequestStatus>();
  const [idempotencyKey, setIdempotencyKey] = useState("");
  const [error, setError] = useState<PanelError>();
  const [requestID, setRequestID] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const expiresAt = dryRun?.confirmation_expires_at ? new Date(dryRun.confirmation_expires_at).getTime() : undefined;
  const tokenExpired = expiresAt !== undefined && expiresAt <= now;
  const tokenUsable = Boolean(dryRun?.ready && dryRun.all_match && dryRun.confirmation_token && !tokenExpired);
  const remaining = expiresAt === undefined ? undefined : Math.max(0, Math.ceil((expiresAt - now) / 1000));
  useEffect(() => {
    if (!expiresAt || expiresAt <= Date.now()) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [expiresAt]);

  const formInitialValues = useMemo(() => INITIAL_VALUES, []);

  if (!canReview) {
    return (
      <Card size="small" title={<Space><LockOutlined /><span>版本替换与恢复请求</span><Tag color="default">审核权限受限</Tag></Space>}>
        <Alert
          type="info"
          showIcon
          title="需要 library.review 权限"
          description="当前页面保持只读，不读取或排队版本变更请求。"
        />
      </Card>
    );
  }

  const runDryRun = async (values: ReleaseChangeRequestInput) => {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    setStatus(undefined);
    setIdempotencyKey("");
    setRequestID("");
    setInput(values);
    setDryRun(undefined);
    const result = await dryRunReleaseChangeRequest(values);
    if (!mountedRef.current) return;
    setBusy(false);
    if (result.state === "authenticated") {
      setDryRun(result.data);
      setNow(Date.now());
      return;
    }
    setError(errorForResult(result));
  };

  const queueRequest = async () => {
    if (!input || !dryRun?.confirmation_token || !tokenUsable || !changeRequestsReady || busy) return;
    const key = idempotencyKey || createIdempotencyKey();
    setIdempotencyKey(key);
    setBusy(true);
    setError(undefined);
    const result = await queueReleaseChangeRequest({ ...input, confirmation_token: dryRun.confirmation_token }, key);
    if (!mountedRef.current) return;
    setBusy(false);
    if (result.state === "authenticated") {
      setStatus(result.data);
      setRequestID(result.data.request_id ?? "");
      return;
    }
    setError(errorForResult(result));
  };

  const refreshStatus = async (id = requestID) => {
    if (!id.trim() || busy) return;
    setBusy(true);
    setError(undefined);
    const result = await fetchReleaseChangeRequestStatus(id.trim());
    if (!mountedRef.current) return;
    setBusy(false);
    if (result.state === "authenticated") setStatus(result.data);
    else setError(errorForResult(result));
  };

  const dryRunReady = tokenUsable && dryRun?.retained_release_present;
  const operationLabel: Record<ReleaseChangeOperation, string> = { replacement: "替换活动版本", restore: "恢复保留版本" };

  return (
    <Card
      size="small"
      title={<Space wrap><SafetyCertificateOutlined /><span>版本替换与恢复请求</span><Tag color="blue">只读校验 / 受控排队</Tag></Space>}
      extra={<Button type="primary" onClick={() => { setError(undefined); setOpen(true); }}>打开请求表单</Button>}
    >
      <Space orientation="vertical" size={12} style={{ width: "100%" }}>
        <Alert
          type={changeRequestsReady ? "info" : "warning"}
          showIcon
          title={changeRequestsReady ? "受控请求队列已启用" : "change_requests_ready=false"}
          description={changeRequestsReady
            ? "可在只读校验通过后提交请求。请求只进入受控 root runner 队列，不执行版本激活。"
            : "当前仅允许读取精确版本身份并执行 dry-run，排队按钮保持禁用。不会执行版本替换、恢复或激活。"}
        />
        {status && (
          <Card size="small" styles={{ body: { padding: 12 } }} title={<Space wrap><span>请求状态</span><Tag color={statusMeta(status.status).color}>{statusMeta(status.status).label}</Tag></Space>}>
            <Space orientation="vertical" size={10} style={{ width: "100%" }}>
              <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
                <Descriptions.Item label="请求 ID"><span className="console-code-chip">{status.request_id ?? "未知"}</span></Descriptions.Item>
                <Descriptions.Item label="操作">{status.operation ? operationLabel[status.operation] : "未知"}</Descriptions.Item>
                <Descriptions.Item label="根运行器状态"><Tag color={statusMeta(status.status).color}>{statusMeta(status.status).label}</Tag></Descriptions.Item>
                <Descriptions.Item label="幂等键"><span className="console-code-chip">{idempotencyKey || "未记录"}</span></Descriptions.Item>
                <Descriptions.Item label="创建时间">{localDateTimeSeconds(status.created_at)}</Descriptions.Item>
                <Descriptions.Item label="过期时间">{localDateTimeSeconds(status.expires_at)}</Descriptions.Item>
                {status.claimed_at && <Descriptions.Item label="领取时间">{localDateTimeSeconds(status.claimed_at)}</Descriptions.Item>}
                {status.completed_at && <Descriptions.Item label="完成时间">{localDateTimeSeconds(status.completed_at)}</Descriptions.Item>}
              </Descriptions>
              {completionMeta(status.completion_result) && <Alert type={completionMeta(status.completion_result)?.color === "success" ? "success" : "warning"} showIcon title={completionMeta(status.completion_result)?.label} description={status.completion_reason || "请继续以只读审计回读确认最终版本事实。"} />}
              <ReleaseIdentityDescriptions data={status} />
              <Space wrap>
                <Input aria-label="请求 ID" value={requestID} onChange={(event) => setRequestID(event.target.value)} placeholder="输入 request_id 查询" style={{ width: 260, maxWidth: "100%" }} />
                <Button icon={<ReloadOutlined />} loading={busy} onClick={() => void refreshStatus()}>刷新请求状态</Button>
              </Space>
            </Space>
          </Card>
        )}
      </Space>

      <Drawer
        open={open}
        title="版本替换与恢复请求（只读校验）"
        onClose={busy ? undefined : () => setOpen(false)}
        size="default"
        styles={{ wrapper: { maxWidth: "100vw" } }}
        footer={
          <div className="console-release-change-actions">
            <Button htmlType="submit" form="release-change-dry-run-form" type="primary" loading={busy}>执行只读 dry-run</Button>
            <Button onClick={() => void queueRequest()} disabled={!dryRunReady || !changeRequestsReady || busy} loading={busy}>
              {changeRequestsReady ? "排入 root runner 队列" : "队列未启用"}
            </Button>
            <Button onClick={() => setOpen(false)} disabled={busy}>关闭</Button>
          </div>
        }
      >
        <Space orientation="vertical" size={14} style={{ width: "100%" }}>
          <Alert type="info" showIcon title="不会直接激活版本" description="dry-run 只核对活动版本和保留版本的精确 ID 与回执 SHA-256。通过后，提交也只会排入受控 root runner，最终状态仍需审计回读。" />
          <Form id="release-change-dry-run-form" layout="vertical" initialValues={formInitialValues} onFinish={(values) => void runDryRun(values as ReleaseChangeRequestInput)}>
            <Form.Item name="operation" label="操作" rules={[{ required: true }]}>
              <Select options={[{ value: "replacement", label: "替换活动版本" }, { value: "restore", label: "恢复保留版本" }]} />
            </Form.Item>
            <Form.Item name="expected_active_release_id" label="活动版本 ID（expected_active_release_id）" rules={[{ required: true, pattern: RELEASE_ID_PATTERN, message: "请输入 40 位十六进制 + '-' + 16 位十六进制版本 ID" }]}>
              <Input className="console-mono" maxLength={57} placeholder="40位十六进制-16位十六进制" autoComplete="off" />
            </Form.Item>
            <Form.Item name="expected_active_receipt_sha256" label="活动版本回执 SHA-256（expected_active_receipt_sha256）" rules={[{ required: true, pattern: SHA256_PATTERN, message: "请输入 64 位小写十六进制 SHA-256" }]}>
              <Input className="console-mono" maxLength={64} placeholder="64位小写十六进制" autoComplete="off" />
            </Form.Item>
            <Form.Item name="expected_retained_release_id" label="保留版本 ID（expected_retained_release_id）" rules={[{ required: true, pattern: RELEASE_ID_PATTERN, message: "请输入 40 位十六进制 + '-' + 16 位十六进制版本 ID" }]}>
              <Input className="console-mono" maxLength={57} placeholder="40位十六进制-16位十六进制" autoComplete="off" />
            </Form.Item>
            <Form.Item name="expected_retained_receipt_sha256" label="保留版本回执 SHA-256（expected_retained_receipt_sha256）" rules={[{ required: true, pattern: SHA256_PATTERN, message: "请输入 64 位小写十六进制 SHA-256" }]}>
              <Input className="console-mono" maxLength={64} placeholder="64位小写十六进制" autoComplete="off" />
            </Form.Item>
            {error && <Alert type="error" showIcon title={error.title} description={error.description} style={{ marginBottom: 12 }} />}
            {dryRun && (
              <Card size="small" title={<Space wrap><span>dry-run 结果</span><Tag color={dryRunReady ? "success" : "warning"}>{dryRunReady ? "可请求确认" : "不可排队"}</Tag></Space>}>
                <Space orientation="vertical" size={10} style={{ width: "100%" }}>
                  <Descriptions bordered size="small" column={1}>
                    <Descriptions.Item label="当前服务活动版本"><span className="console-code-chip">{dryRun.current_active_release_id ?? "未返回"}</span></Descriptions.Item>
                    <Descriptions.Item label="当前活动版本回执"><span className="console-code-chip">{dryRun.current_active_receipt_sha256 ?? "未返回"}</span></Descriptions.Item>
                    <Descriptions.Item label="保留版本存在">{dryRun.retained_release_present ? <Tag color="success">已确认</Tag> : <Tag color="warning">未确认</Tag>}</Descriptions.Item>
                    <Descriptions.Item label="确认令牌有效期">{remaining === undefined ? "未签发" : remaining > 0 ? `${remaining} 秒` : "已过期"}</Descriptions.Item>
                  </Descriptions>
                  {!dryRun.all_match && <Alert type="warning" showIcon title="精确版本身份未全部匹配" description="请以当前只读事实为准重新填写，页面不会替你推断或替换回执。" />}
                  {!dryRun.ready && <Alert type="info" showIcon title="请求能力尚未就绪" description="change_requests_ready=false 时，服务器不会签发可用令牌，队列保持关闭。" />}
                </Space>
              </Card>
            )}
          </Form>
          {idempotencyKey && <Typography.Text type="secondary">Idempotency-Key：<span className="console-code-chip">{idempotencyKey}</span></Typography.Text>}
        </Space>
      </Drawer>
    </Card>
  );
}
