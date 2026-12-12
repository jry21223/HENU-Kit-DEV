# Library Read-Only MCP server (ADR-0033 / ADR-0031 Download-Only):
# exposes read-only public catalog search, material metadata/download links,
# subject summary, and contributor leaderboard over Streamable HTTP. Fails
# closed without LIBRARY_MCP_ACCESS_TOKEN; Library remains the sole data owner.
FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/library-mcp ./cmd/server

FROM alpine:3.22
RUN apk upgrade --no-cache && adduser -D -u 10001 henukit
USER henukit
COPY --from=build /out/library-mcp /library-mcp
EXPOSE 8101
ENTRYPOINT ["/library-mcp"]
