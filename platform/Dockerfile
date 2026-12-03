FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY platform/web/package.json platform/web/pnpm-lock.yaml* ./
RUN corepack enable && pnpm install --frozen-lockfile || pnpm install
COPY platform/web/ ./
RUN pnpm build

FROM golang:1.25-alpine AS go-builder
WORKDIR /src
COPY protocol ./protocol
COPY service ./service
COPY shared ./shared
COPY terminal ./terminal
COPY platform ./platform
COPY --from=web-builder /src/internal/webui/dist ./platform/internal/webui/dist
WORKDIR /src/platform
RUN go build -trimpath -ldflags="-s -w" -o /out/yulang-gps-platform ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/yulang-gps-platform /app/yulang-gps-platform
COPY platform/config.example.yaml /app/config.example.yaml
EXPOSE 808 18080
ENTRYPOINT ["/app/yulang-gps-platform", "-config", "/app/config.yaml"]
