import { EyeOutlined, LinkOutlined, ReloadOutlined } from "@ant-design/icons";
import { Alert, Button, Select, Space, Table, Tag, Typography } from "antd";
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
  fetchLibrarySubmissions,
  type ConsoleLibrarySubmission,
  type LibrarySubmissionStatus,
} from "@/lib/console-extensions";
import { localDateTimeSeconds } from "@/lib/format";

export function LibrarySubmissionReviewTab({ canReview }: { canReview: boolean }) {
  const [statusFilter, setStatusFilter] = useState<"all" | LibrarySubmissionStatus>("all");
  const [state, setState] = useState<"loading" | "ready" | "signed_out" | "denied" | "unavailable">("loading");
  const [submissions, setSubmissions] = useState<ConsoleLibrarySubmission[]>([]);
  const [selectedId, setSelectedId] = useState<string>();
  const seqRef = useRef(0);
  const mountedRef = useRef(true);

  const load = useCallback(async (status: "all" | LibrarySubmissionStatus) => {
    const seq = ++seqRef.current;
    setState("loading");
    const result = await fetchLibrarySubmissions({ status, limit: 100 });
    if (!mountedRef.current || seq !== seqRef.current) return;
    if (result.state === "authenticated") {
      setSubmissions(result.data);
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
          onClick={() => setSelectedId(item.id)}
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
            onChange={(value) => setStatusFilter(value)}
          />
        </Space>
        <Button
          icon={<ReloadOutlined />}
          loading={state === "loading"}
          onClick={() => void load(statusFilter)}
        >
          刷新投稿列表
        </Button>
      </Space>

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
          dataSource={submissions}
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
          onClose={() => setSelectedId(undefined)}
          onUpdated={handleUpdated}
          onRefreshList={() => void load(statusFilter)}
        />
      )}
    </Space>
  );
}
