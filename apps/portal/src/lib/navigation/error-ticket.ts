export function errorTicketHref(source: string, requestId?: string | null) {
  const params = new URLSearchParams({ source });
  if (requestId) params.set("request_id", requestId);
  return `/account/tickets?${params}`;
}

// The URL may be supplied directly. Never forward arbitrary query fields through login.
export function readErrorTicket(params: Pick<URLSearchParams, "get">) {
  const source = params.get("source");
  if (params.get("ticket") || !source || !/^\/(?!\/)[\w./%~-]{0,511}$/.test(source)) return null;
  const id = params.get("request_id");
  const requestId = id && /^req_[A-Za-z0-9_-]{1,116}$/.test(id) ? id : null;
  return {
    source,
    requestId,
    body: `出错页面：${source}${requestId ? `\n错误编号：${requestId}` : ""}\n\n`,
  };
}
