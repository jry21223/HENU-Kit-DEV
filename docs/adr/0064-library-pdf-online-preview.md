---
status: accepted
amends: 0031
---

# Safe, conversion-free online multi-page PDF preview for public Library materials

ADR-0031 removed the legacy LibreOffice/Python Slides conversion pipeline and
static bundle readers (`reader.tsx` / `slides-viewer.tsx`) because host-side
conversion exhausted CPU/RAM during release preparation and static preview
payloads risked leaking unpublished/paid content and bypassing the private OSS
boundary.

Students frequently need to inspect more than the page-1 cover thumbnail before
committing mobile bandwidth to downloading a large PDF. This decision amends
ADR-0031 strictly to allow **on-demand, conversion-free online multi-page
preview for verified public-free `.pdf` materials** while preserving every
host-resource, private-OSS, and security invariant established by ADR-0027 and
ADR-0031.

## Decision

- **No server-side conversion**: Release preparation, sealing, and activation
  remain 100% conversion-free (`slides.status = "disabled"`, empty
  `derived-inventory.json`, `materials.slides = NULL`). No LibreOffice, Python,
  or poppler workload is added to `services/library` or `services/portal-gateway`.
- **Library owner preview-grant boundary**: `services/library` exposes
  `GET /api/v1/public-materials/{material_id}/preview-grant` on the existing
  download service HMAC ring. It validates an active `published` + `public_free`
  snapshot, strictly restricts eligibility to `.pdf` filenames (`415
  PREVIEW_FORMAT_UNSUPPORTED` for non-PDFs), verifies the exact OSS object
  (`Head` bytes/SHA-256/AES256/VersionId + `AnonymousDenied`), signs a 55-second
  `GET` capability with `response-content-disposition=inline`, and **never**
  writes to `library_download_start_events`.
- **Portal Gateway streaming Range proxy**: `services/portal-gateway` exposes
  anonymous `GET` and `HEAD` `/api/v1/library/materials/{material_id}/preview`.
  Signed OSS URLs never leave server-to-server traffic and never appear in page
  JSON, state, or redirects. Portal Gateway validates the grant (`PublicOSSHost`,
  `/releases/` prefix, `OSS4-HMAC-SHA256`, TTL <= 60s, `inline` `.pdf`
  disposition, `CheckRedirect: ErrUseLastResponse`), supports `ETag`/`304` and
  single-range `206 Partial Content` streaming with O(1) memory, peeks the first
  5 bytes on byte-0 reads to require the `%PDF-` magic header (`415` on spoofed
  HTML/SVG), and enforces `Content-Type: application/pdf`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and
  `Content-Security-Policy: default-src 'none'; frame-ancestors 'self'; form-action 'none'; base-uri 'none'`.
- **Portal multi-page UI & non-PDF degradation**: `apps/portal` adds clear
  「在线预览」 entry points on Library cards, material detail pages, and the
  cover lightbox without adding external npm dependencies (`pnpm-lock.yaml`
  unchanged). PDF materials support multi-page browsing (page turn, page jump,
  zoom, keyboard shortcuts, mobile touch swipe, >15 MB traffic confirmation,
  and graceful fallback + download); non-PDF formats display the cover,
  metadata/summary/tags, an explicit 「暂仅支持 PDF 在线多页预览」 notice, and
  one-click download. Legacy `/library/read/` and `/library/slides/` routes
  continue redirecting to `/library/item/{id}`, and no paid/static text enters
  production artifacts.

## Consequences

- Students can browse multi-page PDFs before downloading without inflating
  `Download Start` counts or triggering server-side document conversion.
- Non-PDF formats remain download-only with honest cover/metadata preview.
- Private OSS bucket isolation, signed-URL secrecy, and zero-XSS MIME
  enforcement hold end-to-end.
