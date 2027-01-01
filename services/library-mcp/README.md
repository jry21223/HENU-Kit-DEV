# Library Read-Only MCP

学生自主运营 · 非河南大学官方项目

Read-only Streamable HTTP MCP server exposing HENU-Kit's public Library catalog,
subject counts, download links, and contributor leaderboard to AI agents
(`ADR-0033`, `ADR-0031` Download-Only).

## Endpoints

- `GET /healthz`: unauthenticated readiness check returning `200 {"ok":true}`.
- `POST /mcp`, `DELETE /mcp`: Streamable HTTP MCP endpoint requiring
  `Authorization: Bearer <LIBRARY_MCP_ACCESS_TOKEN>` (validated with
  `crypto/subtle` constant-time comparison).

## Tools (Strictly Read-Only)

- `search_library_materials`: searches and filters active public materials by
  keyword (`query`), `subject`, and `material_type` (`handout`, `exam`,
  `slides`, `exercise`, `answer`, `note`, `textbook`), sorted by `relevance`,
  `downloads`, or `title`, with an in-memory 30s catalog cache.
- `get_library_material`: fetches metadata, attribution (if public), and public
  download URLs for a single `material_id` UUID (`download_only: true`, no
  online full-text preview).
- `list_library_subjects`: aggregates subjects across the active public release
  with optional per-type breakdowns and overall type counts.
- `get_library_leaderboard`: summarizes all-time rankings and contributor
  acknowledgements. Omit `scope` for normal use. Legacy scope filters and
  structured season fields remain supported for existing clients.

### First-page covers

Search results (`structuredContent.materials[]`) and details
(`structuredContent.material`) share an optional string field, `cover_url`.
For example, a card can load
`https://henukit.cn/api/v1/library/materials/84d387fe-2df6-5ff0-b653-bdee6519c849/cover`.
The server builds this link from the material UUID and the configured HTTPS
Portal base (henukit.cn or a subdomain). It accepts a matching Portal route
or a stored cover eligible for a Library grant. Missing or unsupported sources
omit the field. Clients should fall back to a text card if the field is absent
or the image fails to load. Text summaries and download links are unchanged.

## Configuration

- `LIBRARY_MCP_ACCESS_TOKEN`: required Bearer token (service fails closed if unset).
- `LIBRARY_MCP_ADDR`: listen address (default `:8101`).
- `LIBRARY_URL`: upstream Library base URL (default `http://library:8095`).
- `LIBRARY_PUBLIC_BASE_URL`: public Portal base URL for download and cover links (default `https://henukit.cn`).
- `LIBRARY_DOWNLOAD_CLIENT_ID`, `LIBRARY_DOWNLOAD_KEY_ID`, `LIBRARY_DOWNLOAD_SECRET`:
  download-service HMAC credentials matching `services/library` (`authenticateDownload`).

## Validation

```sh
CGO_ENABLED=1 go test -race -count=1 -timeout=60s ./...
go vet ./...
```

## Optional local submission companion

The HTTP server above remains read-only in both anonymous and Bearer modes.
See [local submission MCP](./cmd/submissions/README.md) for the separately
gated macOS stdio command and interactive Portal approval flow.
