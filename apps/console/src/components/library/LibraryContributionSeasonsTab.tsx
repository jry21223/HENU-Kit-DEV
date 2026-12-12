import {
  CompassOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  TrophyOutlined,
} from "@ant-design/icons";
import {
  Alert,
  Button,
  Card,
  Descriptions,
  Drawer,
  Form,
  Input,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  fromDateTimeInputToISO,
  getLibraryExtensionErrorMessage,
  normalizeSingleLineNote,
  SEASON_SLUG_PATTERN,
  SEASON_STATUS_META,
  toBeijingDateTimeInput,
} from "@/components/library/librarySubmissionConstants";
import { ModuleStateView } from "@/components/ModuleStateView";
import {
  createLibraryContributionSeason,
  fetchLibraryContributionSeasons,
  fetchLibrarySubmissions,
  updateLibraryContributionSeason,
  type ConsoleLibrarySubmission,
  type CreateLibraryContributionSeasonInput,
  type LibraryContributionSeason,
  type LibraryContributionSeasonStatus,
  type UpdateLibraryContributionSeasonInput,
} from "@/lib/console-extensions";
import { localDateTimeSeconds } from "@/lib/format";

interface SeasonFormValues {
  slug?: string;
  name: string;
  starts_at: string;
  ends_at: string;
  prize_summary?: string;
  claim_guidance?: string;
  status: LibraryContributionSeasonStatus;
}

interface ContributorSummaryRow {
  submitter_user_id: string;
  attribution_summary: string;
  published_count: number;
  latest_published_at: string;
}

type SeasonDrawerMode =
  | { kind: "create" }
  | { kind: "edit"; seasonId: string };

export function LibraryContributionSeasonsTab({ canManage }: { canManage: boolean }) {
  const [state, setState] = useState<"loading" | "ready" | "signed_out" | "denied" | "unavailable">("loading");
  const [refreshing, setRefreshing] = useState(false);
  const [seasons, setSeasons] = useState<LibraryContributionSeason[]>([]);
  const [publishedSubmissions, setPublishedSubmissions] = useState<ConsoleLibrarySubmission[]>([]);
  const [publishedUnavailable, setPublishedUnavailable] = useState(false);
  const [drawer, setDrawer] = useState<SeasonDrawerMode>();
  const seqRef = useRef(0);
  const mountedRef = useRef(true);

  const load = useCallback(async (options: { silent?: boolean } = {}) => {
    const seq = ++seqRef.current;
    if (options.silent) {
      setRefreshing(true);
    } else {
      setState("loading");
    }
    setPublishedUnavailable(false);
    const [seasonsResult, publishedResult] = await Promise.all([
      fetchLibraryContributionSeasons(),
      fetchLibrarySubmissions({ status: "published", limit: 200 }),
    ]);
    if (!mountedRef.current || seq !== seqRef.current) return;
    setRefreshing(false);
    if (seasonsResult.state === "authenticated") {
      setSeasons(seasonsResult.data);
      if (publishedResult.state === "authenticated") {
        setPublishedSubmissions(publishedResult.data);
      } else {
        setPublishedSubmissions([]);
        setPublishedUnavailable(true);
      }
      setState("ready");
    } else if (!options.silent) {
      setState(seasonsResult.state === "not_found" ? "unavailable" : seasonsResult.state);
    }
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    void load();
    return () => {
      mountedRef.current = false;
    };
  }, [load]);

  const activeSeason = useMemo(
    () => seasons.find((season) => season.status === "active"),
    [seasons],
  );

  const activeContributorSummary = useMemo<ContributorSummaryRow[]>(() => {
    if (!activeSeason) return [];
    const grouped = new Map<
      string,
      {
        count: number;
        latest: string;
        names: Set<string>;
        hasNamed: boolean;
        hasAnonymous: boolean;
      }
    >();
    for (const item of publishedSubmissions) {
      if (item.season_id !== activeSeason.id) continue;
      const entry = grouped.get(item.submitter_user_id) ?? {
        count: 0,
        latest: "",
        names: new Set<string>(),
        hasNamed: false,
        hasAnonymous: false,
      };
      entry.count += 1;
      const publishedAt = item.published_at || item.updated_at || item.created_at;
      if (publishedAt && (!entry.latest || publishedAt > entry.latest)) {
        entry.latest = publishedAt;
      }
      if (item.attribution_mode === "named") {
        entry.hasNamed = true;
        if (item.public_display_name) entry.names.add(item.public_display_name);
      } else {
        entry.hasAnonymous = true;
      }
      grouped.set(item.submitter_user_id, entry);
    }

    return Array.from(grouped.entries())
      .map(([submitter_user_id, info]) => {
        const nameList = Array.from(info.names);
        let attribution_summary = "匿名投稿";
        if (info.hasNamed && info.hasAnonymous) {
          attribution_summary = `实名与匿名混投（${nameList.join("、") || "实名"} + 匿名）`;
        } else if (info.hasNamed) {
          attribution_summary = `实名：${nameList.join("、") || "未填写署名"}`;
        }
        return {
          submitter_user_id,
          attribution_summary,
          published_count: info.count,
          latest_published_at: info.latest,
        };
      })
      .sort((a, b) => {
        if (b.published_count !== a.published_count) {
          return b.published_count - a.published_count;
        }
        return a.latest_published_at.localeCompare(b.latest_published_at);
      });
  }, [activeSeason, publishedSubmissions]);

  const seasonColumns: ColumnsType<LibraryContributionSeason> = [
    {
      title: "赛季名称 / 标识",
      key: "name",
      render: (_, season) => (
        <Space orientation="vertical" size={2}>
          <Typography.Text strong>{season.name}</Typography.Text>
          <Typography.Text code style={{ fontSize: 12 }}>
            {season.slug}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: "状态",
      key: "status",
      width: 110,
      render: (_, season) => {
        const meta = SEASON_STATUS_META[season.status] ?? {
          label: season.status,
          color: "default",
        };
        return (
          <Space size={6}>
            <Tag color={meta.color}>{meta.label}</Tag>
            <Typography.Text type="secondary">v{season.version}</Typography.Text>
          </Space>
        );
      },
    },
    {
      title: "起止时间",
      key: "window",
      render: (_, season) => (
        <Space orientation="vertical" size={2} style={{ fontSize: 12 }}>
          <span>开始：{localDateTimeSeconds(season.starts_at)}</span>
          <span>结束：{localDateTimeSeconds(season.ends_at)}</span>
        </Space>
      ),
    },
    {
      title: "奖励说明与领奖指引",
      key: "prize",
      render: (_, season) => (
        <Space orientation="vertical" size={2} style={{ maxWidth: 320, overflowWrap: "anywhere" }}>
          <span>奖励：{season.prize_summary || "—"}</span>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            领奖：{season.claim_guidance || "—"}
          </Typography.Text>
        </Space>
      ),
    },
    ...(canManage
      ? [
          {
            title: "操作",
            key: "actions",
            width: 100,
            render: (_: unknown, season: LibraryContributionSeason) => (
              <Button
                size="small"
                icon={<EditOutlined />}
                onClick={() => setDrawer({ kind: "edit", seasonId: season.id })}
              >
                编辑
              </Button>
            ),
          },
        ]
      : []),
  ];

  const contributorColumns: ColumnsType<ContributorSummaryRow> = [
    {
      title: "参考名次",
      key: "rank",
      width: 90,
      render: (_, __, index) => <Tag color={index < 3 ? "gold" : "default"}>第 {index + 1} 名</Tag>,
    },
    {
      title: "提交者用户 ID",
      dataIndex: "submitter_user_id",
      key: "submitter_user_id",
      render: (value: string) => <Typography.Text code>{value}</Typography.Text>,
    },
    {
      title: "署名方式",
      dataIndex: "attribution_summary",
      key: "attribution_summary",
    },
    {
      title: "本赛季已上架数量",
      dataIndex: "published_count",
      key: "published_count",
      width: 150,
      render: (count: number) => <Typography.Text strong>{count} 份</Typography.Text>,
    },
    {
      title: "最近上架时间",
      dataIndex: "latest_published_at",
      key: "latest_published_at",
      render: (value: string) => localDateTimeSeconds(value),
    },
  ];

  return (
    <>
      <Space orientation="vertical" size={16} style={{ width: "100%" }}>
        {!canManage && (
          <Alert
            type="info"
            showIcon
            title="当前账号仅具备查看权限"
            description="查看赛季配置仅需 library.read；新建、编辑赛季及切换进行中状态需授予 library.manage 权限。"
          />
        )}

        <Space wrap style={{ justifyContent: "space-between", width: "100%" }}>
          <Space wrap>
            {canManage && (
              <Button
                type="primary"
                icon={<PlusOutlined />}
                onClick={() => setDrawer({ kind: "create" })}
              >
                新建贡献榜赛季
              </Button>
            )}
            <Button
              icon={<CompassOutlined />}
              href="https://henukit.cn/library"
              target="_blank"
              rel="noopener noreferrer"
            >
              查看公开排行榜
            </Button>
          </Space>
          <Button
            icon={<ReloadOutlined />}
            loading={state === "loading" || refreshing}
            onClick={() => void load()}
          >
            刷新赛季与榜单统计
          </Button>
        </Space>

      {state !== "ready" ? (
        <ModuleStateView
          state={state}
          loadingText="正在加载贡献榜赛季配置…"
          deniedTitle="没有贡献榜赛季查看权限"
          onRetry={() => void load()}
        />
      ) : (
        <>
          {activeSeason ? (
            <Card
              size="small"
              title={
                <Space size={8}>
                  <TrophyOutlined />
                  <span>当前进行中赛季：{activeSeason.name}</span>
                  <Tag color="success">进行中</Tag>
                </Space>
              }
              extra={
                canManage ? (
                  <Button
                    size="small"
                    icon={<EditOutlined />}
                    onClick={() => setDrawer({ kind: "edit", seasonId: activeSeason.id })}
                  >
                    编辑当前赛季
                  </Button>
                ) : null
              }
            >
              <Descriptions
                bordered
                size="small"
                column={{ xs: 1, sm: 2 }}
                items={[
                  { key: "slug", label: "赛季标识", children: <Typography.Text code>{activeSeason.slug}</Typography.Text> },
                  { key: "version", label: "版本", children: `v${activeSeason.version}` },
                  {
                    key: "window",
                    label: "赛季周期",
                    children: `${localDateTimeSeconds(activeSeason.starts_at)} ~ ${localDateTimeSeconds(activeSeason.ends_at)}`,
                  },
                  { key: "prize", label: "奖励说明", children: activeSeason.prize_summary || "—" },
                  { key: "guidance", label: "领奖指引", children: activeSeason.claim_guidance || "—" },
                ]}
              />
            </Card>
          ) : (
            <Alert
              type="info"
              showIcon
              title="当前暂无进行中的贡献榜赛季"
              description="同一时刻仅允许存在一个状态为「进行中 (active)」的赛季；你可以新建赛季或将已有草稿切换为进行中。"
            />
          )}

          <Table<LibraryContributionSeason>
            rowKey="id"
            size="middle"
            dataSource={seasons}
            columns={seasonColumns}
            pagination={{ pageSize: 10, hideOnSinglePage: true }}
            locale={{ emptyText: "暂未配置贡献榜赛季" }}
          />

          {activeSeason && (
            <Card
              size="small"
              title={`本赛季已上架投稿贡献核对（${activeSeason.name} · 前 10 名参考）`}
            >
              <Space orientation="vertical" size={12} style={{ width: "100%" }}>
                <Alert
                  type="info"
                  showIcon
                  title="统计口径与领奖核对说明"
                  description="以下汇总根据后台当前赛季的已上架投稿记录聚合（最多统计近 200 条），便于核对获奖提交者账户与联系发奖；官方正式总分、下架扣分及同分先后顺序请以公开资料库排行榜页面为准。"
                />
                {publishedUnavailable ? (
                  <Alert
                    type="warning"
                    showIcon
                    title="暂时无法加载已上架投稿汇总"
                    description="请稍后刷新页面重试，或前往公开资料库排行榜页面核对。"
                  />
                ) : (
                  <Table<ContributorSummaryRow>
                    rowKey="submitter_user_id"
                    size="small"
                    dataSource={activeContributorSummary.slice(0, 10)}
                    columns={contributorColumns}
                    pagination={false}
                    locale={{ emptyText: "当前赛季暂未产生已上架投稿记录" }}
                  />
                )}
              </Space>
            </Card>
          )}
        </>
      )}
      </Space>

      {drawer && (drawer.kind === "create" || seasons.some((item) => item.id === drawer.seasonId)) && (
        <SeasonEditorDrawer
          mode={
            drawer.kind === "create"
              ? { kind: "create" }
              : {
                  kind: "edit",
                  season: seasons.find((item) => item.id === drawer.seasonId)!,
                }
          }
          onClose={() => setDrawer(undefined)}
          onSaved={() => {
            setDrawer(undefined);
            void load();
          }}
          onConflict={() => {
            void load({ silent: true });
          }}
        />
      )}
    </>
  );
}

type ResolvedSeasonDrawerMode =
  | { kind: "create" }
  | { kind: "edit"; season: LibraryContributionSeason };

function SeasonEditorDrawer({
  mode,
  onClose,
  onSaved,
  onConflict,
}: {
  mode: ResolvedSeasonDrawerMode;
  onClose: () => void;
  onSaved: () => void;
  onConflict: () => void;
}) {
  const [form] = Form.useForm<SeasonFormValues>();
  const [busy, setBusy] = useState(false);
  const [errorText, setErrorText] = useState("");
  const replayRef = useRef<{ body: string; key: string } | undefined>(undefined);
  const isEdit = mode.kind === "edit";

  const activeEditSeasonId = mode.kind === "edit" ? mode.season.id : "create";
  useEffect(() => {
    setErrorText("");
    if (mode.kind === "edit") {
      form.setFieldsValue({
        slug: mode.season.slug,
        name: mode.season.name,
        starts_at: toBeijingDateTimeInput(mode.season.starts_at),
        ends_at: toBeijingDateTimeInput(mode.season.ends_at),
        prize_summary: mode.season.prize_summary,
        claim_guidance: mode.season.claim_guidance,
        status: mode.season.status,
      });
    } else {
      form.resetFields();
      form.setFieldsValue({
        status: "draft",
        prize_summary: "",
        claim_guidance: "",
      });
    }
    // Only reset drawer error/form when switching drawer target.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeEditSeasonId]);

  async function handleSubmit(values: SeasonFormValues) {
    if (busy) return;
    const startsISO = fromDateTimeInputToISO(values.starts_at);
    const endsISO = fromDateTimeInputToISO(values.ends_at);
    if (!startsISO || !endsISO || endsISO <= startsISO) {
      setErrorText("请填写有效的开始与结束时间，且结束时间必须晚于开始时间。");
      return;
    }
    const prizeSummary = normalizeSingleLineNote(values.prize_summary);
    const claimGuidance = normalizeSingleLineNote(values.claim_guidance);

    if (mode.kind === "create") {
      const input: CreateLibraryContributionSeasonInput = {
        slug: (values.slug ?? "").trim(),
        name: values.name.trim(),
        starts_at: startsISO,
        ends_at: endsISO,
        prize_summary: prizeSummary,
        claim_guidance: claimGuidance,
        status: values.status,
      };
      const serialized = JSON.stringify(input);
      if (replayRef.current?.body !== serialized) {
        replayRef.current = { body: serialized, key: crypto.randomUUID() };
      }
      setBusy(true);
      setErrorText("");
      try {
        const result = await createLibraryContributionSeason(input, replayRef.current.key);
        if (result.state === "succeeded") {
          onSaved();
        } else {
          setErrorText(getLibraryExtensionErrorMessage(result));
        }
      } finally {
        setBusy(false);
      }
      return;
    }

    const input: UpdateLibraryContributionSeasonInput = {
      version: mode.season.version,
      name: values.name.trim(),
      starts_at: startsISO,
      ends_at: endsISO,
      prize_summary: prizeSummary,
      claim_guidance: claimGuidance,
      status: values.status,
    };
    const serialized = JSON.stringify({ id: mode.season.id, input });
    if (replayRef.current?.body !== serialized) {
      replayRef.current = { body: serialized, key: crypto.randomUUID() };
    }
    setBusy(true);
    setErrorText("");
    try {
      const result = await updateLibraryContributionSeason(
        mode.season.id,
        input,
        replayRef.current.key,
      );
      if (result.state === "succeeded") {
        onSaved();
      } else {
        setErrorText(getLibraryExtensionErrorMessage(result));
        if (result.state === "conflict") {
          onConflict();
        }
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <Drawer
      open
      title={isEdit ? `编辑贡献榜赛季 · ${mode.season.name}` : "新建贡献榜赛季"}
      onClose={busy ? undefined : onClose}
      size="default"
      styles={{ wrapper: { maxWidth: "100vw" } }}
    >
      <Form form={form} layout="vertical" onFinish={(values) => void handleSubmit(values)}>
        {isEdit ? (
          <Descriptions
            bordered
            size="small"
            column={1}
            style={{ marginBottom: 16 }}
            items={[
              { key: "slug", label: "赛季标识", children: <Typography.Text code>{mode.season.slug}</Typography.Text> },
              { key: "version", label: "当前版本", children: `v${mode.season.version}` },
            ]}
          />
        ) : (
          <Form.Item
            name="slug"
            label="赛季标识 (slug)"
            extra="仅支持小写字母、数字和连字符（例如 2026-fall），创建后不可修改。"
            rules={[
              { required: true, whitespace: true, message: "请输入赛季标识" },
              {
                pattern: SEASON_SLUG_PATTERN,
                message: "仅支持小写字母、数字和连字符，长度 1-80 字符",
              },
            ]}
          >
            <Input maxLength={80} placeholder="2026-fall" />
          </Form.Item>
        )}

        <Form.Item
          name="name"
          label="赛季名称"
          rules={[{ required: true, whitespace: true, message: "请输入赛季名称" }]}
        >
          <Input maxLength={120} placeholder="2026 秋季期末冲刺榜" />
        </Form.Item>

        <Form.Item
          name="starts_at"
          label="开始时间（北京时间）"
          rules={[{ required: true, message: "请选择开始时间" }]}
        >
          <Input type="datetime-local" />
        </Form.Item>

        <Form.Item
          name="ends_at"
          label="结束时间（北京时间）"
          rules={[{ required: true, message: "请选择结束时间" }]}
        >
          <Input type="datetime-local" />
        </Form.Item>

        <Form.Item
          name="status"
          label="赛季状态"
          rules={[{ required: true, message: "请选择赛季状态" }]}
        >
          <Select
            options={[
              { value: "draft", label: "草稿 (draft)" },
              { value: "active", label: "进行中 (active)" },
              { value: "ended", label: "已结束 (ended)" },
            ]}
          />
        </Form.Item>

        <Form.Item
          name="prize_summary"
          label="奖励说明"
          extra="不支持换行与控制字符，系统会在提交时自动将换行转为空格（最多 1000 字符）。"
        >
          <Input.TextArea rows={2} maxLength={1000} placeholder="例如：前 3 名赠送 200 积分与期末大礼包" />
        </Form.Item>

        <Form.Item
          name="claim_guidance"
          label="领奖指引"
          extra="不支持换行与控制字符，系统会在提交时自动将换行转为空格（最多 1000 字符）。"
        >
          <Input.TextArea rows={2} maxLength={1000} placeholder="例如：赛季结束后 7 日内留意站内通知与校内邮件核验领奖" />
        </Form.Item>

        {errorText && (
          <Alert type="error" showIcon style={{ marginBottom: 12 }} title={errorText} />
        )}

        <Button type="primary" htmlType="submit" loading={busy}>
          {isEdit ? "保存赛季变更" : "创建赛季"}
        </Button>
      </Form>
    </Drawer>
  );
}
