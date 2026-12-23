# Stage 1: Build Studio WebUI (embedded into the Go binary via go:embed)
FROM node:22-alpine AS web-builder
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# Stage 2: Build zero-dependency Go binary
FROM golang:1.23-alpine AS go-builder
WORKDIR /src
COPY go.mod ./
COPY . .
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/mock-llm ./cmd/mock-llm

# Stage 3: Minimal runtime image (file-based SSOT, CA certs for HTTPS recording)
FROM alpine:3.20
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 mockllm
WORKDIR /app
COPY --from=go-builder /out/mock-llm /usr/local/bin/mock-llm
COPY --chown=mockllm:mockllm replay/cassettes ./replay/cassettes
RUN mkdir -p /app/data/studio && chown -R mockllm:mockllm /app/data
USER mockllm

EXPOSE 18080
ENTRYPOINT ["mock-llm"]
CMD ["-addr", "0.0.0.0:18080", "-storage", "file", "-data-dir", "/app/data/studio", "-cassettes-dir", "/app/replay/cassettes"]
