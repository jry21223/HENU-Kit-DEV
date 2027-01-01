import { ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { Alert, Button, Card, Descriptions, Input, Space, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useCallback, useEffect, useRef, useState } from "react";
import { ModuleStateView } from "@/components/ModuleStateView";
import { hasConsoleAccess, useConsole } from "@/lib/console-context";
import { localDateTimeSeconds } from "@/lib/format";
import {
  RELEASE_STAGE_ORDER,
  fetchMaterialsReleaseEvidence,
  fetchMaterialsReleaseEvidenceByDelivery,
  isValidReleaseDeliveryID,
  releaseEvidenceActionMeta,
  releaseEvidenceProjectionMeta,
  releaseEvidenceStageStatusMeta,
  releaseEvidenceStateMeta,
  type MaterialsReleaseDeliveryEvidence,
  type MaterialsReleaseEvidenceSnapshot,
} from "@/lib/materials-release-evidence";

function shortDigest(value?: string): string {
  if (!value) return "—";
  if (value.length <= 20) return value;
  return `${value.slice(0, 10)}…${value.slice(-8)}`;
}

export function MaterialsReleaseEvidencePanel() {
  const { authState, permissions, scopes } = useConsole();
  const canReadLibrary = hasConsoleAccess(permissions, scopes, "library.read", "library");

  const [loadState, setLoadState] = useState<
    "loading" | "ready" | "denied" | "signed_out" | "unavailable"
  >("loading");
  const [snapshot, setSnapshot] = useState<MaterialsReleaseEvidenceSnapshot>();
  const [selected, setSelected] = useState<MaterialsReleaseDeliveryEvidence | null>(null);
  const [deliveryQuery, setDeliveryQuery] = useState("");
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [lookupBusy, setLookupBusy] = useState(false);

  const mountedRef = useRef(true);
  const seqRef = useRef(0);

  const loadSnapshot = useCallback(async () => {
    const seq = ++seqRef.current;
    if (authState !== "authenticated") {
      setLoadState(authState === "loading" ? "loading" : "signed_out");
      return;
    }
    if (!canReadLibrary) {
      setLoadState("denied");
      return;
    }
    setLoadState("loading");
    setLookupError(null);
    const res = await fetchMaterialsReleaseEvidence({ limit: 20 });
    if (!mountedRef.current || seq !== seqRef.current) return;
    if (res.state === "authenticated") {
      setSnapshot(res.data);
      setSelected((prev) => {
        if (prev) {
          const updated = res.data.deliveries.find((d) => d.delivery_id === prev.delivery_id);
          if (updated) return updated;
        }
        return res.data.deliveries[0] ?? null;
      });
      setLoadState("ready");
    } else {
      setLoadState(res.state === "not_found" ? "unavailable" : res.state);
    }
  }, [authState, canReadLibrary]);

  useEffect(() => {
    mountedRef.current = true;
    void loadSnapshot();
    return () => {
      mountedRef.current = false;
    };
  }, [loadSnapshot]);

  const handleLookupByDelivery = async () => {
    const trimmed = deliveryQuery.trim();
    if (!trimmed) {
      setLookupError(null);
      return;
    }
    if (!isValidReleaseDeliveryID(trimmed)) {
      setLookupError("交付身份格式无效，请输入有效的 GitHub Delivery ID 或管理员请求编号。");
      return;
    }
    setLookupBusy(true);
    setLookupError(null);
    const res = await fetchMaterialsReleaseEvidenceByDelivery(trimmed);
    if (!mountedRef.current) return;
    setLookupBusy(false);
    if (res.state === "authenticated") {
      setSelected(res.data.delivery);
      setSnapshot((prev) =>
        prev
          ? {
              ...prev,
              projection_status: res.data.projection_status,
              projection_note: res.data.projection_note,
              projected_at: res.data.projected_at,
              source_at: res.data.source_at,
              checked_at: res.data.checked_at,
              versions: res.data.versions,
            }
          : undefined,
      );
    } else if (res.state === "not_found") {
      setLookupError(`未在当前只读投影中找到交付 ${trimmed} 的证据记录。`);
    } else if (res.state === "denied") {
      setLoadState("denied");
    } else if (res.state === "signed_out") {
      setLoadState("signed_out");
    } else {
      setLookupError("读取该交付证据失败，请稍后重试；投影读取异常不阻塞资料发布。");
    }
  };

  if (loadState !== "ready") {
    return (
      <ModuleStateView
        state={loadState}
        loadingText="正在读取资料发布只读证据…"
        deniedTitle="缺少资料发布证据只读权限"
        onRetry={() => void loadSnapshot()}
      />
    );
  }

  if (!snapshot) return null;

  const projMeta = releaseEvidenceProjectionMeta(snapshot.projection_status);
  const columns: ColumnsType<MaterialsReleaseDeliveryEvidence> = [
    {
      title: "交付身份",
      dataIndex: "delivery_id",
      render: (id: string, record) => (
        <div>
          <span className="console-code-chip">{id}</span>
          <div className="console-secondary-text" style={{ fontSize: 12, marginTop: 2 }}>
            {record.correlation_kind === "admin_request" ? "管理员恢复请求" : "Webhook 交付"} ·{" "}
            {shortDigest(record.source_sha)}
          </div>
        </div>
      ),
    },
    {
      title: "发布状态",
      dataIndex: "state",
      width: 140,
      render: (value: string) => {
        const meta = releaseEvidenceStateMeta(value);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: "建议动作",
      dataIndex: "recommended_action",
      width: 130,
      render: (value: string) => {
        const meta = releaseEvidenceActionMeta(value);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: "资料版本",
      dataIndex: "release_id",
      render: (value?: string) => <span title={value}>{shortDigest(value)}</span>,
    },
    {
      title: "更新时间",
      dataIndex: "updated_at",
      width: 170,
      render: (value?: string) => (value ? localDateTimeSeconds(value) : "未知"),
    },
    {
      title: "查看",
      key: "inspect",
      width: 90,
      render: (_, record) => (
        <Button size="small" type={selected?.delivery_id === record.delivery_id ? "primary" : "default"} onClick={() => setSelected(record)}>
          核查
        </Button>
      ),
    },
  ];

  return (
    <Space orientation="vertical" size={14} style={{ width: "100%" }}>
      <Alert
        type={snapshot.projection_status === "ok" ? "info" : "warning"}
        showIcon
        message={
          <Space wrap>
            <span>资料发布只读追踪</span>
            <Tag color={projMeta.color}>{projMeta.label}</Tag>
          </Space>
        }
        description={
          <div>
            <div>{snapshot.projection_note}</div>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              检查时间：{localDateTimeSeconds(snapshot.checked_at)}
              {snapshot.projected_at ? ` · 投影时间：${localDateTimeSeconds(snapshot.projected_at)}` : ""}
              {snapshot.source_at ? ` · 来源时间：${localDateTimeSeconds(snapshot.source_at)}` : ""}
              {" · "}仅提供只读证据，不包含 root 文件访问、发布命令或通用重试入口。
            </Typography.Text>
          </div>
        }
      />

      <Card size="small" title="独立基线版本（分别核对）">
        <Descriptions bordered size="small" column={{ xs: 1, sm: 3 }}>
          <Descriptions.Item label="应用版本">
            <span className="console-code-chip">
              {snapshot.versions.app_version && snapshot.versions.app_version !== "unknown"
                ? snapshot.versions.app_version
                : "未记录"}
            </span>
          </Descriptions.Item>
          <Descriptions.Item label="资料运行工具版本">
            <span className="console-code-chip">
              {snapshot.versions.materials_tool_version &&
              snapshot.versions.materials_tool_version !== "unknown"
                ? snapshot.versions.materials_tool_version
                : "未记录"}
            </span>
          </Descriptions.Item>
          <Descriptions.Item label="当前已激活资料版本">
            <span className="console-code-chip" title={snapshot.versions.active_materials_release_id}>
              {snapshot.versions.active_materials_release_id
                ? shortDigest(snapshot.versions.active_materials_release_id)
                : "未确认"}
            </span>
          </Descriptions.Item>
        </Descriptions>
      </Card>

      <Space wrap>
        <Input
          allowClear
          prefix={<SearchOutlined />}
          placeholder="按交付身份（X-GitHub-Delivery / 请求 ID）查询…"
          value={deliveryQuery}
          onChange={(e) => setDeliveryQuery(e.target.value)}
          onPressEnter={() => void handleLookupByDelivery()}
          style={{ width: "100%", maxWidth: 320 }}
        />
        <Button type="primary" loading={lookupBusy} onClick={() => void handleLookupByDelivery()}>
          按交付身份核查
        </Button>
        <Button icon={<ReloadOutlined />} onClick={() => void loadSnapshot()}>
          刷新证据
        </Button>
      </Space>

      {lookupError && <Alert type="warning" showIcon message={lookupError} />}

      <Table
        rowKey="delivery_id"
        columns={columns}
        dataSource={snapshot.deliveries}
        scroll={{ x: "max-content" }}
        pagination={false}
        locale={{ emptyText: "当前投影中暂无可追踪的资料发布交付记录" }}
      />

      {selected && (
        <Card
          size="small"
          title={
            <Space wrap>
              <span>交付证据详情</span>
              <span className="console-code-chip">{selected.delivery_id}</span>
              <Tag color={releaseEvidenceStateMeta(selected.state).color}>
                {releaseEvidenceStateMeta(selected.state).label}
              </Tag>
              <Tag color={releaseEvidenceActionMeta(selected.recommended_action).color}>
                {releaseEvidenceActionMeta(selected.recommended_action).label}
              </Tag>
            </Space>
          }
        >
          <Space orientation="vertical" size={12} style={{ width: "100%" }}>
            {selected.webhook_succeeded_not_published && (
              <Alert
                type="warning"
                showIcon
                message="不得凭 Webhook 成功推断已发布"
                description="Webhook 执行返回成功不等于资料已完成封存、完整 OSS 提交、激活与下载回读。请核对下方六阶段回执。"
              />
            )}
            <Alert
              type={
                selected.state === "verified"
                  ? "success"
                  : selected.state === "unknown_commit" || selected.state === "failed_before_maintenance"
                    ? "error"
                    : "info"
              }
              showIcon
              message={selected.guidance}
              description={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  核查与恢复手册参考：{selected.runbook_ref}
                </Typography.Text>
              }
            />
            <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
              <Descriptions.Item label="源仓库 / 分支">
                {selected.repository || "—"} ({selected.ref || "—"})
              </Descriptions.Item>
              <Descriptions.Item label="源提交 SHA">{selected.source_sha || "—"}</Descriptions.Item>
              <Descriptions.Item label="目标资料版本">
                {selected.release_id || "尚未封存"}
              </Descriptions.Item>
              <Descriptions.Item label="封存回执摘要">
                {shortDigest(selected.receipt_sha256)}
              </Descriptions.Item>
              <Descriptions.Item label="完整 OSS 提交摘要">
                {shortDigest(selected.release_commit_sha256)}
              </Descriptions.Item>
              <Descriptions.Item label="接受时间">
                {selected.accepted_at ? localDateTimeSeconds(selected.accepted_at) : "未知"}
              </Descriptions.Item>
            </Descriptions>
            <Table
              size="small"
              pagination={false}
              scroll={{ x: "max-content" }}
              rowKey="key"
              dataSource={RELEASE_STAGE_ORDER.map((item) => ({
                key: item.key,
                label: item.label,
                stage: selected.stages[item.key],
              }))}
              columns={[
                { title: "阶段", dataIndex: "label", width: 130 },
                {
                  title: "状态",
                  key: "status",
                  width: 120,
                  render: (_, row) => {
                    const meta = releaseEvidenceStageStatusMeta(row.stage.status);
                    return <Tag color={meta.color}>{meta.label}</Tag>;
                  },
                },
                {
                  title: "回执摘要",
                  key: "summary",
                  render: (_, row) => (
                    <div>
                      <div>{row.stage.summary}</div>
                      <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                        {row.stage.attempt_locator ? `准备定位：${row.stage.attempt_locator} ` : ""}
                        {row.stage.journal_phase ? `激活日志阶段：${row.stage.journal_phase} ` : ""}
                        {row.stage.single_object_receipt_count !== undefined
                          ? `单对象回执数：${row.stage.single_object_receipt_count} `
                          : ""}
                        {row.stage.download_starts_since_activation !== undefined
                          ? `下载回读计数：${row.stage.download_starts_since_activation}`
                          : ""}
                      </Typography.Text>
                    </div>
                  ),
                },
                {
                  title: "观测时间",
                  key: "observed_at",
                  width: 170,
                  render: (_, row) =>
                    row.stage.observed_at ? localDateTimeSeconds(row.stage.observed_at) : "—",
                },
              ]}
            />
          </Space>
        </Card>
      )}
    </Space>
  );
}
