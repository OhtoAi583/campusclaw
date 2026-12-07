# 构建阶段：只依赖 go.mod / go.sum 先下载依赖，源代码变化时不需要重新下载。
ARG GO_IMAGE=golang:1.27.4-alpine
ARG RUNTIME_IMAGE=alpine:3.20
FROM ${GO_IMAGE} AS build
ARG GOPROXY=https://proxy.golang.org,direct
ARG GOSUMDB=sum.golang.org
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/mcp-demo ./cmd/mcp-demo
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/reindex ./cmd/reindex

# 运行阶段：只带二进制，不带源码、不带 .env。
FROM ${RUNTIME_IMAGE}
RUN apk add --no-cache ca-certificates
RUN adduser -D -u 10001 app \
    && mkdir -p /data/uploads \
    && chown -R app:app /data
WORKDIR /app
COPY --from=build /out/server /app/server
COPY --from=build /out/mcp-demo /app/bin/mcp-demo
COPY --from=build /out/reindex /app/bin/reindex
USER app
EXPOSE 8080
ENTRYPOINT ["/app/server"]
