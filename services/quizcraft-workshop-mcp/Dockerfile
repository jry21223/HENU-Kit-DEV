FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go workshop.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/workshop-mcp .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 operator
USER operator
COPY --from=build /out/workshop-mcp /workshop-mcp
HEALTHCHECK CMD wget -q -O /dev/null http://127.0.0.1:8791/healthz || exit 1
ENTRYPOINT ["/workshop-mcp"]
