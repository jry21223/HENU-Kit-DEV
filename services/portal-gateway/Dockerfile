ARG DOCKER_HUB_PREFIX=

FROM ${DOCKER_HUB_PREFIX}library/golang:1.26.12-alpine AS build
RUN apk add --no-cache git ca-certificates
ENV GOPROXY=https://goproxy.cn,direct
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod /usr/local/go/bin/go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 /usr/local/go/bin/go build -trimpath -ldflags="-s -w" -o /out/portal-gateway ./cmd/server

FROM ${DOCKER_HUB_PREFIX}library/alpine:3.22
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates && addgroup -S portal && adduser -S -G portal portal
COPY --from=build /out/portal-gateway /usr/local/bin/portal-gateway
USER portal
EXPOSE 8084
ENTRYPOINT ["/usr/local/bin/portal-gateway"]
