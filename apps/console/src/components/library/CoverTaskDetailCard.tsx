import { ReloadOutlined } from "@ant-design/icons";
import { Alert, Button, Card, Descriptions, Space, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  canShowCoverTaskRetryAction,
  coverTaskStatusMeta,
  formatWaitDuration,
  type CoverTaskDetail,
  type CoverTaskReceipt,
} from "@/lib/cover-tasks";
import { localDateTimeSeconds } from "@/lib/format";

function shortDigest(value?: string): string {
  if (!value) return "—";
  if (value.length <= 20) return value;
  return `${value.slice(0, 10)}…${value.slice(-8)}`;
}

const LEASE_STATE_LABELS: Record<string, { label: string; color: string }> = {
  none: { label: "无租约", color: "default" },
  active: { label: "有效租约中", color: "processing" },
  expired: { label: "租约已过期", color: "warning" },
};

const eventColumns: ColumnsType<CoverTaskReceipt> = [
  {
    title: "记录时间",
    dataIndex: "recorded_at",
    width: 170,
    render: (value: string) => localDateTimeSeconds(value),
  },
  {
    title: "事件",
    dataIndex: "event_type",
    width: 130,
    render: (value: string) => <Tag>{value}</Tag>,
  },
  {
    title: "尝试号",
    dataIndex: "attempt",
    width: 80,
  },
  {
    title: "执行者 / 操作者",
    dataIndex: "actor_ref",
    width: 180,
    render: (value?: string) => (value ? <span className="console-code-chip">{value}</span> : "—"),
  },
  {
    title: "脱敏回执说明",
    dataIndex: "summary",
    render: (summary: string, record) => (
      <div>
        <div>{summary}</div>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          原因码：{record.reason_code}
        </Typography.Text>
      </div>
    ),
  },
];

export interface CoverTaskDetailCardProps {
  task: CoverTaskDetail;
  canManage: boolean;
  busy: boolean;
  hasPending: boolean;
  onRefresh: () => void;
  onRequestRetry: (task: CoverTaskDetail) => void;
}

export function CoverTaskDetailCard({
  task,
  canManage,
  busy,
  hasPending,
  onRefresh,
  onRequestRetry,
}: CoverTaskDetailCardProps) {
  const statusMeta = coverTaskStatusMeta(task.operational_status);
  const leaseMeta = LEASE_STATE_LABELS[task.lease_state] ?? LEASE_STATE_LABELS.none;
  const allowRetry = canShowCoverTaskRetryAction(task, canManage);

  return (
    <Card
      size="small"
      title={
        <Space wrap>
          <span>封面任务详情：{task.task_ref}</span>
          <Tag color={statusMeta.color}>{statusMeta.label}</Tag>
          <Tag color={leaseMeta.color}>{leaseMeta.label}</Tag>
        </Space>
      }
      extra={
        <Space wrap>
          <Button size="small" icon={<ReloadOutlined />} loading={busy} onClick={onRefresh}>
            刷新详情
          </Button>
          {canManage ? (
            <Button
              type="primary"
              size="small"
              disabled={!allowRetry || busy || hasPending}
              onClick={() => onRequestRetry(task)}
            >
              受控重试封面
            </Button>
          ) : (
            <Tag>只读权限</Tag>
          )}
        </Space>
      }
    >
      <Space orientation="vertical" size={12} style={{ width: "100%" }}>
        <Alert
          type={
            task.operational_status === "completed"
              ? "success"
              : task.operational_status === "quarantined" || task.operational_status === "outcome_unknown"
                ? "warning"
                : "info"
          }
          showIcon
          message={`可处理原因：${task.actionable_reason}`}
          description={
            task.retry_eligibility.allowed
              ? task.retry_eligibility.reason
              : `重试门控已阻止：${task.retry_eligibility.reason}`
          }
        />

        <Descriptions bordered size="small" column={{ xs: 1, sm: 2, lg: 3 }}>
          <Descriptions.Item label="脱敏任务引用">
            <span className="console-code-chip">{task.task_ref}</span>
          </Descriptions.Item>
          <Descriptions.Item label="任务编号">
            <span className="console-code-chip">{task.task_id}</span>
          </Descriptions.Item>
          <Descriptions.Item label="资料引用（已脱敏）">{task.material_ref}</Descriptions.Item>
          <Descriptions.Item label="来源时间">
            {localDateTimeSeconds(task.source_at)}
          </Descriptions.Item>
          <Descriptions.Item label="等待时长">
            {formatWaitDuration(task.wait_duration_seconds)}
          </Descriptions.Item>
          <Descriptions.Item label="尝试号 / 版本">
            第 {task.attempt} 次尝试 · v{task.version} · 投递代次 {task.delivery_generation}
          </Descriptions.Item>
          <Descriptions.Item label="渲染版本 / 路由代次">
            {task.render_version} / gen-{task.route_generation}
          </Descriptions.Item>
          <Descriptions.Item label="内容摘要 (SHA-256)">
            <span className="console-code-chip">{shortDigest(task.source_sha256)}</span>
          </Descriptions.Item>
          <Descriptions.Item label="累计受控重试">{task.retry_count} 次</Descriptions.Item>
          {task.leased_node_ref ? (
            <Descriptions.Item label="当前/最近租约节点">
              <span className="console-code-chip">{task.leased_node_ref}</span>
              {task.lease_until ? ` · 到期 ${localDateTimeSeconds(task.lease_until)}` : ""}
            </Descriptions.Item>
          ) : null}
          <Descriptions.Item label="最后回执" span={2}>
            <div>
              <Tag>{task.last_receipt.event_type}</Tag>
              <span>{task.last_receipt.summary}</span>
            </div>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              记录时间 {localDateTimeSeconds(task.last_receipt.recorded_at)} · 原因码{" "}
              {task.last_receipt.reason_code}
            </Typography.Text>
          </Descriptions.Item>
          {task.last_retry ? (
            <Descriptions.Item label="最近一次人工重试" span={3}>
              操作者 <span className="console-code-chip">{task.last_retry.actor_user_id}</span> ·{" "}
              {localDateTimeSeconds(task.last_retry.requested_at)} · 原因：{task.last_retry.reason}
            </Descriptions.Item>
          ) : null}
          {task.cover_sha256 ? (
            <Descriptions.Item label="已生效封面回执" span={3}>
              摘要 <span className="console-code-chip">{shortDigest(task.cover_sha256)}</span> ·{" "}
              {task.cover_width}×{task.cover_height} · {task.cover_bytes} 字节（仅回执，无原件或签名链接）
            </Descriptions.Item>
          ) : null}
        </Descriptions>

        <Table
          size="small"
          rowKey={(row, idx) => `${row.recorded_at}-${row.event_type}-${idx}`}
          columns={eventColumns}
          dataSource={task.recent_events ?? [task.last_receipt]}
          pagination={false}
          scroll={{ x: "max-content" }}
          locale={{ emptyText: "暂无回执与审计记录" }}
        />
      </Space>
    </Card>
  );
}
