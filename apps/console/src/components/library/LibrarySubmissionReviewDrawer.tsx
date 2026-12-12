import {
  CloudDownloadOutlined,
  LinkOutlined,
  RedoOutlined,
} from "@ant-design/icons";
import {
  Alert,
  App,
  Button,
  Card,
  Descriptions,
  Drawer,
  Form,
  Input,
  Select,
  Space,
  Tag,
  Typography,
} from "antd";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  ALLOWED_SUBMISSION_EXTENSION_PATTERN,
  formatByteSize,
  getLibraryExtensionErrorMessage,
  mapRecordOptions,
  normalizeSingleLineNote,
  safeDownloadGrantUrl,
  safeGithubPrUrl,
  SUBMISSION_LICENSE_STATUS_LABELS,
  SUBMISSION_MATERIAL_TYPE_LABELS,
  SUBMISSION_REVIEW_STATUS_LABELS,
  SUBMISSION_SOURCE_TYPE_LABELS,
  SUBMISSION_STATUS_META,
} from "@/components/library/librarySubmissionConstants";
import {
  approveLibrarySubmission,
  createLibrarySubmissionDownloadGrant,
  fetchLibrarySubmissionDetail,
  rejectLibrarySubmission,
  retryLibrarySubmissionPR,
  workspaceWriteFeedback,
  type ApproveLibrarySubmissionInput,
  type ConsoleLibrarySubmission,
  type LibraryMaterialType,
} from "@/lib/console-extensions";
import { localDateTimeSeconds } from "@/lib/format";

interface ApproveFormValues {
  subject: string;
  material_type: LibraryMaterialType;
  title: string;
  proposed_filename: string;
  year?: string;
  college?: string;
  source_type: ConsoleLibrarySubmission["source_type"];
  source_note: string;
  license_status: ConsoleLibrarySubmission["license_status"];
  review_status: "basic-reviewed" | "verified";
  review_note?: string;
}

interface RejectFormValues {
  review_note: string;
}

function latestSubmission(current: ConsoleLibrarySubmission, incoming: ConsoleLibrarySubmission) {
  return current.id !== incoming.id || incoming.version >= current.version ? incoming : current;
}

export function LibrarySubmissionReviewDrawer({
  submission,
  canReview,
  duplicateCount,
  onClose,
  onUpdated,
  onRefreshList,
}: {
  submission: ConsoleLibrarySubmission;
  canReview: boolean;
  duplicateCount: number;
  onClose: () => void;
  onUpdated: (updated: ConsoleLibrarySubmission) => void;
  onRefreshList: () => void;
}) {
  const { message } = App.useApp();
  const [detail, setDetail] = useState<ConsoleLibrarySubmission>(submission);
  const [downloadBusy, setDownloadBusy] = useState(false);
  const [downloadMessage, setDownloadMessage] = useState<{
    type: "success" | "error";
    text: string;
  }>();
  const [approveBusy, setApproveBusy] = useState(false);
  const [approveOutcome, setApproveOutcome] = useState<{
    type: "success" | "warning" | "error";
    title: string;
    description?: string;
  }>();
  const [rejectBusy, setRejectBusy] = useState(false);
  const [rejectError, setRejectError] = useState("");
  const [rejectSuccess, setRejectSuccess] = useState(false);
  const [retryBusy, setRetryBusy] = useState(false);
  const [retryFeedback, setRetryFeedback] = useState<{
    type: "success" | "warning" | "error";
    title: string;
    description?: string;
  }>();

  const rejectReplayRef = useRef<{ body: string; key: string } | undefined>(undefined);
  const retryReplayRef = useRef<{ body: string; key: string } | undefined>(undefined);
  const topOutcomeRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if ((detail.status !== "pending_review" && approveOutcome) || rejectSuccess) {
      topOutcomeRef.current?.scrollIntoView?.({ block: "nearest" });
    }
  }, [approveOutcome, detail.status, rejectSuccess]);

  useEffect(() => {
    setDetail(submission);
    setDownloadMessage(undefined);
    setApproveOutcome(undefined);
    setRejectError("");
    setRejectSuccess(false);
    setRetryFeedback(undefined);
    // Reset drawer messages only when switching to another submission.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [submission.id]);

  useEffect(() => {
    setDetail((current) => latestSubmission(current, submission));
  }, [submission]);

  useEffect(() => {
    const controller = new AbortController();
    void fetchLibrarySubmissionDetail(submission.id, controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      if (result.state === "authenticated") {
        setDetail((current) => latestSubmission(current, result.data));
      }
    });
    return () => controller.abort();
  }, [submission.id]);

  const statusMeta = SUBMISSION_STATUS_META[detail.status] ?? {
    label: detail.status,
    color: "default",
  };
  const anyBusy = downloadBusy || approveBusy || rejectBusy || retryBusy;
  const canDownload = canReview && detail.status !== "uploading" && detail.status !== "withdrawn";
  const isPRFailed = detail.status === "pr_failed";
  const canReject = canReview && (detail.status === "pending_review" || isPRFailed);
  const canRetryPR = canReview && (isPRFailed || detail.status === "pr_creating");
  const isDuplicateConflict =
    duplicateCount > 1 || Boolean(detail.pr_error && /DUPLICATE|重复/i.test(detail.pr_error));

  const metadataItems = useMemo(
    () => [
      { key: "id", label: "投稿编号", children: <Typography.Text code>{detail.id}</Typography.Text> },
      {
        key: "status",
        label: "当前状态",
        children: (
          <Space size={6} wrap>
            <Tag color={statusMeta.color}>{statusMeta.label}</Tag>
            <span>v{detail.version}</span>
          </Space>
        ),
      },
      { key: "title", label: "资料标题", children: detail.title },
      { key: "subject", label: "学科目录", children: detail.subject },
      {
        key: "material_type",
        label: "资料类型",
        children: (
          <Tag>{SUBMISSION_MATERIAL_TYPE_LABELS[detail.material_type] ?? detail.material_type}</Tag>
        ),
      },
      { key: "proposed_filename", label: "入库文件名", children: detail.proposed_filename },
      { key: "original_filename", label: "原始文件名", children: detail.original_filename },
      { key: "year_college", label: "年份 / 学院", children: `${detail.year || "—"} / ${detail.college || "—"}` },
      {
        key: "size_sha",
        label: "文件大小 / SHA-256",
        children: (
          <Space orientation="vertical" size={2}>
            <span>{formatByteSize(detail.byte_size)}（{detail.content_type}）</span>
            <Typography.Text code copyable={{ text: detail.sha256 }}>
              {detail.sha256}
            </Typography.Text>
          </Space>
        ),
      },
      {
        key: "attribution",
        label: "署名与提交者",
        children: (
          <Space orientation="vertical" size={2}>
            <span>
              {detail.attribution_mode === "named"
                ? `实名：${detail.public_display_name}`
                : "匿名投稿"}
              {" · "}
              {detail.attribution_role === "author" ? "原作者 (author)" : "整理收集 (collector)"}
            </span>
            <Typography.Text type="secondary" code>
              {detail.submitter_user_id}
            </Typography.Text>
          </Space>
        ),
      },
      {
        key: "source_type",
        label: "来源分类",
        children: SUBMISSION_SOURCE_TYPE_LABELS[detail.source_type] ?? detail.source_type,
      },
      { key: "source_note", label: "来源说明", children: detail.source_note || "—" },
      {
        key: "license_status",
        label: "许可状态",
        children: SUBMISSION_LICENSE_STATUS_LABELS[detail.license_status] ?? detail.license_status,
      },
      {
        key: "review_status",
        label: "复核等级",
        children: detail.review_status
          ? SUBMISSION_REVIEW_STATUS_LABELS[detail.review_status] ?? detail.review_status
          : "未审核",
      },
      {
        key: "confirmations",
        label: "合规确认",
        children: (
          <Space wrap>
            <Tag color={detail.no_pii_confirmed ? "success" : "error"}>
              {detail.no_pii_confirmed ? "已确认不含个人隐私 (PII)" : "未确认无隐私"}
            </Tag>
            <Tag color={detail.copyright_confirmed ? "success" : "error"}>
              {detail.copyright_confirmed ? "已确认版权来源声明" : "未确认版权声明"}
            </Tag>
          </Space>
        ),
      },
      {
        key: "timestamps",
        label: "提交 / 审核时间",
        children: `提交：${localDateTimeSeconds(detail.created_at)} · 审核：${localDateTimeSeconds(detail.reviewed_at)}`,
      },
      {
        key: "github_pr",
        label: "GitHub PR",
        children: (() => {
          const prUrl = safeGithubPrUrl(detail.github_pr_url);
          return prUrl ? (
            <a href={prUrl} target="_blank" rel="noopener noreferrer">
              <LinkOutlined /> PR #{detail.github_pr_number ?? "查看"}（{detail.github_branch || "分支"}）
            </a>
          ) : (
            "—"
          );
        })(),
      },
      {
        key: "review_note",
        label: "审核备注",
        children: detail.review_note || "—",
      },
    ],
    [detail, statusMeta.color, statusMeta.label],
  );

  async function handleDownloadGrant() {
    if (downloadBusy) return;
    setDownloadBusy(true);
    setDownloadMessage(undefined);
    try {
      const result = await createLibrarySubmissionDownloadGrant(detail.id);
      if (result.state === "succeeded") {
        const targetUrl = safeDownloadGrantUrl(result.data.location || result.data.download_url);
        if (!targetUrl) {
          setDownloadMessage({
            type: "error",
            text: "返回的临时下载地址无效，请稍后重试。",
          });
          return;
        }
        if (typeof window !== "undefined") {
          window.open(targetUrl, "_blank", "noopener,noreferrer");
        }
        setDownloadMessage({
          type: "success",
          text: `已签发 60 秒临时只读下载授权并触发浏览器下载（有效期至 ${localDateTimeSeconds(result.data.expires_at)}）。为保护隐私与边界安全，页面不持久保留签名链接。`,
        });
      } else {
        setDownloadMessage({
          type: "error",
          text: getLibraryExtensionErrorMessage(result),
        });
      }
    } finally {
      setDownloadBusy(false);
    }
  }

  async function handleRetryPR() {
    if (retryBusy || rejectBusy) return;
    const input = { version: detail.version };
    const serialized = JSON.stringify({ id: detail.id, input });
    if (retryReplayRef.current?.body !== serialized) {
      retryReplayRef.current = { body: serialized, key: crypto.randomUUID() };
    }

    setRetryBusy(true);
    setRetryFeedback(undefined);
    try {
      const result = await retryLibrarySubmissionPR(
        detail.id,
        input,
        retryReplayRef.current.key,
      );
      if (result.state === "succeeded") {
        setDetail(result.data);
        onUpdated(result.data);
        if (result.data.status === "pr_failed") {
          setRetryFeedback({
            type: "warning",
            title: "重试创建 PR 仍失败",
            description: result.data.pr_error || "GitHub 工作流派发失败，请稍后重试。",
          });
        } else {
          setRetryFeedback({
            type: "success",
            title: "已重新触发 GitHub PR 创建",
            description: "入库工作流已重新派发，请稍后刷新查看 PR 链接。",
          });
        }
      } else {
        setRetryFeedback({
          type: "error",
          title:
            result.code === "SUBMISSION_PR_CREATION_IN_PROGRESS"
              ? "PR 创建仍在进行中"
              : "重试创建 PR 失败",
          description: getLibraryExtensionErrorMessage(result),
        });
        if (result.state === "conflict" && result.code !== "SUBMISSION_PR_CREATION_IN_PROGRESS") {
          onRefreshList();
        }
      }
    } finally {
      setRetryBusy(false);
    }
  }

  async function handleReject(values: RejectFormValues) {
    if (approveBusy || rejectBusy || retryBusy) return;
    const reviewNote = normalizeSingleLineNote(values.review_note);
    if (!reviewNote) {
      setRejectError("请填写驳回原因。");
      return;
    }
    const input = { version: detail.version, review_note: reviewNote };
    const serialized = JSON.stringify({ id: detail.id, input });
    if (rejectReplayRef.current?.body !== serialized) {
      rejectReplayRef.current = { body: serialized, key: crypto.randomUUID() };
    }

    setRejectBusy(true);
    setRejectError("");
    setRejectSuccess(false);
    try {
      const result = await rejectLibrarySubmission(
        detail.id,
        input,
        rejectReplayRef.current.key,
      );
      if (result.state === "succeeded") {
        setDetail(result.data);
        setApproveOutcome(undefined);
        setRejectSuccess(true);
        onUpdated(result.data);
      } else if (result.state === "conflict") {
        void message.warning("此次驳回未完成，请核对最新投稿状态后再操作。");
        onRefreshList();
      } else if (result.state === "invalid") {
        setRejectError("驳回原因无法提交，请检查内容后重试。");
      } else if (result.state === "unavailable") {
        setRejectError("暂时无法确认驳回结果，请稍后重试。");
      } else {
        setRejectError(workspaceWriteFeedback[result.state]);
      }
    } finally {
      setRejectBusy(false);
    }
  }

  return (
    <Drawer
      open
      title={`投稿审核详情 · ${detail.title}`}
      onClose={anyBusy ? undefined : onClose}
      size="large"
      styles={{ wrapper: { maxWidth: "100vw" } }}
    >
      <Space orientation="vertical" size={16} style={{ width: "100%" }}>
        <Alert
          type="warning"
          showIcon
          title="公开 GitHub Pull Request 隐私与版权核验警示"
          description="审核通过后，系统会将暂存文件与规范化元数据推送至公开仓库 GitHub PR。请先下载并核查文件内容不含个人隐私（PII）、联系方式或侵权受限内容后再批准上架。"
        />

        {isDuplicateConflict && (
          <Alert
            type="error"
            showIcon
            title="检测到重复文件哈希 / 资料冲突提示"
            description="列表内存在相同 SHA-256 的其他有效投稿，或上游返回重复投稿冲突，请先核对已有投稿及公开目录后再决定通过或驳回。"
          />
        )}

        {detail.status === "pr_failed" && detail.pr_error && (
          <Alert
            type="error"
            showIcon
            title="GitHub PR 创建失败"
            description={detail.pr_error}
          />
        )}

        {detail.status !== "pending_review" && approveOutcome && (
          <div ref={topOutcomeRef}>
            <Alert
              type={approveOutcome.type}
              showIcon
              title={approveOutcome.title}
              description={approveOutcome.description}
            />
          </div>
        )}

        {rejectSuccess && (
          <div ref={topOutcomeRef}>
            <Alert
              type="success"
              showIcon
              title="已驳回投稿，将通过站内通知告知投稿人。"
            />
          </div>
        )}

        <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }} items={metadataItems} />

        {canDownload && (
          <Card size="small" title="暂存文件离线核验">
            <Space orientation="vertical" size={8} style={{ width: "100%" }}>
              <Button
                icon={<CloudDownloadOutlined />}
                loading={downloadBusy}
                onClick={() => void handleDownloadGrant()}
              >
                下载暂存文件核验（60 秒有效）
              </Button>
              {downloadMessage && (
                <Alert
                  type={downloadMessage.type}
                  showIcon
                  title={downloadMessage.text}
                />
              )}
            </Space>
          </Card>
        )}

        {canRetryPR && (
          <Card size="small" title="GitHub PR 派发重试">
            <Space orientation="vertical" size={10} style={{ width: "100%" }}>
              <Typography.Text type="secondary">
                若 PR 创建失败，或 PR 创建中超过 15 分钟令牌有效期仍未回传 PR 链接，可点击下方按钮重新触发工作流。
              </Typography.Text>
              <Button
                type="primary"
                icon={<RedoOutlined />}
                loading={retryBusy}
                disabled={rejectBusy}
                onClick={() => void handleRetryPR()}
              >
                重试创建 PR
              </Button>
              {retryFeedback && (
                <Alert
                  type={retryFeedback.type}
                  showIcon
                  title={retryFeedback.title}
                  description={retryFeedback.description}
                />
              )}
            </Space>
          </Card>
        )}

        {canReview && detail.status === "pending_review" && (
          <PendingSubmissionApproval
            detail={detail}
            approveBusy={approveBusy}
            approveOutcome={approveOutcome}
            rejectBusy={rejectBusy}
            setApproveBusy={setApproveBusy}
            setApproveOutcome={setApproveOutcome}
            onUpdated={(updated) => {
              setDetail(updated);
              onUpdated(updated);
            }}
            onRefreshList={onRefreshList}
          />
        )}
        {canReject && (
          <Card size="small" title={isPRFailed ? "关闭投稿" : "驳回投稿"}>
            {isPRFailed && (
              <Typography.Paragraph type="secondary">
                {`请先检查 GitHub 上是否已有这份投稿的 PR，可在上游仓库按分支名 submission/${detail.id} 查找。`}
                如有仍开放的 PR，请先关闭，再驳回。驳回将关闭本次投稿并通知投稿人。投稿人可重新上传，资料库会再次检查文件是否重复。
              </Typography.Paragraph>
            )}
            <Form<RejectFormValues>
              key={detail.id}
              name="submission-reject"
              layout="vertical"
              disabled={approveBusy || retryBusy}
              onFinish={(values) => void handleReject(values)}
            >
              <Form.Item
                name="review_note"
                label="驳回原因"
                extra="驳回原因将通过站内通知发送给投稿人，最多 1000 个字符，换行会自动转为空格。"
                rules={[{ required: true, whitespace: true, message: "请填写驳回原因" }]}
              >
                <Input.TextArea rows={3} maxLength={1000} />
              </Form.Item>

              {rejectError && (
                <Alert type="error" showIcon style={{ marginBottom: 12 }} title={rejectError} />
              )}

              <Button danger htmlType="submit" loading={rejectBusy}>
                {isPRFailed ? "驳回并释放稿件" : "确认驳回"}
              </Button>
            </Form>
          </Card>
        )}
      </Space>
    </Drawer>
  );
}

function PendingSubmissionApproval({
  detail,
  approveBusy,
  approveOutcome,
  rejectBusy,
  setApproveBusy,
  setApproveOutcome,
  onUpdated,
  onRefreshList,
}: {
  detail: ConsoleLibrarySubmission;
  approveBusy: boolean;
  approveOutcome?: {
    type: "success" | "warning" | "error";
    title: string;
    description?: string;
  };
  rejectBusy: boolean;
  setApproveBusy: (busy: boolean) => void;
  setApproveOutcome: (outcome: {
    type: "success" | "warning" | "error";
    title: string;
    description?: string;
  } | undefined) => void;
  onUpdated: (updated: ConsoleLibrarySubmission) => void;
  onRefreshList: () => void;
}) {
  const [approveForm] = Form.useForm<ApproveFormValues>();
  const watchedMaterialType = Form.useWatch("material_type", approveForm);
  const approveReplayRef = useRef<{ body: string; key: string } | undefined>(undefined);

  useEffect(() => {
    approveForm.setFieldsValue({
      subject: detail.subject,
      material_type: detail.material_type,
      title: detail.title,
      proposed_filename: detail.proposed_filename,
      year: detail.year ?? "",
      college: detail.college ?? "",
      source_type: detail.source_type,
      source_note: detail.source_note,
      license_status: detail.license_status,
      review_status:
        detail.review_status === "verified" || detail.material_type === "textbook"
          ? "verified"
          : "basic-reviewed",
      review_note: detail.review_note ?? "",
    });
    // Only reset/reseed pending forms when opening a different submission.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [detail.id]);

  const effectiveMaterialType = watchedMaterialType ?? detail.material_type;

  async function handleApprove(values: ApproveFormValues) {
    if (approveBusy || rejectBusy) return;
    const normalizedSourceNote = normalizeSingleLineNote(values.source_note);
    const normalizedReviewNote = normalizeSingleLineNote(values.review_note);
    if (!normalizedSourceNote) {
      setApproveOutcome({
        type: "error",
        title: "无法提交通过",
        description: "来源说明不能为空（换行已自动转为空格）。",
      });
      return;
    }
    if (values.material_type === "textbook") {
      if (
        values.review_status !== "verified" ||
        values.license_status !== "authorized-redistribution"
      ) {
        setApproveOutcome({
          type: "error",
          title: "电子版教材未满足强制核验条件",
          description:
            "电子版教材须同时满足：复核等级 =「授权核验 (verified)」、许可状态 =「授权再分发 (authorized-redistribution)」且来源说明非空。",
        });
        return;
      }
    }

    const input: ApproveLibrarySubmissionInput = {
      version: detail.version,
      subject: values.subject.trim(),
      material_type: values.material_type,
      title: values.title.trim(),
      proposed_filename: values.proposed_filename.trim(),
      year: (values.year ?? "").trim(),
      college: (values.college ?? "").trim(),
      source_type: values.source_type,
      source_note: normalizedSourceNote,
      license_status: values.license_status,
      review_status: values.review_status,
      ...(normalizedReviewNote ? { review_note: normalizedReviewNote } : {}),
    };
    const serialized = JSON.stringify({ id: detail.id, input });
    if (approveReplayRef.current?.body !== serialized) {
      approveReplayRef.current = { body: serialized, key: crypto.randomUUID() };
    }

    setApproveBusy(true);
    setApproveOutcome(undefined);
    try {
      const result = await approveLibrarySubmission(
        detail.id,
        input,
        approveReplayRef.current.key,
      );
      if (result.state === "succeeded") {
        onUpdated(result.data);
        if (result.data.status === "pr_failed") {
          setApproveOutcome({
            type: "warning",
            title: "已记录审核通过，但同步创建 GitHub PR 失败",
            description: `${result.data.pr_error || "GitHub 工作流派发失败"}。当前状态已保存为「PR 失败」(v${result.data.version})，可在上方点击「重试创建 PR」。`,
          });
        } else {
          setApproveOutcome({
            type: "success",
            title: "已通过审核并触发 GitHub PR 创建",
            description: "入库工作流已触发，请稍后刷新查看 PR 链接及合并进度。",
          });
        }
      } else {
        setApproveOutcome({
          type: "error",
          title: "审核通过失败",
          description: getLibraryExtensionErrorMessage(result),
        });
        if (result.state === "conflict") {
          onRefreshList();
        }
      }
    } finally {
      setApproveBusy(false);
    }
  }

  return (
    <Card size="small" title="规范化元数据并审核通过">
      <Form
        name="submission-approve"
        form={approveForm}
        layout="vertical"
        onFinish={(values) => void handleApprove(values)}
      >
        {effectiveMaterialType === "textbook" && (
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 12 }}
            title="电子版教材强制核验规则"
            description="资料类型为「电子版教材 (textbook)」时，必须选择「授权核验 (verified)」、「授权再分发 (authorized-redistribution)」，并填写非空授权来源说明。"
          />
        )}

        <Form.Item
          name="subject"
          label="学科目录 (subject)"
          rules={[{ required: true, whitespace: true, message: "请输入学科目录" }]}
        >
          <Input maxLength={160} />
        </Form.Item>

        <Form.Item
          name="material_type"
          label="资料类型 (material_type)"
          rules={[{ required: true, message: "请选择资料类型" }]}
        >
          <Select options={mapRecordOptions(SUBMISSION_MATERIAL_TYPE_LABELS)} />
        </Form.Item>

        <Form.Item
          name="title"
          label="资料标题 (title)"
          rules={[{ required: true, whitespace: true, message: "请输入资料标题" }]}
        >
          <Input maxLength={255} />
        </Form.Item>

        <Form.Item
          name="proposed_filename"
          label="目标文件名 (proposed_filename)"
          rules={[
            { required: true, whitespace: true, message: "请输入目标文件名" },
            {
              pattern: ALLOWED_SUBMISSION_EXTENSION_PATTERN,
              message: "后缀仅支持 pdf / pptx / ppt / docx / md / txt / zip",
            },
          ]}
        >
          <Input maxLength={255} />
        </Form.Item>

        <Space style={{ display: "flex", width: "100%" }} wrap>
          <Form.Item name="year" label="年份 (可选)">
            <Input maxLength={64} placeholder="如 2025-2026" />
          </Form.Item>
          <Form.Item name="college" label="学院 (可选)">
            <Input maxLength={120} placeholder="如 计算机与信息工程学院" />
          </Form.Item>
        </Space>

        <Form.Item
          name="source_type"
          label="来源分类 (source_type)"
          rules={[{ required: true, message: "请选择来源分类" }]}
        >
          <Select options={mapRecordOptions(SUBMISSION_SOURCE_TYPE_LABELS)} />
        </Form.Item>

        <Form.Item
          name="source_note"
          label="来源与授权说明 (source_note)"
          extra="不支持换行与控制字符，系统会在提交时自动将换行转为空格；请勿包含微信号、QQ、手机号等个人联系方式。"
          rules={[{ required: true, whitespace: true, message: "请填写非空来源说明" }]}
        >
          <Input.TextArea rows={2} maxLength={1000} />
        </Form.Item>

        <Form.Item
          name="license_status"
          label="许可状态 (license_status)"
          rules={[{ required: true, message: "请选择许可状态" }]}
        >
          <Select options={mapRecordOptions(SUBMISSION_LICENSE_STATUS_LABELS)} />
        </Form.Item>

        <Form.Item
          name="review_status"
          label="复核等级 (review_status)"
          rules={[{ required: true, message: "请选择复核等级" }]}
        >
          <Select options={mapRecordOptions(SUBMISSION_REVIEW_STATUS_LABELS)} />
        </Form.Item>

        <Form.Item
          name="review_note"
          label="审核备注 (review_note，可选)"
          extra="不支持换行与控制字符，系统会在提交时自动将换行转为空格。"
        >
          <Input.TextArea rows={2} maxLength={1000} />
        </Form.Item>

        {approveOutcome && (
          <Alert
            type={approveOutcome.type}
            showIcon
            style={{ marginBottom: 12 }}
            title={approveOutcome.title}
            description={approveOutcome.description}
          />
        )}

        <Button type="primary" htmlType="submit" loading={approveBusy} disabled={rejectBusy}>
          审核通过并创建 PR
        </Button>
      </Form>
    </Card>
  );
}
