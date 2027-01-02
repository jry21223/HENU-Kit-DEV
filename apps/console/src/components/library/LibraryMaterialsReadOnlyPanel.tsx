import {
  CheckCircleOutlined,
  DownloadOutlined,
  EyeOutlined,
  FileSearchOutlined,
  MinusCircleOutlined,
  ReloadOutlined,
  SearchOutlined,
} from "@ant-design/icons";
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Descriptions,
  Drawer,
  Empty,
  Grid,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Typography,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import { useCallback, useEffect, useRef, useState } from "react";
import { LibraryAuditPanel } from "@/components/library/LibraryAuditPanel";
import { LibraryReleaseChangePanel } from "@/components/library/LibraryReleaseChangePanel";
import { MaterialsReleaseEvidencePanel } from "@/components/library/MaterialsReleaseEvidencePanel";
import { ModuleStateView } from "@/components/ModuleStateView";
import {
  confirmConsoleLibraryMaterialChangeRequest,
  dryRunConsoleLibraryMaterialChangeRequest,
  fetchConsoleMaterialAccessStatus,
  fetchConsoleLibraryMaterialChangeRequest,
  fetchConsoleLibraryAudit,
  fetchConsoleMaterials,
  type ConsoleLibraryAuditPage,
  type ConsoleMaterialPage,
  type ConsoleMaterialProjection,
  type MaterialChangeDryRun,
  type MaterialChangeRequestStatus,
} from "@/lib/console-gateway";
import { localDateTimeSeconds } from "@/lib/format";
import {
  MATERIAL_PAGE_SIZE_OPTIONS,
  isCanonicalMaterialUUID,
  materialAccessLevelMeta,
  materialCapabilityMeta,
  materialStatusMeta,
  shortMaterialDigest,
  type MaterialPageSize,
} from "@/lib/library-materials";

type ListState = "loading" | "ready" | "conflict" | "invalid" | "denied" | "signed_out" | "unavailable";

type AccessStatusDrawerState =
  | { kind: "closed" }
  | { kind: "loading"; materialId: string }
  | { kind: "ready"; material: ConsoleMaterialProjection }
  | { kind: "not_found"; materialId: string }
  | { kind: "invalid"; materialId: string }
  | { kind: "denied"; materialId: string }
  | { kind: "signed_out"; materialId: string }
  | { kind: "unavailable"; materialId: string };

type WithdrawalState = "idle" | "loading" | "ready" | "error";

export interface LibraryMaterialsReadOnlyPanelProps {
  changeRequestsReady?: boolean;
  canReview?: boolean;
  showEvidenceTab?: boolean;
}

const withdrawalErrorMessage: Record<string, string> = {
  signed_out: "登录已过期，请重新登录。",
  denied: "你的账号没有资料撤回审核权限。",
  invalid: "撤回校验内容无效，请重新选择资料后再试。",
  unavailable: "暂时无法读取撤回校验结果，请稍后重试。",
  conflict: "活动版本或资料修订已变化，请重新选择并校验。",
  expired: "确认令牌已过期，请重新执行校验。",
  rejected: "撤回请求未被接受，请查看逐资料结果后重新选择。",
  error: "暂时无法确认撤回请求状态，请稍后查看请求状态。",
};

function createIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `material-withdraw-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function secondsUntil(value?: string, now = Date.now()): number | undefined {
  if (!value) return undefined;
  const timestamp = Date.parse(value);
  if (!Number.isFinite(timestamp)) return undefined;
  return Math.max(0, Math.ceil((timestamp - now) / 1000));
}

function formatCountdown(seconds?: number): string {
  if (seconds === undefined) return "—";
  const minutes = Math.floor(seconds / 60);
  const remainder = seconds % 60;
  return `${minutes}:${String(remainder).padStart(2, "0")}`;
}

export function LibraryMaterialsReadOnlyPanel({
  changeRequestsReady = false,
  canReview = false,
  showEvidenceTab = true,
}: LibraryMaterialsReadOnlyPanelProps) {
  const screens = Grid.useBreakpoint();
  const isCompact = !(screens.md ?? true);
  const canWithdraw = changeRequestsReady && canReview;

  const [limit, setLimit] = useState<MaterialPageSize>(20);
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>([undefined]);
  const [listState, setListState] = useState<ListState>("loading");
  const [conflictCode, setConflictCode] = useState<string | undefined>(undefined);
  const [page, setPage] = useState<ConsoleMaterialPage | undefined>(undefined);
  const [reloadTick, setReloadTick] = useState(0);

  const [lookupInput, setLookupInput] = useState("");
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [drawerState, setDrawerState] = useState<AccessStatusDrawerState>({ kind: "closed" });
  const [selectedMaterials, setSelectedMaterials] = useState<Record<string, ConsoleMaterialProjection>>({});
  const [auditPage, setAuditPage] = useState<ConsoleLibraryAuditPage | undefined>(undefined);
  const [auditFailed, setAuditFailed] = useState(false);
  const [withdrawalState, setWithdrawalState] = useState<WithdrawalState>("idle");
  const [withdrawalError, setWithdrawalError] = useState<string | undefined>(undefined);
  const [dryRun, setDryRun] = useState<MaterialChangeDryRun | undefined>(undefined);
  const [withdrawalModalOpen, setWithdrawalModalOpen] = useState(false);
  const [requestStatus, setRequestStatus] = useState<MaterialChangeRequestStatus | undefined>(undefined);
  const [requestError, setRequestError] = useState<string | undefined>(undefined);
  const [countdownNow, setCountdownNow] = useState(() => Date.now());

  const mountedRef = useRef(true);
  const listSeqRef = useRef(0);
  const drawerSeqRef = useRef(0);
  const drawerControllerRef = useRef<AbortController | undefined>(undefined);
  const withdrawalSeqRef = useRef(0);
  const withdrawalKeyRef = useRef<{ token: string; key: string } | undefined>(undefined);
  const requestControllerRef = useRef<AbortController | undefined>(undefined);

  const currentCursor = cursorHistory[cursorHistory.length - 1];
  const currentPageNumber = cursorHistory.length;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      drawerControllerRef.current?.abort();
      requestControllerRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    const seq = ++listSeqRef.current;
    const controller = new AbortController();
    setListState("loading");
    setConflictCode(undefined);

    void fetchConsoleMaterials({
      limit,
      cursor: currentCursor,
      signal: controller.signal,
    }).then((result) => {
      if (!mountedRef.current || controller.signal.aborted || seq !== listSeqRef.current) return;
      if (result.state === "authenticated") {
        setPage(result.page);
        setListState("ready");
      } else if (result.state === "conflict") {
        setConflictCode(result.code);
        setListState("conflict");
      } else {
        setListState(result.state);
      }
    });

    return () => controller.abort();
  }, [limit, currentCursor, reloadTick]);

  useEffect(() => {
    if (!canWithdraw) {
      setAuditPage(undefined);
      setAuditFailed(false);
      return;
    }
    setAuditFailed(false);
    const controller = new AbortController();
    void fetchConsoleLibraryAudit({ limit: 1, signal: controller.signal }).then((result) => {
      if (controller.signal.aborted || !mountedRef.current) return;
      if (result.state === "authenticated") {
        setAuditPage(result.page);
        setAuditFailed(false);
      } else {
        setAuditPage(undefined);
        setAuditFailed(true);
      }
    });
    return () => controller.abort();
  }, [canWithdraw, reloadTick]);

  useEffect(() => {
    const hasExpiringState = Boolean(dryRun?.confirmation_expires_at || requestStatus?.expires_at);
    if (!hasExpiringState) return;
    const timer = window.setInterval(() => setCountdownNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [dryRun?.confirmation_expires_at, requestStatus?.expires_at]);

  useEffect(() => {
    if (!requestStatus?.request_id || requestStatus.status !== "pending") return;
    const requestID = requestStatus.request_id;
    const controller = new AbortController();
    requestControllerRef.current?.abort();
    requestControllerRef.current = controller;
    let timer: number | undefined;
    const poll = async () => {
      const result = await fetchConsoleLibraryMaterialChangeRequest(requestID, { signal: controller.signal });
      if (controller.signal.aborted || !mountedRef.current) return;
      if (result.state === "authenticated") {
        setRequestStatus(result.request);
        if (result.request.status === "pending") timer = window.setTimeout(() => void poll(), 5000);
      } else if (result.state === "error") {
        setRequestError(withdrawalErrorMessage.error);
      }
    };
    timer = window.setTimeout(() => void poll(), 5000);
    return () => {
      if (timer !== undefined) window.clearTimeout(timer);
      controller.abort();
    };
  }, [requestStatus?.request_id, requestStatus?.status]);

  const restartFromFirstPage = useCallback(() => {
    setPage(undefined);
    setConflictCode(undefined);
    setCursorHistory((prev) => {
      if (prev.length === 1 && prev[0] === undefined) {
        setReloadTick((tick) => tick + 1);
        return prev;
      }
      return [undefined];
    });
  }, []);

  const refreshCurrentPage = useCallback(() => {
    setReloadTick((tick) => tick + 1);
  }, []);

  const handleLimitChange = useCallback((nextLimit: MaterialPageSize) => {
    setLimit(nextLimit);
    setPage(undefined);
    setConflictCode(undefined);
    setCursorHistory([undefined]);
  }, []);

  const goToNextPage = useCallback(() => {
    if (!page?.next_cursor || listState !== "ready") return;
    setCursorHistory((prev) => [...prev, page.next_cursor ?? undefined]);
  }, [page?.next_cursor, listState]);

  const goToPreviousPage = useCallback(() => {
    if (cursorHistory.length <= 1 || listState === "loading") return;
    setCursorHistory((prev) => prev.slice(0, -1));
  }, [cursorHistory.length, listState]);

  const inspectMaterial = useCallback(async (rawId: string) => {
    const materialId = rawId.trim();
    drawerControllerRef.current?.abort();
    const seq = ++drawerSeqRef.current;

    if (!isCanonicalMaterialUUID(materialId)) {
      setLookupError("资料 ID 格式无效，请输入规范的 UUID。");
      return;
    }

    setLookupError(null);
    const controller = new AbortController();
    drawerControllerRef.current = controller;
    setDrawerState({ kind: "loading", materialId });

    const result = await fetchConsoleMaterialAccessStatus(materialId, {
      signal: controller.signal,
    });
    if (!mountedRef.current || controller.signal.aborted || seq !== drawerSeqRef.current) return;

    if (result.state === "authenticated") {
      setDrawerState({ kind: "ready", material: result.material });
    } else {
      setDrawerState({ kind: result.state, materialId });
    }
  }, []);

  const closeDrawer = useCallback(() => {
    drawerControllerRef.current?.abort();
    drawerSeqRef.current += 1;
    setDrawerState({ kind: "closed" });
  }, []);

  const selectedMaterialList = Object.values(selectedMaterials);
  const activeReleaseID = page?.release_id ?? undefined;
  const activeReleaseSHA =
    activeReleaseID && auditPage?.active_release?.release_id === activeReleaseID
      ? auditPage.active_release.receipt_sha256
      : undefined;
  const confirmationSeconds = secondsUntil(dryRun?.confirmation_expires_at, countdownNow);
  const requestSeconds = secondsUntil(requestStatus?.expires_at, countdownNow);

  const toggleMaterial = useCallback((material: ConsoleMaterialProjection, checked: boolean) => {
    if (!canWithdraw || material.status !== "published") return;
    setSelectedMaterials((current) => {
      if (checked) return { ...current, [material.material_id]: material };
      const next = { ...current };
      delete next[material.material_id];
      return next;
    });
    setDryRun(undefined);
    setWithdrawalState("idle");
    setWithdrawalError(undefined);
  }, [canWithdraw]);

  const clearSelection = useCallback(() => {
    setSelectedMaterials({});
    setDryRun(undefined);
    setWithdrawalState("idle");
    setWithdrawalError(undefined);
  }, []);

  const runDryRun = useCallback(async () => {
    if (!canWithdraw || !activeReleaseID || !activeReleaseSHA || selectedMaterialList.length === 0) return;
    const sequence = ++withdrawalSeqRef.current;
    setWithdrawalState("loading");
    setWithdrawalError(undefined);
    setDryRun(undefined);
    const result = await dryRunConsoleLibraryMaterialChangeRequest({
      operation: "withdraw",
      expected_release_id: activeReleaseID,
      expected_release_sha256: activeReleaseSHA,
      materials: selectedMaterialList.map((material) => ({
        material_id: material.material_id,
        expected_sha256: material.sha256,
        expected_revision: material.revision,
      })),
    });
    if (!mountedRef.current || sequence !== withdrawalSeqRef.current) return;
    if (result.state === "authenticated") {
      setDryRun(result.dryRun);
      setWithdrawalState(result.dryRun.ready && result.dryRun.all_present && result.dryRun.all_match ? "ready" : "error");
      if (!result.dryRun.ready || !result.dryRun.all_present || !result.dryRun.all_match) {
        setWithdrawalError("活动版本或所选资料已变化，整批请求不会提交。请重新选择并执行校验。");
      }
      setWithdrawalModalOpen(true);
    } else {
      setWithdrawalState("error");
      setWithdrawalError(withdrawalErrorMessage[result.state] ?? withdrawalErrorMessage.unavailable);
    }
  }, [activeReleaseID, activeReleaseSHA, canWithdraw, selectedMaterialList]);

  const confirmWithdrawal = useCallback(async () => {
    if (!dryRun?.confirmation_token || !dryRun?.confirmation_expires_at || confirmationSeconds === 0 || !activeReleaseID || !activeReleaseSHA || selectedMaterialList.length === 0) return;
    if (withdrawalKeyRef.current?.token !== dryRun.confirmation_token) {
      withdrawalKeyRef.current = { token: dryRun.confirmation_token, key: createIdempotencyKey() };
    }
    const idempotencyKey = withdrawalKeyRef.current.key;
    setWithdrawalState("loading");
    setRequestError(undefined);
    const result = await confirmConsoleLibraryMaterialChangeRequest({
      operation: "withdraw",
      confirmation_token: dryRun.confirmation_token,
      expected_release_id: activeReleaseID,
      expected_release_sha256: activeReleaseSHA,
      materials: selectedMaterialList.map((material) => ({
        material_id: material.material_id,
        expected_sha256: material.sha256,
        expected_revision: material.revision,
      })),
    }, idempotencyKey);
    if (!mountedRef.current) return;
    if (result.request) setRequestStatus(result.request);
    if (result.state === "authenticated") {
      withdrawalKeyRef.current = undefined;
      setWithdrawalState("ready");
      setWithdrawalModalOpen(false);
      setDryRun(undefined);
      return;
    }
    setWithdrawalState("error");
    setRequestError(withdrawalErrorMessage[result.state] ?? withdrawalErrorMessage.error);
  }, [activeReleaseID, activeReleaseSHA, confirmationSeconds, dryRun, selectedMaterialList]);

  const renderRequestStatus = () => {
    if (!requestStatus && !requestError) return null;
    const status = requestStatus?.status;
    const statusMeta: Record<string, { color: string; label: string }> = {
      pending: { color: "processing", label: "待处理" },
      confirmed: { color: "success", label: "已确认" },
      expired: { color: "warning", label: "已过期" },
      rejected: { color: "error", label: "已拒绝" },
      conflict: { color: "error", label: "发生冲突" },
      unknown: { color: "default", label: "状态未知" },
    };
    const meta = status ? statusMeta[status] ?? statusMeta.unknown : undefined;
    return (
      <Card size="small" title="撤回请求状态" style={{ marginTop: 14 }}>
        {requestError && <Alert type="error" showIcon title={requestError} style={{ marginBottom: 12 }} />}
        {meta && (
          <Space orientation="vertical" size={8} style={{ width: "100%" }}>
            <Space wrap>
              <Tag color={meta.color}>{meta.label}</Tag>
              {requestStatus?.request_id && <span className="console-code-chip">{requestStatus.request_id}</span>}
              {status === "pending" && requestSeconds !== undefined && <Tag color="blue">剩余 {formatCountdown(requestSeconds)}</Tag>}
            </Space>
            <Typography.Text>
              {status === "pending"
                ? "请求已提交，待 root runner 处理。当前活动资料快照未改变，也不会直接激活新的 release。"
                : status === "confirmed"
                  ? "root runner 已确认这份请求。活动资料快照仍由后续发布流程处理，本页面不会直接激活 release。"
                  : status === "expired"
                    ? "请求已过期，未执行撤回。请重新选择当前活动快照中的资料并校验。"
                    : status === "rejected"
                      ? "root runner 拒绝了这份请求，活动资料快照保持不变。请查看逐资料原因。"
                      : status === "conflict"
                        ? "活动 release 或资料修订已变化，整批请求未执行。请刷新当前活动快照。"
                        : "暂时无法确认这份请求的最终状态，请稍后重试。"}
            </Typography.Text>
            {requestStatus?.items.length ? (
              <Space wrap size={[6, 6]}>
                {requestStatus.items.map((item) => (
                  <Tag key={item.material_id}>
                    {shortMaterialDigest(item.material_id, 8, 6)} · {item.status}
                    {item.reason ? ` · ${item.reason}` : ""}
                  </Tag>
                ))}
              </Space>
            ) : null}
          </Space>
        )}
      </Card>
    );
  };

  const renderCapabilityTags = (record: ConsoleMaterialProjection) => {
    const previewMeta = materialCapabilityMeta("preview", record.capabilities.preview);
    const downloadMeta = materialCapabilityMeta("download", record.capabilities.download);
    return (
      <Space size={[6, 6]} wrap>
        <Tag
          color={previewMeta.color}
          icon={record.capabilities.preview ? <EyeOutlined /> : <MinusCircleOutlined />}
          style={{ marginInlineEnd: 0 }}
        >
          {previewMeta.label}
        </Tag>
        <Tag
          color={downloadMeta.color}
          icon={record.capabilities.download ? <DownloadOutlined /> : <MinusCircleOutlined />}
          style={{ marginInlineEnd: 0 }}
        >
          {downloadMeta.label}
        </Tag>
      </Space>
    );
  };

  const columns: ColumnsType<ConsoleMaterialProjection> = [
    {
      title: "资料 ID",
      dataIndex: "material_id",
      width: 220,
      render: (value: string) => (
        <span className="console-code-chip" title={value}>
          {shortMaterialDigest(value, 13, 12)}
        </span>
      ),
    },
    {
      title: "版本修订",
      dataIndex: "revision",
      render: (value: string) => (
        <span className="console-code-chip" title={value}>
          {shortMaterialDigest(value, 14, 10)}
        </span>
      ),
    },
    {
      title: "SHA-256",
      dataIndex: "sha256",
      width: 170,
      render: (value: string) => (
        <span className="console-code-chip" title={value}>
          {shortMaterialDigest(value, 8, 8)}
        </span>
      ),
    },
    {
      title: "状态",
      dataIndex: "status",
      width: 100,
      render: (value: string) => {
        const meta = materialStatusMeta(value);
        return (
          <Tag color={meta.color} style={{ marginInlineEnd: 0 }}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: "访问级别",
      dataIndex: "access_level",
      width: 110,
      render: (value: string) => {
        const meta = materialAccessLevelMeta(value);
        return (
          <Tag color={meta.color} style={{ marginInlineEnd: 0 }}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: "预览 / 下载能力",
      key: "capabilities",
      width: 200,
      render: (_, record) => renderCapabilityTags(record),
    },
    {
      title: "操作",
      key: "inspect",
      width: 128,
      render: (_, record) => (
        <Button
          size="small"
          icon={<FileSearchOutlined />}
          onClick={() => void inspectMaterial(record.material_id)}
        >
          查看访问状态
        </Button>
      ),
    },
  ];

  const withdrawalControls = canWithdraw ? (
    <Card size="small" title="申请撤回当前活动资料" style={{ marginBottom: 14 }}>
      <Space orientation="vertical" size={10} style={{ width: "100%" }}>
        <Alert
          type="warning"
          showIcon
          title="这是提交给 root runner 的待处理请求"
          description="提交后不会立即下架资料，也不会直接激活新的 release。系统会先校验整批资料的活动 release、SHA-256 和版本修订。"
        />
        <Space wrap>
          <Tag color={activeReleaseSHA ? "blue" : auditFailed ? "error" : "warning"}>
            {activeReleaseSHA ? "已读取活动 release SHA" : auditFailed ? "活动 release SHA 读取失败，请刷新重试" : "正在读取活动 release SHA"}
          </Tag>
          <Typography.Text type="secondary">
            已选 {selectedMaterialList.length} 份资料
          </Typography.Text>
          <Button
            type="primary"
            disabled={!activeReleaseID || !activeReleaseSHA || selectedMaterialList.length === 0 || withdrawalState === "loading"}
            loading={withdrawalState === "loading"}
            onClick={() => void runDryRun()}
          >
            校验并预览撤回请求
          </Button>
          <Button disabled={selectedMaterialList.length === 0 || withdrawalState === "loading"} onClick={clearSelection}>
            清空选择
          </Button>
        </Space>
        {withdrawalError && <Alert type="error" showIcon title={withdrawalError} />}
        {dryRun && (
          <Alert
            type={dryRun.ready && dryRun.all_present && dryRun.all_match ? "success" : "error"}
            showIcon
            title={
              dryRun.ready && dryRun.all_present && dryRun.all_match
                ? `整批校验通过 · 全部 ${dryRun.candidate_diffs.length} 份资料匹配`
                : "整批校验未通过 · 不会提交部分资料"
            }
            description={
              dryRun.confirmation_expires_at
                ? `确认令牌剩余 ${formatCountdown(confirmationSeconds)}。请在有效期内打开确认窗口并提交。`
                : "请重新选择当前活动快照中的资料并执行校验。"
            }
          />
        )}
        {renderRequestStatus()}
      </Space>
    </Card>
  ) : null;

  const activeReleaseContent = (
    <Card
      size="small"
      title={
        <Space size={8} wrap>
          <span>当前已激活资料版本（只读）</span>
          <Tag color="blue" style={{ marginInlineEnd: 0 }}>
            只读视图
          </Tag>
        </Space>
      }
      extra={
        <Button
          size="small"
          icon={<ReloadOutlined />}
          loading={listState === "loading"}
          onClick={restartFromFirstPage}
        >
          刷新版本
        </Button>
      }
    >
      <Descriptions bordered size="small" column={{ xs: 1, sm: 2, lg: 3 }}>
        <Descriptions.Item label="Active Release">
          {page?.release_id ? (
            <span className="console-code-chip" title={page.release_id}>
              {isCompact ? shortMaterialDigest(page.release_id, 10, 8) : page.release_id}
            </span>
          ) : listState === "loading" ? (
            <span className="console-secondary-text">正在读取…</span>
          ) : listState === "ready" ? (
            <Tag color="warning" style={{ marginInlineEnd: 0 }}>
              暂无已激活版本
            </Tag>
          ) : (
            <Tag color="default" style={{ marginInlineEnd: 0 }}>
              暂未确认
            </Tag>
          )}
        </Descriptions.Item>
        <Descriptions.Item label="投影检查时间">
          {page?.checked_at ? localDateTimeSeconds(page.checked_at) : "—"}
        </Descriptions.Item>
        <Descriptions.Item label="当前页资料数">
          {page ? `第 ${currentPageNumber} 页 · ${page.materials.length} 条` : "—"}
        </Descriptions.Item>
      </Descriptions>
    </Card>
  );

  const materialsTabBody = (
    <Space orientation="vertical" size={14} style={{ width: "100%" }}>
      <Alert
        type="info"
        showIcon
        title="只读目录投影"
        description="仅展示当前已激活快照中的公开修订、SHA-256、状态、访问级别与预览/下载能力，不展示对象存储路径或签名链接。"
      />

      {withdrawalControls}

      <div
        style={{
          display: "flex",
          flexWrap: "wrap",
          gap: 10,
          alignItems: "center",
          justifyContent: "space-between",
        }}
      >
        <Space wrap size={8} style={{ flex: "1 1 260px", minWidth: 0 }}>
          <Input
            allowClear
            prefix={<SearchOutlined />}
            aria-label="按资料 UUID 查询访问状态"
            placeholder="输入资料 UUID 查询访问状态…"
            value={lookupInput}
            onChange={(event) => {
              setLookupInput(event.target.value);
              if (lookupError) setLookupError(null);
            }}
            onPressEnter={() => void inspectMaterial(lookupInput)}
            style={{ width: "100%", maxWidth: 320, minWidth: 0 }}
          />
          <Button
            icon={<FileSearchOutlined />}
            onClick={() => void inspectMaterial(lookupInput)}
          >
            查询访问状态
          </Button>
        </Space>

        <Space wrap size={8}>
          <span className="console-secondary-text" style={{ fontSize: 13 }}>
            每页条数
          </span>
          <Select<MaterialPageSize>
            aria-label="每页条数"
            value={limit}
            onChange={handleLimitChange}
            options={MATERIAL_PAGE_SIZE_OPTIONS.map((value) => ({
              value,
              label: `${value} 条`,
            }))}
            style={{ width: 92 }}
          />
          <Button
            icon={<ReloadOutlined />}
            loading={listState === "loading"}
            onClick={refreshCurrentPage}
          >
            刷新本页
          </Button>
        </Space>
      </div>

      {lookupError && <Alert type="warning" showIcon title={lookupError} />}

      {listState === "conflict" && (
        <Alert
          type="warning"
          showIcon
          title={
            conflictCode === "MATERIAL_CURSOR_VERSION_CONFLICT"
              ? "已激活资料版本已切换，当前分页游标已失效"
              : "分页状态发生冲突"
          }
          description="为保证同一页内数据来自同一个已激活版本，请从第一页重新加载资料目录。"
          action={
            <Button type="primary" size="small" onClick={restartFromFirstPage}>
              从第一页重新加载
            </Button>
          }
        />
      )}

      {listState === "invalid" && (
        <Alert
          type="warning"
          showIcon
          title="分页参数或游标无效"
          description="当前分页上下文无法继续读取，请从第一页重新加载。"
          action={
            <Button type="primary" size="small" onClick={restartFromFirstPage}>
              从第一页重新加载
            </Button>
          }
        />
      )}

      {(listState === "denied" || listState === "signed_out" || listState === "unavailable") && (
        <ModuleStateView
          state={listState}
          loadingText="正在读取分页资料目录…"
          deniedTitle="没有资料目录读取权限"
          unavailableTitle="暂时无法读取分页资料目录"
          unavailableDescription="读取只读资料目录失败，不影响学生端公开目录访问，请稍后重试。"
          onRetry={restartFromFirstPage}
        />
      )}

      {listState === "loading" && !page && (
        <ModuleStateView state="loading" loadingText="正在读取分页资料目录…" />
      )}

      {page && (listState === "ready" || listState === "loading") && (
        <>
          {page.materials.length === 0 ? (
            <Empty
              description={
                page.release_id
                  ? "当前页暂无可展示的公开资料记录。"
                  : "当前暂无已激活的资料发布版本。"
              }
            />
          ) : isCompact ? (
            <Space orientation="vertical" size={10} style={{ width: "100%" }}>
              {page.materials.map((item) => {
                const statusMeta = materialStatusMeta(item.status);
                const accessMeta = materialAccessLevelMeta(item.access_level);
                return (
                  <article
                    key={item.material_id}
                    className="console-material-mobile-card"
                    aria-label={`资料 ${item.material_id}`}
                  >
                    {canWithdraw && (
                      <Checkbox
                        checked={Boolean(selectedMaterials[item.material_id])}
                        disabled={item.status !== "published"}
                        onChange={(event) => toggleMaterial(item, event.target.checked)}
                      >
                        选择撤回
                      </Checkbox>
                    )}
                    <Space size={[6, 6]} wrap>
                      <Tag color={statusMeta.color} style={{ marginInlineEnd: 0 }}>
                        {statusMeta.label}
                      </Tag>
                      <Tag color={accessMeta.color} style={{ marginInlineEnd: 0 }}>
                        {accessMeta.label}
                      </Tag>
                    </Space>
                    <div className="console-material-meta-grid">
                      <span className="console-material-meta-label">资料 ID</span>
                      <span className="console-material-meta-value">
                        <span className="console-code-chip">{item.material_id}</span>
                      </span>
                      <span className="console-material-meta-label">版本修订</span>
                      <span className="console-material-meta-value">
                        <span className="console-code-chip">{item.revision}</span>
                      </span>
                      <span className="console-material-meta-label">SHA-256</span>
                      <span className="console-material-meta-value">
                        <span className="console-code-chip" title={item.sha256}>
                          {shortMaterialDigest(item.sha256, 12, 10)}
                        </span>
                      </span>
                      <span className="console-material-meta-label">能力状态</span>
                      <span className="console-material-meta-value">
                        {renderCapabilityTags(item)}
                      </span>
                    </div>
                    <Button
                      block
                      size="small"
                      icon={<FileSearchOutlined />}
                      style={{ marginTop: 12 }}
                      onClick={() => void inspectMaterial(item.material_id)}
                    >
                      查看访问状态
                    </Button>
                  </article>
                );
              })}
            </Space>
          ) : (
            <Table
              rowKey="material_id"
              columns={columns}
              dataSource={page.materials}
              loading={listState === "loading"}
              pagination={false}
              rowSelection={
                canWithdraw
                  ? {
                      selectedRowKeys: selectedMaterialList.map((material) => material.material_id),
                      getCheckboxProps: (record) => ({ disabled: record.status !== "published" }),
                      onChange: (_keys, rows) => {
                        const currentPageIDs = new Set(page.materials.map((material) => material.material_id));
                        const next = Object.fromEntries(
                          Object.entries(selectedMaterials).filter(([materialID]) => !currentPageIDs.has(materialID)),
                        );
                        for (const row of rows) next[row.material_id] = row;
                        setSelectedMaterials(next);
                        setDryRun(undefined);
                        setWithdrawalState("idle");
                        setWithdrawalError(undefined);
                      },
                    }
                  : undefined
              }
              scroll={{ x: "max-content" }}
            />
          )}

          <div
            style={{
              display: "flex",
              flexWrap: "wrap",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 10,
              paddingTop: 4,
            }}
          >
            <Typography.Text type="secondary" style={{ fontSize: 13 }}>
              第 {currentPageNumber} 页 · 本页 {page.materials.length} 条 ·{" "}
              {page.next_cursor ? "还有下一页" : "已到最后一页"}
            </Typography.Text>
            <Space wrap size={8}>
              <Button
                size="small"
                disabled={currentPageNumber <= 1 || listState === "loading"}
                onClick={restartFromFirstPage}
              >
                回到第一页
              </Button>
              <Button
                size="small"
                disabled={currentPageNumber <= 1 || listState === "loading"}
                onClick={goToPreviousPage}
              >
                上一页
              </Button>
              <Button
                size="small"
                type="primary"
                disabled={!page.next_cursor || listState === "loading"}
                onClick={goToNextPage}
              >
                下一页
              </Button>
            </Space>
          </div>
        </>
      )}
    </Space>
  );

  const evidenceTabBody = (
    <Space orientation="vertical" size={14} style={{ width: "100%" }}>
      <Alert
        type="info"
        showIcon
        title="只读审计与发布证据入口"
        description="下方已接入只读发布审计投影与发布证据追踪（不阻塞发布），供核查当前活动版本与切换记录。"
      />
      <LibraryAuditPanel />
      <MaterialsReleaseEvidencePanel />
      <LibraryReleaseChangePanel changeRequestsReady={changeRequestsReady} />
    </Space>
  );

  return (
    <Space orientation="vertical" size={16} style={{ width: "100%", marginTop: 16 }}>
      {activeReleaseContent}

      <Card styles={{ body: { padding: isCompact ? 14 : 20 } }}>
        <Tabs
          items={
            showEvidenceTab
              ? [
                  {
                    key: "materials",
                    label: "分页资料目录",
                    children: materialsTabBody,
                  },
                  {
                    key: "evidence",
                    label: "发布证据与审计",
                    children: evidenceTabBody,
                  },
                ]
              : [
                  {
                    key: "materials",
                    label: "分页资料目录",
                    children: materialsTabBody,
                  },
                ]
          }
        />
      </Card>

      <Modal
        open={withdrawalModalOpen}
        title="确认提交资料撤回请求"
        onCancel={() => {
          if (withdrawalState !== "loading") setWithdrawalModalOpen(false);
        }}
        okText="提交撤回请求"
        cancelText="返回修改"
        onOk={() => void confirmWithdrawal()}
        okButtonProps={{
          disabled:
            withdrawalState === "loading" ||
            !dryRun?.ready ||
            !dryRun.all_present ||
            !dryRun.all_match ||
            !dryRun.confirmation_token ||
            confirmationSeconds === 0,
          loading: withdrawalState === "loading",
        }}
        centered
        width={isCompact ? "calc(100vw - 24px)" : 620}
        styles={{ body: { maxHeight: "min(62vh, 560px)", overflowY: "auto", overflowX: "hidden" } }}
      >
        {dryRun && (
          <Space orientation="vertical" size={12} style={{ width: "100%" }}>
            <Alert
              type="warning"
              showIcon
              title="提交后仍需 root runner 处理"
              description="这一步只会创建待处理请求，不代表资料已经下架，也不会直接激活 release。"
            />
            <Descriptions bordered size="small" column={1}>
              <Descriptions.Item label="Expected release">
                <span className="console-code-chip" style={{ overflowWrap: "anywhere" }}>{dryRun.expected_release_id}</span>
              </Descriptions.Item>
              <Descriptions.Item label="Expected release SHA-256">
                <span className="console-code-chip" style={{ overflowWrap: "anywhere" }}>{dryRun.expected_release_sha256}</span>
              </Descriptions.Item>
              <Descriptions.Item label="确认令牌有效期">
                <Tag color={confirmationSeconds === 0 ? "error" : "blue"}>
                  {confirmationSeconds === 0 ? "已过期" : `剩余 ${formatCountdown(confirmationSeconds)}`}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="批量校验结果">
                <Tag color={dryRun.all_present && dryRun.all_match ? "success" : "error"}>
                  {dryRun.all_present && dryRun.all_match ? "全有且全部匹配" : "全批未通过，不提交部分资料"}
                </Tag>
              </Descriptions.Item>
            </Descriptions>
            <Space orientation="vertical" size={8} style={{ width: "100%" }}>
              {dryRun.candidate_diffs.map((candidate) => (
                <Card key={candidate.material_id} size="small" styles={{ body: { padding: 10 } }}>
                  <Space orientation="vertical" size={4} style={{ width: "100%" }}>
                    <Typography.Text strong>{shortMaterialDigest(candidate.material_id, 12, 10)}</Typography.Text>
                    <Typography.Text type="secondary" style={{ overflowWrap: "anywhere" }}>
                      expected revision · {candidate.expected_revision}
                    </Typography.Text>
                    <Typography.Text type="secondary" style={{ overflowWrap: "anywhere" }}>
                      expected SHA-256 · {shortMaterialDigest(candidate.expected_sha256, 12, 10)}
                    </Typography.Text>
                    <Tag color={candidate.result === "match" ? "success" : "error"}>
                      {candidate.result === "match" ? "匹配" : candidate.reason ?? candidate.result}
                    </Tag>
                  </Space>
                </Card>
              ))}
            </Space>
          </Space>
        )}
      </Modal>

      <Drawer
        open={drawerState.kind !== "closed"}
        title="单资料访问状态（只读）"
        onClose={closeDrawer}
        size="default"
        styles={{ wrapper: { maxWidth: "100vw" } }}
      >
        {drawerState.kind === "loading" && (
          <div
            role="status"
            aria-busy="true"
            style={{
              display: "flex",
              flexDirection: "column",
              alignItems: "center",
              gap: 12,
              padding: "40px 0",
            }}
          >
            <Spin size="large" />
            <span className="console-secondary-text">正在查询单资料访问状态…</span>
          </div>
        )}

        {drawerState.kind === "ready" && (
          <Space orientation="vertical" size={14} style={{ width: "100%" }}>
            <Alert
              type="info"
              showIcon
              icon={<CheckCircleOutlined />}
              title="只读能力快照"
              description="此查询仅反映当前已激活快照的访问能力，不签发预览或下载链接，也不返回对象存储路径或签名地址。"
            />
            <Descriptions bordered size="small" column={1}>
              <Descriptions.Item label="资料 ID">
                <span className="console-code-chip">{drawerState.material.material_id}</span>
              </Descriptions.Item>
              <Descriptions.Item label="已激活版本">
                <span className="console-code-chip">{drawerState.material.release_id}</span>
              </Descriptions.Item>
              <Descriptions.Item label="版本修订">
                <span className="console-code-chip">{drawerState.material.revision}</span>
              </Descriptions.Item>
              <Descriptions.Item label="SHA-256">
                <span className="console-code-chip">{drawerState.material.sha256}</span>
              </Descriptions.Item>
              <Descriptions.Item label="发布状态">
                <Tag color={materialStatusMeta(drawerState.material.status).color}>
                  {materialStatusMeta(drawerState.material.status).label}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="访问级别">
                <Tag color={materialAccessLevelMeta(drawerState.material.access_level).color}>
                  {materialAccessLevelMeta(drawerState.material.access_level).label}
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="在线预览能力">
                <Tag
                  color={
                    materialCapabilityMeta("preview", drawerState.material.capabilities.preview)
                      .color
                  }
                  icon={
                    drawerState.material.capabilities.preview ? (
                      <EyeOutlined />
                    ) : (
                      <MinusCircleOutlined />
                    )
                  }
                >
                  {
                    materialCapabilityMeta("preview", drawerState.material.capabilities.preview)
                      .label
                  }
                </Tag>
              </Descriptions.Item>
              <Descriptions.Item label="文件下载能力">
                <Tag
                  color={
                    materialCapabilityMeta("download", drawerState.material.capabilities.download)
                      .color
                  }
                  icon={
                    drawerState.material.capabilities.download ? (
                      <DownloadOutlined />
                    ) : (
                      <MinusCircleOutlined />
                    )
                  }
                >
                  {
                    materialCapabilityMeta("download", drawerState.material.capabilities.download)
                      .label
                  }
                </Tag>
              </Descriptions.Item>
            </Descriptions>
            <Button
              icon={<ReloadOutlined />}
              onClick={() => void inspectMaterial(drawerState.material.material_id)}
            >
              重新查询访问状态
            </Button>
          </Space>
        )}

        {drawerState.kind === "not_found" && (
          <Alert
            type="warning"
            showIcon
            title="当前已激活版本中未找到该资料"
            description={`资料 ID ${drawerState.materialId} 不在当前已激活快照中，可能尚未发布或版本已切换。`}
          />
        )}

        {drawerState.kind === "invalid" && (
          <Alert
            type="warning"
            showIcon
            title="资料 ID 格式无效"
            description="请输入规范的 UUID 格式后重新查询。"
          />
        )}

        {(drawerState.kind === "denied" ||
          drawerState.kind === "signed_out" ||
          drawerState.kind === "unavailable") && (
          <ModuleStateView
            state={drawerState.kind}
            deniedTitle="没有资料访问状态查询权限"
            unavailableTitle="暂时无法查询单资料访问状态"
            onRetry={() => void inspectMaterial(drawerState.materialId)}
          />
        )}
      </Drawer>
    </Space>
  );
}
