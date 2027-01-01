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
  Descriptions,
  Drawer,
  Empty,
  Grid,
  Input,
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
  fetchConsoleMaterialAccessStatus,
  fetchConsoleMaterials,
  type ConsoleMaterialPage,
  type ConsoleMaterialProjection,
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

export interface LibraryMaterialsReadOnlyPanelProps {
  changeRequestsReady?: boolean;
}

export function LibraryMaterialsReadOnlyPanel({ changeRequestsReady = false }: LibraryMaterialsReadOnlyPanelProps) {
  const screens = Grid.useBreakpoint();
  const isCompact = !(screens.md ?? true);

  const [limit, setLimit] = useState<MaterialPageSize>(20);
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>([undefined]);
  const [listState, setListState] = useState<ListState>("loading");
  const [conflictCode, setConflictCode] = useState<string | undefined>(undefined);
  const [page, setPage] = useState<ConsoleMaterialPage | undefined>(undefined);
  const [reloadTick, setReloadTick] = useState(0);

  const [lookupInput, setLookupInput] = useState("");
  const [lookupError, setLookupError] = useState<string | null>(null);
  const [drawerState, setDrawerState] = useState<AccessStatusDrawerState>({ kind: "closed" });

  const mountedRef = useRef(true);
  const listSeqRef = useRef(0);
  const drawerSeqRef = useRef(0);
  const drawerControllerRef = useRef<AbortController | undefined>(undefined);

  const currentCursor = cursorHistory[cursorHistory.length - 1];
  const currentPageNumber = cursorHistory.length;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      drawerControllerRef.current?.abort();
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
        description="下方已接入只读资料发布证据追踪投影（不阻塞发布）。资料管理操作审计日志将在后续开放管理写能力后接入。"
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
          items={[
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
          ]}
        />
      </Card>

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
