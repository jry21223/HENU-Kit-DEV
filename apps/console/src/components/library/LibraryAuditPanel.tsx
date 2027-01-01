import { AuditOutlined, ReloadOutlined } from "@ant-design/icons";
import { Alert, Button, Card, Descriptions, Drawer, Empty, Space, Tag, Typography } from "antd";
import { useCallback, useEffect, useRef, useState } from "react";
import { ModuleStateView } from "@/components/ModuleStateView";
import { fetchConsoleLibraryAudit, type ConsoleLibraryAuditPage } from "@/lib/console-gateway";
import { localDateTimeSeconds } from "@/lib/format";
import { shortMaterialDigest } from "@/lib/library-materials";

type AuditState = "idle" | "loading" | "ready" | "empty" | "conflict" | "invalid" | "denied" | "signed_out" | "unavailable";

export function LibraryAuditPanel() {
  const [open, setOpen] = useState(false);
  const [state, setState] = useState<AuditState>("idle");
  const [page, setPage] = useState<ConsoleLibraryAuditPage>();
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>([undefined]);
  const mountedRef = useRef(true);
  const loadSeqRef = useRef(0);
  const controllerRef = useRef<AbortController | undefined>(undefined);
  const currentCursor = cursorHistory[cursorHistory.length - 1];

  useEffect(() => {
    mountedRef.current = true;
    return () => {
    mountedRef.current = false;
    controllerRef.current?.abort();
    };
  }, []);

  const load = useCallback((cursor?: string) => {
    controllerRef.current?.abort();
    const controller = new AbortController();
    controllerRef.current = controller;
    const seq = ++loadSeqRef.current;
    setState("loading");
    void fetchConsoleLibraryAudit({ limit: 20, cursor, signal: controller.signal }).then((result) => {
      if (!mountedRef.current || controller.signal.aborted || seq !== loadSeqRef.current) return;
      if (result.state === "authenticated") {
        setPage(result.page);
        setState(result.page.events.length === 0 ? "empty" : "ready");
      } else {
        setState(result.state);
      }
    });
  }, []);

  useEffect(() => {
    if (open) load(currentCursor);
  }, [open, currentCursor, load]);

  const restart = useCallback(() => {
    setCursorHistory([undefined]);
    setPage(undefined);
    if (currentCursor === undefined) load();
  }, [currentCursor, load]);

  const nextPage = () => {
    if (page?.next_cursor && state === "ready") {
      setCursorHistory((previous) => [...previous, page.next_cursor ?? undefined]);
    }
  };

  const previousPage = () => {
    if (cursorHistory.length > 1 && state !== "loading") {
      setCursorHistory((previous) => previous.slice(0, -1));
    }
  };

  return (
    <>
      <Card
        size="small"
        title={<Space><AuditOutlined /><span>资料库审计</span><Tag color="blue">只读</Tag></Space>}
        extra={<Button icon={<AuditOutlined />} onClick={() => setOpen(true)}>查看审计</Button>}
      >
        <Typography.Text type="secondary">查看当前活动版本事实、激活切换记录和发布证据状态。不会展示对象路径、签名链接或 OSS 凭据。</Typography.Text>
      </Card>
      <Drawer
        open={open}
        title="资料库审计（只读）"
        onClose={() => {
          controllerRef.current?.abort();
          setOpen(false);
        }}
        size="large"
        styles={{ wrapper: { maxWidth: "100vw" } }}
      >
        <Space orientation="vertical" size={14} style={{ width: "100%" }}>
          <Alert type="info" showIcon title="仅供核查的发布事实" description="游标固定在同一活动版本。活动版本切换后，请从第一页重新加载。" />
          {state === "conflict" && (
            <Alert
              type="warning"
              showIcon
              title="活动资料版本已切换，审计游标已失效"
              description="为避免混合两个发布版本的记录，请从第一页重新加载审计记录。"
              action={<Button type="primary" size="small" onClick={restart}>从第一页重新加载</Button>}
            />
          )}
          {state === "invalid" && (
            <Alert type="warning" showIcon title="审计分页参数无效" description="当前分页上下文无法继续读取，请重新加载。" action={<Button type="primary" size="small" onClick={restart}>重新加载</Button>} />
          )}
          {(state === "denied" || state === "signed_out" || state === "unavailable") && (
            <ModuleStateView
              state={state}
              loadingText="正在读取资料库审计…"
              deniedTitle="没有资料库审计读取权限"
              unavailableTitle="暂时无法读取资料库审计"
              unavailableDescription="审计服务暂时不可用，请稍后重试。"
              onRetry={restart}
            />
          )}
          {state === "loading" && !page && <ModuleStateView state="loading" loadingText="正在读取资料库审计…" />}
          {page && (state === "ready" || state === "empty" || state === "loading") && (
            <>
              <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
                <Descriptions.Item label="活动版本">
                  {page.active_release ? <span className="console-code-chip" title={page.active_release.release_id}>{shortMaterialDigest(page.active_release.release_id, 12, 8)}</span> : <Tag color="warning">暂无已激活版本</Tag>}
                </Descriptions.Item>
                <Descriptions.Item label="资料状态">
                  {page.active_release ? `${page.active_release.material_counts.total} 条 · 已发布 ${page.active_release.material_counts.published} · 已撤下 ${page.active_release.material_counts.withdrawn}` : "暂无资料状态事实"}
                </Descriptions.Item>
                <Descriptions.Item label="发布证据">
                  <Tag color={page.release_evidence.projection_status === "ok" ? "success" : "warning"}>{page.release_evidence.projection_status}</Tag>
                  {page.release_evidence.active_delivery_state ? ` ${page.release_evidence.active_delivery_state}` : ""}
                </Descriptions.Item>
                <Descriptions.Item label="检查时间">{localDateTimeSeconds(page.checked_at)}</Descriptions.Item>
              </Descriptions>
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>{page.release_evidence.projection_note}</Typography.Paragraph>
              {state === "empty" ? (
                <Empty description={page.active_release ? "当前活动版本暂无激活切换记录。" : "暂无已激活资料版本和审计记录。"} />
              ) : (
                <Space orientation="vertical" size={10} style={{ width: "100%" }}>
                  {page.events.map((event) => (
                    <Card key={event.event_id} size="small" styles={{ body: { padding: 12 } }}>
                      <Space orientation="vertical" size={4} style={{ width: "100%" }}>
                        <Space wrap>
                          <Tag color="green">release_activated</Tag>
                          <Typography.Text type="secondary">{localDateTimeSeconds(event.occurred_at)}</Typography.Text>
                          <Typography.Text type="secondary">{event.material_count} 条资料</Typography.Text>
                        </Space>
                        <Typography.Text>{event.summary}</Typography.Text>
                        <Typography.Text className="console-code-chip">{shortMaterialDigest(event.release_id, 12, 8)}</Typography.Text>
                      </Space>
                    </Card>
                  ))}
                  <Space wrap>
                    <Button size="small" disabled={cursorHistory.length <= 1 || state === "loading"} onClick={previousPage}>上一页</Button>
                    <Button size="small" type="primary" disabled={!page.next_cursor || state === "loading"} onClick={nextPage}>下一页</Button>
                    <Button size="small" icon={<ReloadOutlined />} onClick={restart}>刷新审计</Button>
                  </Space>
                </Space>
              )}
            </>
          )}
        </Space>
      </Drawer>
    </>
  );
}
