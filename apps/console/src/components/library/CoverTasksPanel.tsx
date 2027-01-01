import { ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import {
  Alert,
  App as AntApp,
  Button,
  Card,
  Col,
  Descriptions,
  Input,
  Modal,
  Row,
  Select,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import { useCallback, useEffect, useRef, useState } from "react";
import { CoverTaskDetailCard } from "@/components/library/CoverTaskDetailCard";
import { ModuleStateView } from "@/components/ModuleStateView";
import { PendingRecoveryAlert } from "@/components/PendingRecoveryAlert";
import { hasConsoleAccess, useConsole } from "@/lib/console-context";
import {
  coverTaskStatusMeta,
  fetchCoverTaskDetail,
  fetchCoverTasks,
  formatWaitDuration,
  isValidCoverTaskID,
  resolveCoverTaskRetryOperation,
  retryCoverTask,
  type CoverTaskDetail,
  type CoverTaskListSnapshot,
  type CoverTaskOperationalStatus,
} from "@/lib/cover-tasks";
import { localDateTimeSeconds } from "@/lib/format";
import {
  clearPendingCoverTaskRetryOperation,
  readPendingCoverTaskRetryOperation,
  writePendingCoverTaskRetryOperation,
  type PendingCoverTaskRetryOperation,
} from "@/lib/pending-operations";

const STATUS_FILTER_OPTIONS: Array<{ label: string; value: CoverTaskOperationalStatus | "all" }> = [
  { label: "全部状态", value: "all" },
  { label: "未发 / 排队中", value: "undispatched" },
  { label: "执行中", value: "running" },
  { label: "租约已过期", value: "lease_expired" },
  { label: "已隔离", value: "quarantined" },
  { label: "结果未知", value: "outcome_unknown" },
  { label: "已完成", value: "completed" },
  { label: "已跳过", value: "skipped" },
];

export function CoverTasksPanel() {
  const { message } = AntApp.useApp();
  const { authState, operatorId, permissions, scopes } = useConsole();
  const canReadLibrary = hasConsoleAccess(permissions, scopes, "library.read", "library");
  const canManageLibrary = hasConsoleAccess(permissions, scopes, "library.manage", "library");

  const [loadState, setLoadState] = useState<
    "loading" | "ready" | "denied" | "signed_out" | "unavailable"
  >("loading");
  const [snapshot, setSnapshot] = useState<CoverTaskListSnapshot>();
  const [statusFilter, setStatusFilter] = useState<CoverTaskOperationalStatus | "all">("all");
  const [selected, setSelected] = useState<CoverTaskDetail | null>(null);
  const [taskLookupInput, setTaskLookupInput] = useState("");
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [detailBusy, setDetailBusy] = useState(false);

  const [retryTarget, setRetryTarget] = useState<CoverTaskDetail | null>(null);
  const [retryReason, setRetryReason] = useState("");
  const [retryBusy, setRetryBusy] = useState(false);
  const [pending, setPending] = useState<PendingCoverTaskRetryOperation | undefined>();

  const mountedRef = useRef(true);
  const seqRef = useRef(0);
  const submittingRef = useRef(false);

  useEffect(() => {
    if (authState === "authenticated" && operatorId) {
      setPending(readPendingCoverTaskRetryOperation(operatorId));
    } else {
      setPending(undefined);
    }
  }, [authState, operatorId]);

  const loadList = useCallback(
    async (nextFilter: CoverTaskOperationalStatus | "all" = statusFilter) => {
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
      const res = await fetchCoverTasks({
        status: nextFilter === "all" ? undefined : nextFilter,
        limit: 50,
      });
      if (!mountedRef.current || seq !== seqRef.current) return;
      if (res.state === "authenticated") {
        setSnapshot(res.data);
        setSelected((prev) => {
          if (prev) {
            const matched = res.data.tasks.find((item) => item.task_id === prev.task_id);
            if (matched) return matched;
          }
          return res.data.tasks[0] ?? null;
        });
        setLoadState("ready");
      } else {
        setLoadState(res.state === "not_found" ? "unavailable" : res.state);
      }
    },
    [authState, canReadLibrary, statusFilter],
  );

  useEffect(() => {
    mountedRef.current = true;
    void loadList(statusFilter);
    return () => {
      mountedRef.current = false;
    };
  }, [loadList, statusFilter]);

  const refreshTaskDetail = useCallback(async (taskID: string) => {
    setDetailBusy(true);
    setLookupError(null);
    const res = await fetchCoverTaskDetail(taskID);
    if (!mountedRef.current) return;
    setDetailBusy(false);
    if (res.state === "authenticated") {
      setSelected(res.data);
    } else if (res.state === "not_found") {
      setLookupError(`未找到任务 ${taskID} 的封面记录。`);
    } else if (res.state === "denied") {
      setLoadState("denied");
    } else if (res.state === "signed_out") {
      setLoadState("signed_out");
    } else {
      setLookupError("读取任务详情失败，请稍后重试。");
    }
  }, []);

  const handleLookupTask = async () => {
    const trimmed = taskLookupInput.trim();
    if (!trimmed) {
      setLookupError(null);
      return;
    }
    if (!isValidCoverTaskID(trimmed)) {
      setLookupError("任务编号格式无效，请输入完整的 UUID。");
      return;
    }
    await refreshTaskDetail(trimmed);
  };

  const handleConfirmRetry = async () => {
    if (!retryTarget || !operatorId || submittingRef.current) return;
    const trimmedReason = retryReason.trim();
    if (!trimmedReason) {
      message.warning("请填写重试原因，原因将写入审计记录。");
      return;
    }
    submittingRef.current = true;
    setRetryBusy(true);
    const idempotencyKey = `idem_cover_retry_${crypto.randomUUID()}`;
    const pendingOp: PendingCoverTaskRetryOperation = {
      version: 1,
      operator_id: operatorId,
      operation: "cover_task_retry",
      idempotency_key: idempotencyKey,
      resource_id: retryTarget.task_id,
      expected_version: retryTarget.version,
    };
    if (!writePendingCoverTaskRetryOperation(pendingOp)) {
      submittingRef.current = false;
      setRetryBusy(false);
      message.error("浏览器暂不允许会话存储，无法保障丢回执恢复，重试未提交。");
      return;
    }
    setPending(pendingOp);

    try {
      const res = await retryCoverTask(
        retryTarget.task_id,
        { expected_version: retryTarget.version, reason: trimmedReason },
        idempotencyKey,
      );
      if (!mountedRef.current) return;
      if (res.state === "succeeded") {
        clearPendingCoverTaskRetryOperation();
        setPending(undefined);
        setRetryTarget(null);
        setRetryReason("");
        message.success(
          res.receipt.idempotent_replay
            ? "原重试命令已确认生效，未产生重复尝试。"
            : `已发起一次受控重试（版本 v${res.receipt.version}，投递代次 ${res.receipt.delivery_generation}）。`,
        );
        await loadList(statusFilter);
        await refreshTaskDetail(res.receipt.task_id);
      } else if (res.state === "unknown") {
        setRetryTarget(null);
        message.warning("重试命令回执丢失或超时，请点击上方「查询原结果」确认，切勿重复提交。");
      } else {
        clearPendingCoverTaskRetryOperation();
        setPending(undefined);
        if (res.state === "rejected") {
          message.error(`${res.message}（${res.code}）`);
          await refreshTaskDetail(retryTarget.task_id);
        } else if (res.state === "denied") {
          message.error("当前账户缺少 library.manage 权限，无法发起封面重试。");
        } else if (res.state === "signed_out") {
          setLoadState("signed_out");
        } else {
          message.error("重试请求未通过校验，请刷新后重试。");
        }
      }
    } finally {
      submittingRef.current = false;
      if (mountedRef.current) setRetryBusy(false);
    }
  };

  const handleResolvePending = async () => {
    if (!pending || retryBusy) return;
    setRetryBusy(true);
    const res = await resolveCoverTaskRetryOperation(pending.idempotency_key);
    if (!mountedRef.current) return;
    setRetryBusy(false);
    if (res.state === "succeeded") {
      clearPendingCoverTaskRetryOperation();
      setPending(undefined);
      message.success(
        `已确认原重试命令生效：任务 ${res.receipt.task_ref} 当前版本 v${res.receipt.version}，投递代次 ${res.receipt.delivery_generation}。`,
      );
      await loadList(statusFilter);
      await refreshTaskDetail(res.receipt.task_id);
    } else if (res.state === "not_found") {
      clearPendingCoverTaskRetryOperation();
      setPending(undefined);
      message.info("服务端未找到该幂等键对应的重试记录，原命令未提交生效，可核查最新状态后决定是否重试。");
      await loadList(statusFilter);
    } else if (res.state === "denied") {
      message.error("当前账户缺少查询重试结果的权限。");
    } else if (res.state === "signed_out") {
      setLoadState("signed_out");
    } else {
      message.warning("暂时无法确认原重试结果，请稍后再次点击查询。");
    }
  };

  if (loadState !== "ready") {
    return (
      <ModuleStateView
        state={loadState}
        loadingText="正在读取封面任务状态与脱敏回执…"
        deniedTitle="缺少封面任务查看权限（library.read）"
        onRetry={() => void loadList(statusFilter)}
      />
    );
  }

  if (!snapshot) return null;

  const columns: ColumnsType<CoverTaskDetail> = [
    {
      title: "任务引用 / 资料",
      key: "ref",
      render: (_, record) => (
        <div>
          <span className="console-code-chip">{record.task_ref}</span>
          <div style={{ fontSize: 12, color: "#64748b", marginTop: 2 }}>{record.material_ref}</div>
        </div>
      ),
    },
    {
      title: "运行状态",
      dataIndex: "operational_status",
      width: 140,
      render: (status: string) => {
        const meta = coverTaskStatusMeta(status);
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: "尝试 / 等待",
      key: "attempt",
      width: 150,
      render: (_, record) => (
        <div>
          <div>第 {record.attempt} 次 · v{record.version}</div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            等待 {formatWaitDuration(record.wait_duration_seconds)}
          </Typography.Text>
        </div>
      ),
    },
    {
      title: "来源时间",
      dataIndex: "source_at",
      width: 170,
      render: (value: string) => localDateTimeSeconds(value),
    },
    {
      title: "可处理原因",
      dataIndex: "actionable_reason",
      render: (value: string, record) => (
        <div>
          <div>{value}</div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {record.retry_eligibility.allowed ? "符合受控重试条件" : "当前禁止重试"}
          </Typography.Text>
        </div>
      ),
    },
    {
      title: "操作",
      key: "actions",
      width: 110,
      render: (_, record) => (
        <Button size="small" onClick={() => void refreshTaskDetail(record.task_id)}>
          核查详情
        </Button>
      ),
    },
  ];

  return (
    <Space orientation="vertical" size={14} style={{ width: "100%" }}>
      <PendingRecoveryAlert
        visible={Boolean(pending)}
        description="刚才的封面重试命令尚未收到确认回执。点击右侧「查询原结果」核实是否已生效，请勿重复提交。"
        actionLabel="查询原结果"
        busy={retryBusy}
        onResolve={() => void handleResolvePending()}
      />

      <Alert
        type="info"
        showIcon
        message="封面任务核查与受控重试（由 Library 服务端授权并脱敏）"
        description="区分未发、执行中、租约过期、已隔离与结果未知。仅当源输入仍为当前已发布 PDF、无有效租约、版本兼容且可安全重算时允许发起一次受控重试；浏览器不接触原件或签名链接。"
      />

      <Row gutter={[12, 12]}>
        {[
          { key: "undispatched", label: "未发 / 排队", val: snapshot.counts.undispatched },
          { key: "running", label: "执行中", val: snapshot.counts.running },
          { key: "lease_expired", label: "租约已过期", val: snapshot.counts.lease_expired },
          { key: "quarantined", label: "已隔离", val: snapshot.counts.quarantined },
          { key: "outcome_unknown", label: "结果未知", val: snapshot.counts.outcome_unknown },
          { key: "completed", label: "已完成", val: snapshot.counts.completed },
        ].map((item) => (
          <Col xs={12} sm={8} md={4} key={item.key}>
            <Card size="small">
              <Statistic title={item.label} value={item.val} />
            </Card>
          </Col>
        ))}
      </Row>

      <Space wrap style={{ width: "100%", justifyContent: "space-between" }}>
        <Space wrap>
          <Select
            aria-label="封面任务状态筛选"
            style={{ width: 170 }}
            value={statusFilter}
            options={STATUS_FILTER_OPTIONS}
            onChange={(value) => setStatusFilter(value)}
          />
          <Input
            allowClear
            prefix={<SearchOutlined />}
            placeholder="按任务 UUID 精确查询…"
            value={taskLookupInput}
            onChange={(e) => setTaskLookupInput(e.target.value)}
            onPressEnter={() => void handleLookupTask()}
            style={{ width: 280 }}
          />
          <Button loading={detailBusy} onClick={() => void handleLookupTask()}>
            查询任务
          </Button>
        </Space>
        <Button icon={<ReloadOutlined />} onClick={() => void loadList(statusFilter)}>
          刷新列表
        </Button>
      </Space>

      {lookupError ? <Alert type="warning" showIcon message={lookupError} /> : null}

      <Table
        size="small"
        rowKey="task_id"
        columns={columns}
        dataSource={snapshot.tasks}
        pagination={{ pageSize: 10, hideOnSinglePage: true }}
        scroll={{ x: "max-content" }}
        locale={{ emptyText: "当前筛选条件下暂无封面任务" }}
      />

      {selected ? (
        <CoverTaskDetailCard
          task={selected}
          canManage={canManageLibrary}
          busy={detailBusy || retryBusy}
          hasPending={Boolean(pending)}
          onRefresh={() => void refreshTaskDetail(selected.task_id)}
          onRequestRetry={(task) => {
            setRetryReason("");
            setRetryTarget(task);
          }}
        />
      ) : null}

      <Modal
        open={Boolean(retryTarget)}
        title="确认发起一次受控封面重试？"
        okText="确认重试"
        cancelText="取消"
        confirmLoading={retryBusy}
        okButtonProps={{ disabled: retryReason.trim().length === 0 || Boolean(pending) }}
        onOk={() => void handleConfirmRetry()}
        onCancel={() => {
          if (!retryBusy) {
            setRetryTarget(null);
            setRetryReason("");
          }
        }}
      >
        {retryTarget ? (
          <Space orientation="vertical" size={10} style={{ width: "100%", marginTop: 8 }}>
            <Descriptions bordered size="small" column={1}>
              <Descriptions.Item label="任务引用">{retryTarget.task_ref}</Descriptions.Item>
              <Descriptions.Item label="资料引用">{retryTarget.material_ref}</Descriptions.Item>
              <Descriptions.Item label="期望版本">v{retryTarget.version}</Descriptions.Item>
              <Descriptions.Item label="当前状态">
                {coverTaskStatusMeta(retryTarget.operational_status).label}
              </Descriptions.Item>
            </Descriptions>
            <div>
              <Typography.Text strong style={{ display: "block", marginBottom: 6 }}>
                重试原因（必填，将随操作者与幂等键写入审计轨迹）
              </Typography.Text>
              <Input.TextArea
                rows={3}
                maxLength={500}
                showCount
                placeholder="例如：节点断电导致上次投递耗尽，已核实原 PDF 仍有效，发起一次受控重试"
                value={retryReason}
                onChange={(e) => setRetryReason(e.target.value)}
              />
            </div>
          </Space>
        ) : null}
      </Modal>
    </Space>
  );
}
