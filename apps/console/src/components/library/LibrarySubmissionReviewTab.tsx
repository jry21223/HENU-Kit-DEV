import { EyeOutlined, LinkOutlined, ReloadOutlined } from "@ant-design/icons";
import { Alert, Button, Popconfirm, Select, Space, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  formatByteSize,
  safeGithubPrUrl,
  SUBMISSION_MATERIAL_TYPE_LABELS,
  SUBMISSION_SOURCE_TYPE_LABELS,
  SUBMISSION_STATUS_META,
  SUBMISSION_STATUS_OPTIONS,
} from "@/components/library/librarySubmissionConstants";
import { LibrarySubmissionReviewDrawer } from "@/components/library/LibrarySubmissionReviewDrawer";
import { ModuleStateView } from "@/components/ModuleStateView";
import {
  approveLibrarySubmission,
  fetchLibrarySubmissionDetail,
  fetchLibrarySubmissions,
  type ConsoleLibrarySubmission,
  type LibrarySubmissionStatus,
} from "@/lib/console-extensions";
import {
  isHardHoldFinding, readPreflightReport, submissionTriage, type PreflightFile, type Triage,
} from "@/components/library/librarySubmissionPreflight";
import { localDateTimeSeconds } from "@/lib/format";

const TRIAGE_META: Record<Triage, { label: string; color: string }> = {
  unreviewed: { label: "未预审", color: "default" },
  needs_evidence: { label: "待补证据", color: "warning" },
  hold: { label: "暂缓公开", color: "error" },
  ready: { label: "可人工确认", color: "processing" },
};

function reportKey(item: { sha256: string; byte_size: number }) {
  return `${item.sha256}:${item.byte_size}`;
}

export function LibrarySubmissionReviewTab({ canReview }: { canReview: boolean }) {
  const [statusFilter, setStatusFilter] = useState<"all" | LibrarySubmissionStatus>("all");
  const [state, setState] = useState<"loading" | "ready" | "signed_out" | "denied" | "unavailable">("loading");
  const [submissions, setSubmissions] = useState<ConsoleLibrarySubmission[]>([]);
  const [selectedId, setSelectedId] = useState<string>();
  const [reports, setReports] = useState(new Map<string, PreflightFile>());
  const [preflightFilter, setPreflightFilter] = useState<"all" | Triage>("all");
  const [checked, setChecked] = useState<string[]>([]);
  const [preflightMessage, setPreflightMessage] = useState<{ type: "info" | "warning" | "error"; text: string }>();
  const [batchBusy, setBatchBusy] = useState(false);
  const [importBusy, setImportBusy] = useState(false);
  const listReady = useRef(false);
  const validReport = useRef(false);
  const actionGeneration = useRef(0);
  const runningBatch = useRef(false);
  const importSequence = useRef(0);
  const reportInput = useRef<HTMLInputElement>(null);
  const approvalKeys = useRef(new Map<string, string>());
  const seqRef = useRef(0);
  const mountedRef = useRef(true);

  const load = useCallback(async (status: "all" | LibrarySubmissionStatus) => {
    const seq = ++seqRef.current;
    listReady.current = false;
    actionGeneration.current++;
    setChecked([]);
    setState("loading");
    const result = await fetchLibrarySubmissions({ status, limit: 100 });
    if (!mountedRef.current || seq !== seqRef.current) return;
    if (result.state === "authenticated") {
      setSubmissions(result.data);
      listReady.current = true;
      setState("ready");
    } else {
      setState(result.state === "not_found" ? "unavailable" : result.state);
    }
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    void load(statusFilter);
    return () => {
      mountedRef.current = false;
      listReady.current = false;
      actionGeneration.current++;
    };
  }, [load, statusFilter]);

  const sha256Counts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const item of submissions) {
      if (item.status === "rejected" || item.status === "withdrawn") continue;
      counts.set(item.sha256, (counts.get(item.sha256) ?? 0) + 1);
    }
    return counts;
  }, [submissions]);

  const triage = (item: ConsoleLibrarySubmission) =>
    submissionTriage(item, reports.get(reportKey(item)), sha256Counts.get(item.sha256) ?? 0);
  const visible = submissions.filter(item => preflightFilter === "all"
    || (item.status === "pending_review" && triage(item).state === preflightFilter));
  const eligible = state === "ready" && !importBusy && validReport.current && !selectedId
    ? visible.filter(item => checked.includes(item.id)
      && item.status === "pending_review" && triage(item).state === "ready") : [];
  const renderedGeneration = actionGeneration.current;

  async function importReport(file: File) {
    if (!canReview || runningBatch.current) return;
    const attempt = ++importSequence.current;
    actionGeneration.current++;
    validReport.current = false;
    setImportBusy(true);
    setChecked([]);
    setPreflightMessage(undefined);
    try {
      if (file.size > 2_000_000) throw new Error("oversize report");
      const report = readPreflightReport(JSON.parse(await file.text()));
      if (attempt !== importSequence.current || runningBatch.current) return;
      // An existing hold stays visible if a second report omits the same risk.
      // Remediated copies have different bytes and are evaluated separately.
      setReports(previous => {
        const combined = new Map([...report.values()].map(item => [reportKey(item), item]));
        for (const [key, item] of previous) {
          const newer = combined.get(key);
          const findings = item.findings.filter(finding => isHardHoldFinding(finding.code));
          if (findings.length) combined.set(key, newer
            ? { ...newer, findings: [...newer.findings, ...findings.filter(finding => !newer.findings.some(x => x.code === finding.code && x.page === finding.page))] }
            : item);
        }
        return combined;
      });
      validReport.current = true;
      setPreflightMessage({ type: "info", text: `报告包含 ${report.size} 份文件；列表只采用 SHA-256 和大小均匹配的条目。` });
    } catch {
      if (attempt !== importSequence.current) return;
      setPreflightMessage({ type: "error", text: "无法读取预审报告，批量确认已暂停。请重新生成报告再导入。" });
    } finally {
      if (attempt === importSequence.current) setImportBusy(false);
    }
  }

  async function approveBatch() {
    if (!canReview || runningBatch.current || !listReady.current || !validReport.current
      || renderedGeneration !== actionGeneration.current || eligible.length < 1 || eligible.length > 20) return;
    runningBatch.current = true;
    const stillCurrent = () => mountedRef.current && listReady.current && renderedGeneration === actionGeneration.current;
    setBatchBusy(true);
    let dispatched = 0;
    let skipped = 0;
    let failed = 0;
    let uncertain = 0;
    try {
      for (const item of eligible) {
        if (!stillCurrent()) break;
        const current = await fetchLibrarySubmissionDetail(item.id);
        if (!stillCurrent()) break;
        if (current.state === "signed_out" || current.state === "denied" || current.state === "unavailable") {
          uncertain = eligible.length - dispatched - skipped - failed;
          break;
        }
        if (current.state !== "authenticated" || current.data.id !== item.id
          || current.data.version !== item.version || current.data.sha256 !== item.sha256
          || current.data.byte_size !== item.byte_size
          || current.data.status !== "pending_review" || triage(current.data).state !== "ready") {
          skipped++;
          continue;
        }
        const key = `${item.id}:${item.version}`;
        if (!approvalKeys.current.has(key)) {
          if (approvalKeys.current.size >= 500) approvalKeys.current.clear();
          approvalKeys.current.set(key, crypto.randomUUID());
        }
        const result = await approveLibrarySubmission(item.id, {
          version: item.version,
          review_note: "审核人已确认来源与公开许可；采用同一文件的预审报告。",
        }, approvalKeys.current.get(key)!);
        if (result.state === "succeeded" && result.data.id === item.id && result.data.sha256 === item.sha256) {
          handleUpdated(result.data);
          if (result.data.status === "pr_creating" || result.data.status === "pr_open") dispatched++;
          else failed++;
        } else if (result.state === "conflict" || result.state === "not_found") {
          skipped++;
        } else {
          uncertain = eligible.length - dispatched - skipped - failed;
          break;
        }
      }
    } catch {
      uncertain = eligible.length - dispatched - skipped - failed;
    } finally {
      runningBatch.current = false;
      if (mountedRef.current) {
        if (!stillCurrent()) uncertain = eligible.length - dispatched - skipped - failed;
        setBatchBusy(false);
        setChecked([]);
        setPreflightMessage({
          type: skipped || failed || uncertain ? "warning" : "info",
          text: `已进入 PR 流程 ${dispatched} 份，已跳过 ${skipped} 份，未进入 PR 流程 ${failed} 份${uncertain ? `，状态待核或未处理 ${uncertain} 份，请刷新查看` : ""}。尚未发布到 Kit。`,
        });
        void load(statusFilter);
      }
    }
  }

  const selectedSubmission = useMemo(
    () => submissions.find((item) => item.id === selectedId),
    [selectedId, submissions],
  );

  const handleUpdated = useCallback((updated: ConsoleLibrarySubmission) => {
    setSubmissions((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
  }, []);

  const columns: ColumnsType<ConsoleLibrarySubmission> = [
    {
      title: "投稿资料",
      key: "material",
      render: (_, item) => (
        <div style={{ minWidth: 180, overflowWrap: "anywhere" }}>
          <Space wrap size={6}>
            <Typography.Text strong>{item.title}</Typography.Text>
            <Tag>{SUBMISSION_MATERIAL_TYPE_LABELS[item.material_type] ?? item.material_type}</Tag>
          </Space>
          <div style={{ fontSize: 12, color: "#64748b", marginTop: 4 }}>
            {item.subject} · {item.proposed_filename}
          </div>
        </div>
      ),
    },
    {
      title: "预审",
      key: "preflight",
      render: (_, item) => {
        if (item.status !== "pending_review" || !canReview) return "—";
        const result = triage(item);
        const meta = TRIAGE_META[result.state];
        return <Space orientation="vertical" size={4}>
          <Tag color={meta.color}>{meta.label}</Tag>
          {result.notes.length > 0 && <Typography.Text type="secondary">{result.notes[0]}</Typography.Text>}
          {result.notes.length > 1 && <details><summary>查看全部</summary>
            <ul>{result.notes.map((note, index) => <li key={index}>{note}</li>)}</ul>
          </details>}
        </Space>;
      },
    },
    {
      title: "状态与 PR",
      key: "status",
      render: (_, item) => {
        const meta = SUBMISSION_STATUS_META[item.status] ?? { label: item.status, color: "default" };
        const prUrl = safeGithubPrUrl(item.github_pr_url);
        return (
          <Space orientation="vertical" size={4}>
            <Space size={6} wrap>
              <Tag color={meta.color}>{meta.label}</Tag>
              {prUrl && (
                <a href={prUrl} target="_blank" rel="noopener noreferrer">
                  <LinkOutlined /> PR #{item.github_pr_number ?? "链接"}
                </a>
              )}
            </Space>
            {item.status === "pr_failed" && item.pr_error && (
              <Typography.Text type="danger" style={{ fontSize: 12 }}>
                {item.pr_error}
              </Typography.Text>
            )}
          </Space>
        );
      },
    },
    {
      title: "文件与 SHA-256",
      key: "file",
      render: (_, item) => {
        const dupCount = sha256Counts.get(item.sha256) ?? 0;
        const duplicateHint = dupCount > 1;
        const prDupError = Boolean(item.pr_error && /DUPLICATE|重复/i.test(item.pr_error));
        return (
          <Space orientation="vertical" size={2}>
            <span>{formatByteSize(item.byte_size)}</span>
            <Space size={4} wrap>
              <Typography.Text code style={{ whiteSpace: "nowrap" }} title={item.sha256}>
                {item.sha256.slice(0, 12)}…
              </Typography.Text>
              {prDupError && <Tag color="error">入库重复冲突</Tag>}
              {!prDupError && duplicateHint && <Tag color="warning">同哈希多条</Tag>}
            </Space>
          </Space>
        );
      },
    },
    {
      title: "署名与来源",
      key: "attribution",
      render: (_, item) => (
        <Space orientation="vertical" size={2}>
          <span>
            {item.attribution_mode === "named" ? `实名：${item.public_display_name}` : "匿名"} ·{" "}
            {item.attribution_role === "author" ? "原作者" : "整理"}
          </span>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {SUBMISSION_SOURCE_TYPE_LABELS[item.source_type] ?? item.source_type}
          </Typography.Text>
          <Typography.Text type="secondary" code style={{ fontSize: 11 }}>
            {item.submitter_user_id}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: "时间",
      key: "timestamps",
      render: (_, item) => (
        <Space orientation="vertical" size={2} style={{ fontSize: 12 }}>
          <span>提交：{localDateTimeSeconds(item.created_at)}</span>
          <span style={{ color: "#64748b" }}>审核：{localDateTimeSeconds(item.reviewed_at)}</span>
        </Space>
      ),
    },
    {
      title: "操作",
      key: "actions",
      width: 110,
      render: (_, item) => (
        <Button
          size="small"
          icon={<EyeOutlined />}
          disabled={batchBusy}
          onClick={() => { actionGeneration.current++; setChecked([]); setSelectedId(item.id); }}
        >
          {canReview && (item.status === "pending_review" || item.status === "pr_failed")
            ? "审核处理"
            : "查看详情"}
        </Button>
      ),
    },
  ];

  return (
    <Space orientation="vertical" size={16} style={{ width: "100%" }}>
      {!canReview && (
        <Alert
          type="info"
          showIcon
          title="当前账号仅具备查看权限"
          description="查看投稿列表仅需 library.read；临时下载、通过、驳回与重试 PR 操作需授予 library.review 权限。"
        />
      )}

      <Space wrap style={{ justifyContent: "space-between", width: "100%" }}>
        <Space wrap>
          <span>状态筛选：</span>
          <Select
            aria-label="投稿状态筛选"
            style={{ minWidth: 220 }}
            value={statusFilter}
            options={SUBMISSION_STATUS_OPTIONS}
            onChange={(value) => { listReady.current = false; actionGeneration.current++; setStatusFilter(value); setChecked([]); }}
            disabled={batchBusy}
          />
        </Space>
        <Button
          aria-label="刷新投稿列表"
          icon={<ReloadOutlined />}
          loading={state === "loading"}
          disabled={batchBusy}
          onClick={() => void load(statusFilter)}
        >
          刷新投稿列表
        </Button>
      </Space>

      {canReview && (
        <Space orientation="vertical" size={8} style={{ width: "100%" }}>
          <Space wrap>
            <Select<"all" | Triage>
              aria-label="预审筛选"
              value={preflightFilter}
              options={[{ value: "all", label: "全部预审状态" }, ...Object.entries(TRIAGE_META).map(([value, meta]) => ({ value: value as Triage, label: meta.label }))]}
              onChange={(value) => { actionGeneration.current++; setPreflightFilter(value); setChecked([]); }}
              disabled={batchBusy}
              style={{ minWidth: 150 }}
            />
            <Button onClick={() => reportInput.current?.click()} disabled={batchBusy} loading={importBusy}>导入预审报告</Button>
            <input ref={reportInput} hidden aria-label="本地预审报告" type="file" accept=".json,application/json" disabled={batchBusy}
              onChange={event => {
                const file = event.currentTarget.files?.[0];
                if (file) void importReport(file);
                event.currentTarget.value = "";
              }}
            />
            {eligible.length > 0 && <Popconfirm
              title={`确认 ${eligible.length} 份投稿进入 PR 流程？`}
              description={<div style={{ maxWidth: 360 }}>
                <Typography.Paragraph>
                  确认后，所选文件和资料信息将提交到公开 GitHub PR。即使关闭 PR，也无法撤回已经公开的内容。Kit 仍需合并和激活后才能下载。
                </Typography.Paragraph>
                <Typography.Paragraph>请核对每份文件的来源、公开许可和隐私。如有疑问，取消后打开该条的审核详情。</Typography.Paragraph>
                <ul style={{ maxHeight: 180, overflowY: "auto", paddingLeft: 20 }}>
                  {eligible.map(item => <li key={item.id}>
                    {item.title} · <Typography.Text code title={item.sha256}>{item.sha256.slice(0, 12)}</Typography.Text>
                  </li>)}
                </ul>
              </div>}
              okText="确认进入 PR 流程" cancelText="取消" onConfirm={approveBatch}
            >
              <Button type="primary" loading={batchBusy} disabled={eligible.length > 20}>批量确认（{eligible.length}）</Button>
            </Popconfirm>}
          </Space>
          {preflightMessage && <Alert showIcon type={preflightMessage.type} title={preflightMessage.text} />}
          {eligible.length > 20 && <Alert showIcon type="warning" title="每次最多确认 20 份，请减少所选项。" />}
        </Space>
      )}

      {state !== "ready" ? (
        <ModuleStateView
          state={state}
          loadingText="正在加载用户投稿队列…"
          deniedTitle="没有资料投稿查看权限"
          onRetry={() => void load(statusFilter)}
        />
      ) : (
        <Table<ConsoleLibrarySubmission>
          rowKey="id"
          size="middle"
          scroll={{ x: 960 }}
          dataSource={visible}
          rowSelection={canReview && reports.size > 0 ? {
            selectedRowKeys: checked,
            onChange: keys => { actionGeneration.current++; setChecked(keys.map(String)); },
            getCheckboxProps: item => ({
              disabled: batchBusy || importBusy || !validReport.current || item.status !== "pending_review" || triage(item).state !== "ready",
            }),
          } : undefined}
          columns={columns}
          pagination={{ pageSize: 15, hideOnSinglePage: true }}
          locale={{ emptyText: "当前筛选条件下暂无用户投稿" }}
        />
      )}

      {selectedSubmission && (
        <LibrarySubmissionReviewDrawer
          submission={selectedSubmission}
          canReview={canReview}
          duplicateCount={sha256Counts.get(selectedSubmission.sha256) ?? 0}
          isPreflightBlocked={(current) => triage(current).state === "hold" || importBusy}
          onClose={() => setSelectedId(undefined)}
          onUpdated={handleUpdated}
          onRefreshList={() => void load(statusFilter)}
        />
      )}
    </Space>
  );
}
