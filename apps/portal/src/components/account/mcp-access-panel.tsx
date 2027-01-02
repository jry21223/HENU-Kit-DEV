"use client";

import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { useAccountConsoleUnauthorizedHandler } from "@/components/account/account-console-session";
import { CampusBindErrorCard } from "@/components/account/campus-bind-error-card";
import { McpElectricitySection } from "@/components/account/mcp-electricity-section";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { formatPortalError } from "@/lib/api/client";
import {
  bindMcpCampusAccount,
  campusBindFeedback,
  createMcpToken,
  getMcpAccess,
  revokeMcpToken,
  unbindMcpCampusAccount,
  type CampusBindFeedback,
  type CreateMcpTokenInput,
  type McpAccess,
  type McpAccessSnapshot,
  type McpCall,
  type McpScope,
  type McpToken,
  type McpTool,
} from "@/lib/api/mcp-access";

const muted = "text-sm leading-6 text-ink/70";
const field = "grid gap-1 font-mono text-xs text-ink/70";
const code = "break-all font-mono text-xs leading-6";
const clients = ["Claude", "Cursor", "Codex", "Orca"] as const;
const scopes = { "campus:read": "个人只读", "campus:write": "敏感写入" } satisfies Record<McpScope, string>;
const dateFormat = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Shanghai" });

function displayDate(value: string) {
  const timestamp = Date.parse(value);
  return Number.isNaN(timestamp) ? "—" : dateFormat.format(timestamp);
}

function endpoint(value: string | undefined): string | null {
  if (!value) return null;
  try {
    const url = new URL(value);
    if (url.username || url.password || url.hash) return null;
    const loopback = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
    return url.protocol === "https:" || (url.protocol === "http:" && loopback) ? url.href : null;
  } catch {
    return null;
  }
}

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section aria-labelledby={id} className="min-w-0 space-y-4 border-t border-line py-6">
      <h2 id={id} className="font-display text-xl font-semibold tracking-tight">{title}</h2>
      {children}
    </section>
  );
}

function Copy({ text, label }: { text: string; label: string }) {
  const [feedback, setFeedback] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setFeedback("已复制");
    } catch {
      setFeedback("复制失败，请选中文字手动复制。");
    }
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button type="button" variant="outline" onClick={() => void copy()}>{label}</Button>
      <span role="status" className={muted}>{feedback}</span>
    </div>
  );
}

function ToolList({ tools }: { tools: McpTool[] }) {
  return (
    <ul className="mt-2 grid gap-2">
      {tools.map(({ name, description }) => (
        <li key={name} className="min-w-0">
          <code className={code}>{name}</code>
          <p className={`${muted} [overflow-wrap:anywhere]`}>{description}</p>
        </li>
      ))}
    </ul>
  );
}

const serverInfo = [
  { name: "henu-public", label: "校园校历与美食" },
  { name: "henu-library", label: "资料库" },
  { name: "henu-kb", label: "校园知识库" },
];

type PublicServer = (typeof serverInfo)[number] & { url: string };

function shellQuote(url: string) {
  return `'${url.replaceAll("'", "'\\''")}'`;
}

function publicConfiguration(client: (typeof clients)[number], servers: PublicServer[]) {
  if (client === "Codex") {
    return servers.map(({ name, url }) => `codex mcp add ${name} --url ${shellQuote(url)}`).join("\n");
  }
  if (client === "Orca") {
    return servers.map(({ name, url }) => `orca bot tools add ${shellQuote(url)} --name ${name}`).join("\n");
  }
  return JSON.stringify({ mcpServers: Object.fromEntries(servers.map(({ name, url }) => [name,
    client === "Claude" ? { command: "npx", args: ["-y", "mcp-remote", url] } : { url },
  ])) }, null, 2);
}

function ConfigCode({ text }: { text: string }) {
  return <pre className="min-w-0 whitespace-pre-wrap border border-line p-3 [overflow-wrap:anywhere]"><code className="font-mono text-xs leading-6">{text}</code></pre>;
}

type CommandArea = "campus" | "token";
type CommandMessage = {
  area: CommandArea;
  text: string;
  code?: string;
  bindError?: CampusBindFeedback;
  error?: true;
};

function CommandFeedback({
  area,
  message,
  pending,
  onFocusUsername,
  onFocusPassword,
}: {
  area: CommandArea;
  message: CommandMessage | null;
  pending: CommandArea | null;
  onFocusUsername?: () => void;
  onFocusPassword?: () => void;
}) {
  if (pending === area) return <p role="status" className={muted}>正在处理…</p>;
  if (message?.area !== area) return null;
  if (message.bindError) {
    return (
      <CampusBindErrorCard
        key={`${message.bindError.code}:${message.bindError.requestId ?? ""}:${message.bindError.stage}:${message.bindError.reason}`}
        feedback={message.bindError}
        onFocusUsername={onFocusUsername}
        onFocusPassword={onFocusPassword}
      />
    );
  }
  return (
    <p role={message.error ? "alert" : "status"} className={muted}>
      {message.text}
      {message.code && <code className={`${code} ml-2`}>{message.code}</code>}
    </p>
  );
}

function PublicAccess({ data }: { data: McpAccess }) {
  const urls = [data.configured ? data.public_mcp_url : undefined, data.library_mcp_url, data.kb_mcp_url];
  const servers = serverInfo.flatMap((server, index) => {
    const url = endpoint(urls[index]);
    return url ? [{ ...server, url }] : [];
  });
  const tools = data.configured ? data.public_tools ?? [] : [];
  return (
    <Section id="mcp-public-title" title="公开只读 MCP 入口">
      {servers.length === 0 ? <p className={muted}>暂无开放的公开入口。</p> : (
        <>
          <p className={muted}>公开入口无需个人令牌。选择客户端即可复制所有可用入口的配置。</p>
          <dl className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {servers.map(({ name, label, url }) => (
              <div key={name} className="min-w-0 border border-line p-3">
                <dt className="text-sm font-medium">{label}</dt>
                <dd className={code}>{url}</dd>
              </div>
            ))}
          </dl>
          {tools.length > 0 && (
            <details>
              <summary className="min-h-11 cursor-pointer py-3 text-sm">校园校历与美食工具</summary>
              <ToolList tools={tools} />
            </details>
          )}
          <Tabs defaultValue="Claude">
            <TabsList aria-label="MCP 客户端">
              {clients.map((client) => <TabsTrigger key={client} value={client}>{client}</TabsTrigger>)}
            </TabsList>
            {clients.map((client) => {
              const configuration = publicConfiguration(client, servers);
              const instruction = client === "Claude" ? "将以下配置添加到 Claude Desktop 的 claude_desktop_config.json。"
                : client === "Cursor" ? "将以下配置添加到 Cursor 的 mcp.json。" : "在终端中运行以下命令。";
              return (
                <TabsContent key={client} value={client} className="space-y-3">
                  <p className={muted}>{instruction}</p>
                  <ConfigCode text={configuration} />
                  <Copy text={configuration} label="复制配置" />
                </TabsContent>
              );
            })}
          </Tabs>
        </>
      )}
    </Section>
  );
}

function CampusAccount({
  account,
  busy,
  message,
  pending,
  onBind,
  onUnbind,
  usernameRef,
}: {
  account: McpAccessSnapshot["campus_account"];
  busy: boolean;
  message: CommandMessage | null;
  pending: CommandArea | null;
  onBind: (username: string, password: string) => void;
  onUnbind: () => void;
  usernameRef: React.RefObject<HTMLInputElement | null>;
}) {
  const passwordRef = useRef<HTMLInputElement>(null);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const password = event.currentTarget.elements.namedItem("password") as HTMLInputElement;
    password.value = "";
    onBind(String(data.get("username")).trim(), String(data.get("password")));
  }
  return (
    <Section id="mcp-campus-title" title="校园账号绑定">
      <p role="status" className={muted}>
        {account.degraded ? "已绑定，部分功能可用" : account.bound ? "已绑定" : "未绑定"}
        {account.degraded && "。教务功能仍可使用，依赖统一认证的功能暂不可用。"}
      </p>
      <p className={muted}>绑定后，个人 MCP 可使用对应的校园功能。校园凭据在服务器上加密保存，且不会发送给 AI 模型。</p>
      {(!account.bound || account.degraded) && (
        <form method="post" aria-labelledby="mcp-campus-title" className="max-w-xl space-y-3" onSubmit={submit}>
          <fieldset disabled={busy} className="grid gap-3 sm:grid-cols-2">
            <label className={field}>
              学号
              <Input ref={usernameRef} name="username" autoComplete="off" maxLength={128} required />
            </label>
            <label className={field}>
              密码
              <Input ref={passwordRef} name="password" type="password" autoComplete="off" maxLength={1024} required />
            </label>
          </fieldset>
          <Button type="submit" disabled={busy}>{account.bound ? "重新绑定" : "绑定校园账号"}</Button>
        </form>
      )}
      {account.bound && <Button type="button" variant="outline" disabled={busy} onClick={onUnbind}>解除校园绑定</Button>}
      <CommandFeedback
        area="campus"
        message={message}
        pending={pending}
        onFocusUsername={() => usernameRef.current?.focus()}
        onFocusPassword={() => passwordRef.current?.focus()}
      />
    </Section>
  );
}

function OneTimeToken({ plaintext, url, onDismiss }: { plaintext: string; url: string; onDismiss: () => void }) {
  const title = useRef<HTMLHeadingElement>(null);
  useEffect(() => { title.current?.focus(); }, [plaintext]);

  const config = JSON.stringify({
    mcpServers: { "henu-personal": { url, headers: { Authorization: `Bearer ${plaintext}` } } },
  }, null, 2);
  return (
    <section aria-labelledby="mcp-plaintext-title" className="space-y-3 border border-accent p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="mcp-plaintext-title" ref={title} tabIndex={-1} className="font-semibold">个人令牌已创建</h3>
        <Button type="button" variant="outline" onClick={onDismiss}>关闭明文</Button>
      </div>
      <p className={muted}>此明文令牌仅显示一次，离开或关闭后无法再次查看。</p>
      <code className={code}>{plaintext}</code>
      <Copy text={plaintext} label="复制令牌" />
      <p className={muted}>个人 MCP 配置 · Cursor</p>
      <ConfigCode text={config} />
      <Copy text={config} label="复制个人配置" />
    </section>
  );
}

const ttlOptions = [
  { value: "1", label: "1 天" },
  { value: "7", label: "7 天" },
  { value: "0", label: "永久" },
] as const;

function TokenManager({ data, busy, feedback, plaintext, onCreate, onRevoke, onDismiss }: {
  data: McpAccessSnapshot;
  busy: boolean;
  feedback: ReactNode;
  plaintext: string | null;
  onCreate: (input: CreateMcpTokenInput) => Promise<boolean>;
  onRevoke: (tokenID: string) => void;
  onDismiss: () => void;
}) {
  const [validation, setValidation] = useState("");
  const [ttlDays, setTtlDays] = useState("7");
  const [now, setNow] = useState(Date.now);
  const createButton = useRef<HTMLButtonElement>(null);
  const url = endpoint(data.personal_mcp_url);
  const tokens = data.tokens ?? [];
  const readTools = data.personal_read_tools ?? [];
  const writeTools = data.personal_write_tools ?? [];

  useEffect(() => {
    if (tokens.length === 0) return;
    const timer = window.setInterval(() => setNow(Date.now()), 30_000);
    return () => window.clearInterval(timer);
  }, [tokens.length]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    const label = String(fields.get("label") ?? "").trim();
    const selected = fields.getAll("scope") as McpScope[];
    if (!label || selected.length === 0) {
      setValidation("请填写令牌备注，并至少选择一项权限。");
      return;
    }
    setValidation("");
    if (await onCreate({ label, scopes: selected, ttl_days: Number(ttlDays) })) {
      form.reset();
      setTtlDays("7");
    }
  }

  return (
    <Section id="mcp-tokens-title" title="个人 MCP 令牌">
      {url ? <p className={code}>{url}</p> : <p className={muted}>个人接入地址暂不可用，请稍后重试。</p>}
      {(readTools.length > 0 || writeTools.length > 0) && (
        <details>
          <summary className="min-h-11 cursor-pointer py-3 text-sm">个人 MCP 可用工具</summary>
          {readTools.length > 0 && <div className="pb-3"><h3 className="text-sm font-medium">个人只读工具</h3><ToolList tools={readTools} /></div>}
          {writeTools.length > 0 && <div><h3 className="text-sm font-medium">敏感写入工具</h3><ToolList tools={writeTools} /></div>}
        </details>
      )}
      <form aria-labelledby="mcp-tokens-title" className="max-w-xl space-y-3" onSubmit={(event) => void submit(event)}>
        <fieldset disabled={busy || !url} className="space-y-3">
          <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_9rem]">
            <label className={field}>令牌备注<Input name="label" maxLength={80} required /></label>
            <div className={field}>
              <span id="mcp-ttl-label">有效期</span>
              <Select
                id="mcp-ttl-days"
                name="ttl_days"
                variant="underline"
                value={ttlDays}
                onValueChange={setTtlDays}
                options={ttlOptions}
                disabled={busy || !url}
                aria-labelledby="mcp-ttl-label"
              />
            </div>
          </div>
          <fieldset className="[&_input]:accent-ink">
            <legend className="font-mono text-xs text-ink/70">权限</legend>
            <label className="flex min-h-11 items-center gap-2 text-sm"><input name="scope" type="checkbox" value="campus:read" defaultChecked />个人只读（campus:read）</label>
            <label className="flex min-h-11 items-center gap-2 text-sm"><input name="scope" type="checkbox" value="campus:write" />敏感写入（campus:write · 需两阶段确认）</label>
          </fieldset>
          {validation && <p role="alert" className={muted}>{validation}</p>}
          <Button ref={createButton} type="submit">创建令牌</Button>
        </fieldset>
      </form>
      {feedback}
      {plaintext && url && (
        <OneTimeToken plaintext={plaintext} url={url} onDismiss={() => { onDismiss(); createButton.current?.focus(); }} />
      )}
      {tokens.length === 0 ? <p className={muted}>暂无个人令牌。</p> : (
        <ul className="divide-y divide-line border-y border-line">
          {tokens.map((token) => {
            const status = token.revoked_at ? "已吊销" : (token.expires_at && Date.parse(token.expires_at) <= now) ? "已过期" : "有效";
            return (
              <li key={token.token_id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0">
                  <p className="break-all font-medium">{token.label}</p>
                  <p className={code}>{token.token_prefix} · {status}</p>
                  <p className={muted}>
                    {(token.scopes ?? []).map((scope) => scopes[scope]).join("、")} · {token.expires_at ? `到期 ${displayDate(token.expires_at)}` : "永久有效"}
                  </p>
                </div>
                {status === "有效" && (
                  <Button type="button" variant="outline" disabled={busy} aria-label={`吊销 ${token.label}`} onClick={() => onRevoke(token.token_id)}>吊销</Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Section>
  );
}

function RecentCalls({ calls }: { calls: McpCall[] }) {
  return (
    <Section id="mcp-calls-title" title="最近 MCP 调用记录">
      {calls.length === 0 ? <p className={muted}>暂无调用记录。</p> : (
        <div className="overflow-x-auto focus-visible:outline-2 focus-visible:outline-focus-ring" tabIndex={0} role="region" aria-label="调用记录表格">
          <table className="w-full text-left font-mono text-xs">
            <thead className="border-y border-line text-ink/70">
              <tr>{["时间（北京时间）", "工具", "令牌前缀", "权限", "结果", "耗时"].map((label) => (
                <th key={label} scope="col" className="whitespace-nowrap p-2 font-medium">{label}</th>
              ))}</tr>
            </thead>
            <tbody className="divide-y divide-line border-b border-line">
              {calls.map((call) => (
                <tr key={call.id}>
                  <td className="whitespace-nowrap p-2">{displayDate(call.created_at)}</td>
                  <td className="p-2">{call.tool_name}</td>
                  <td className="p-2">{call.token_prefix}</td>
                  <td className="p-2">{call.required_scope || "—"}</td>
                  <td className="whitespace-nowrap p-2">{call.ok ? "成功" : "失败"}</td>
                  <td className="whitespace-nowrap p-2">{call.latency_ms} ms</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Section>
  );
}

export function AccountMcpPanel() {
  const handleUnauthorized = useAccountConsoleUnauthorizedHandler();
  const [data, setData] = useState<McpAccess | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [pending, setPending] = useState<CommandArea | null>(null);
  const [message, setMessage] = useState<CommandMessage | null>(null);
  const [issued, setIssued] = useState<{ id: string; plaintext: string } | null>(null);
  const actionInFlight = useRef(false);
  const pageVersion = useRef(0);
  const campusUsernameRef = useRef<HTMLInputElement>(null);

  function focusCampusSection() {
    const heading = document.getElementById("mcp-campus-title");
    heading?.scrollIntoView?.({ behavior: "smooth", block: "start" });
    if (campusUsernameRef.current) {
      campusUsernameRef.current.focus();
    } else if (heading) {
      heading.setAttribute("tabindex", "-1");
      heading.focus();
    }
  }

  useEffect(() => {
    const controller = new AbortController();
    void getMcpAccess(controller.signal).then((result) => {
      if (controller.signal.aborted) return;
      if (result.configured === true || result.configured === false) setData(result);
      else setLoadFailed(true);
    }, (error: unknown) => {
      if (!controller.signal.aborted && !handleUnauthorized(error)) setLoadFailed(true);
    });
    return () => controller.abort();
  }, [attempt, handleUnauthorized]);

  useEffect(() => {
    // Clear the secret before a browser can retain this document in its back/forward cache.
    const clearIssued = () => {
      pageVersion.current += 1;
      flushSync(() => setIssued(null));
    };
    const restore = (event: PageTransitionEvent) => {
      if (event.persisted) {
        setData(null);
        setMessage(null);
        setLoadFailed(false);
        setAttempt((value) => value + 1);
      }
    };
    window.addEventListener("pagehide", clearIssued);
    window.addEventListener("pageshow", restore);
    return () => {
      pageVersion.current += 1;
      window.removeEventListener("pagehide", clearIssued);
      window.removeEventListener("pageshow", restore);
    };
  }, []);

  async function command<T>(
    area: CommandArea,
    request: () => Promise<T>,
    apply: (result: T) => void,
    success?: string,
    feedback?: (error: unknown) => CampusBindFeedback,
  ) {
    if (actionInFlight.current) return false;
    actionInFlight.current = true;
    const version = pageVersion.current;
    setPending(area);
    setMessage(null);
    try {
      const result = await request();
      if (version !== pageVersion.current) return false;
      apply(result);
      if (success) setMessage({ area, text: success });
      return true;
    } catch (error) {
      if (version === pageVersion.current && !handleUnauthorized(error)) {
        if (feedback) {
          const bindError = feedback(error);
          setMessage({ area, text: bindError.text, code: bindError.code, bindError, error: true });
        } else {
          setMessage({ area, text: formatPortalError(error), error: true });
        }
      }
      return false;
    } finally {
      actionInFlight.current = false;
      setPending(null);
    }
  }

  function updateCampusAccount({ campus_account }: { campus_account: McpAccessSnapshot["campus_account"] }) {
    setData((current) => current?.configured ? { ...current, campus_account } : current);
  }

  function replaceToken(token: McpToken) {
    setData((current) => {
      if (!current?.configured) return current;
      const tokens = current.tokens ?? [];
      const updated = tokens.some((item) => item.token_id === token.token_id)
        ? tokens.map((item) => item.token_id === token.token_id ? token : item)
        : [token, ...tokens];
      return { ...current, tokens: updated };
    });
  }

  return (
    <div className="mt-8">
      {loadFailed && (
        <div className="flex flex-wrap items-center gap-3 border-y border-line py-4">
          <p role="status" className={muted}>MCP 接入服务暂时不可用，请稍后重试。</p>
          <Button type="button" variant="outline" onClick={() => { setLoadFailed(false); setAttempt((value) => value + 1); }}>重试</Button>
        </div>
      )}
      {!data && !loadFailed && <p role="status" className={muted}>正在加载 MCP 接入信息…</p>}
      {data?.configured === false && <p role="status" className={`${muted} mb-4`}>个人 MCP 暂未开启。</p>}
      {data && <PublicAccess data={data} />}
      {data?.configured && (
        <>
          <CampusAccount
            account={data.campus_account}
            busy={pending !== null}
            message={message}
            pending={pending}
            usernameRef={campusUsernameRef}
            onBind={(username, password) => void command("campus", () => bindMcpCampusAccount(username, password), updateCampusAccount, "校园账号已绑定。", campusBindFeedback)}
            onUnbind={() => void command("campus", unbindMcpCampusAccount, updateCampusAccount, "已解除校园绑定。")}
          />
          <McpElectricitySection
            initialSummary={data.electricity}
            campusBound={data.campus_account.bound}
            campusBusy={pending === "campus"}
            onFocusCampus={focusCampusSection}
          />
          <TokenManager data={data} busy={pending !== null} plaintext={issued?.plaintext ?? null}
            feedback={<CommandFeedback area="token" message={message} pending={pending} />}
            onCreate={(input) => command("token", () => createMcpToken(input), ({ token, plaintext_token }) => {
              replaceToken(token);
              setIssued({ id: token.token_id, plaintext: plaintext_token });
            })}
            onRevoke={(id) => void command("token", () => revokeMcpToken(id), ({ token }) => {
              replaceToken(token);
              setIssued((current) => current?.id === id ? null : current);
            }, "令牌已吊销。")}
            onDismiss={() => setIssued(null)}
          />
          <RecentCalls calls={data.recent_calls ?? []} />
        </>
      )}
    </div>
  );
}
