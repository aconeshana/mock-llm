# Mock LLM Studio

Zero-dependency Go server with an embedded React/TypeScript console for **recording, governing, and deterministically replaying multi-protocol LLM traffic** across **OpenAI Chat Completions**, **OpenAI Responses**, **Anthropic Messages**, and **Google Gemini GenerateContent**.

Every UI action is backed by a headless REST API (`/api/v1/*`, `/api/v1/openapi.json`) so both humans and AI agents can record, organize, inspect coverage, and run regression suites programmatically.

## Highlights

- **Single Source of Truth (`replay/cassettes/`)**: All **774 scenarios** (**137 logical groups**) — including real upstream recordings and 17 synthetic SSE wire-fault cases — live in one canonical JSON store under `replay/cassettes/` with governance metadata embedded on each interaction (`mock-llm.cassette.v1`). No duplicate scenario mirror is written to disk.
- **Orthogonal Coverage Matrix (`/overview`)**: Tracks **11 pure request/input dimensions** (`protocol`, `provider`, `stream`, `max_tokens`, `effort`, `thinking`, `functions`, `tool_choice`, `format`, `multimodal`, `temperature`) plus **6 converged L1/L2/L3 cross-feature views** (excluding negative probes and synthetic fault suites from denominators).
- **Two-Level Scenario Catalog (`/scenarios`)**: Aggregates cross-protocol and cross-vendor variants into stable global groups (`G001`–`G137`), with contextual filters for Deep Thinking (`intent`, `mechanism`, `level`, `effect`), structured negative-probe columns (`extra` / `missing` / `invalid`), and per-frame SSE JSON beautification.
- **Dual Recording & Replay Workflows**:
  - **Record (`/record`)**: cURL parsing (`POST /api/v1/record/parse-curl`), direct structured recording (`POST /api/v1/record/execute`), and transparent proxy capture (`/__mock/record/*`) with automatic credential scrubbing.
  - **Replay (`/replay`)**: Sub-millisecond zero-header suite mounting (`/api/v1/replay/mount`), batch regression against a target gateway with optional Mock Server coordination (`/api/v1/replay/runs`), and synthetic SSE fault injection (TCP RST via `http.Hijacker`, half-packet slicing, CRLF/bare-CR, corrupt chunks, mid-stream errors).
- **Managed Endpoints (`/endpoints`)**: Manage upstream LLM inference endpoints (for recording) and target gateway endpoints (for regression replay) with connectivity probing (`POST /api/v1/endpoints/{id}/ping`).
- **Pluggable Storage (`file` / `mysql`)**: Defaults to `-storage=file` (zero external dependencies) with an interchangeable MySQL repository (`internal/studio/mysql_schema.sql`).

## Architecture

```mermaid
flowchart TB
    subgraph UI["Studio WebUI (React + Vite :5173 or embedded at /)"]
        P1["/overview 覆盖总览"]
        P2["/scenarios 场景管理"]
        P3["/record 录制中心"]
        P4["/replay 回放测试"]
        P5["/endpoints 端点管理"]
    end

    subgraph SRV["Go Server (:18080)"]
        ST["Studio Headless API\n/api/v1/*"]
        MK["Mock Replay Surface\n/v1/chat/completions\n/v1/responses\n/v1/messages"]
        PR["Runtime Control & Proxy\n/__mock/replay/*\n/__mock/record/*"]
    end

    subgraph STORE["Repository Layer"]
        RF["FileRepository (default)"]
        RM["MySQLRepository (optional)"]
    end

    subgraph DISK["Disk Layout"]
        CS["replay/cassettes/ (SSOT)\n- volcengine-ark/ (256)\n- sglang-router/ (250)\n- sglang-worker/ (251)\n- synthetic-sse-faults/ (17)"]
        DS["data/studio/ (runtime only)\n- suites.json\n- endpoints.json\n- runs/*.json"]
    end

    UI --> ST
    ST --> STORE
    STORE --> RF
    STORE --> RM
    RF <--> CS
    RF <--> DS
    MK <-->|"mount / load"| CS
    PR -->|"proxy stop"| CS
```

## Quick Start

```bash
cd mock-llm

# Run Studio WebUI (/) + Headless API (/api/v1/*) + Mock LLM server
go run ./cmd/mock-llm -addr 127.0.0.1:18080 -storage file -data-dir data/studio -cassettes-dir replay/cassettes
```

Or use the `Makefile` shortcuts:

```bash
make gen     # regenerate replay/cases.sh & record/cases.sh
make check   # frontend typecheck/test/build + go vet + go test -race + binary build
make run     # run server on ADDR (default 127.0.0.1:18080)
```

For frontend development with hot reload:

```bash
cd mock-llm/web
MOCK_LLM_TARGET=http://127.0.0.1:18080 pnpm dev --host 127.0.0.1 --port 5173
```

### Run with Docker

```bash
docker build -t mock-llm:local .
docker run --rm -p 18080:18080 \
  -v "$(pwd)/replay/cassettes:/app/replay/cassettes" \
  -v "$(pwd)/data/studio:/app/data/studio" \
  mock-llm:local
```

## Directory Layout

```text
mock-llm/
├── cmd/mock-llm/                      # Server entrypoint (flags: -addr, -storage, -data-dir, -cassettes-dir)
├── replay/
│   ├── cassettes/                     # [SSOT] Canonical credential-scrubbed cassettes (774 scenarios)
│   │   ├── volcengine-ark/            # 256 real recordings (Chat / Responses / Messages / Auxiliary)
│   │   ├── sglang-router/             # 250 real recordings (sgl-router)
│   │   ├── sglang-worker/             # 251 real recordings (Python worker)
│   │   └── synthetic-sse-faults/      # 17 wire-level SSE fault scenarios (TCP RST, slicing, EOL, etc.)
│   ├── openapi.yaml                   # AI-facing OpenAPI spec for replay & SSE fault directives
│   └── cases.sh                       # Generated curl CLI runner
├── record/
│   ├── openapi.yaml                   # AI-facing OpenAPI spec for proxy recording
│   ├── cases.sh                       # Generated curl CLI recording runner
│   ├── upstream.example.json          # Template for local upstream credentials
│   └── upstream.local.json            # Gitignored local credentials (never commit)
├── data/studio/                       # [GITIGNORED] Runtime metadata only (no duplicate scenarios/)
│   ├── suites.json                    # Suite directory
│   ├── endpoints.json                 # Managed upstream / target endpoints
│   └── runs/                          # Replay execution reports
├── web/                               # React + TypeScript + Vite Studio UI
├── internal/
│   ├── cassette/                      # Cassette v1 schema, validator, proxy recorder & replayer
│   ├── directive/                     # Protocol detection & multi-channel directive parsing
│   ├── fault/                         # Pre-stream HTTP faults & SSE frame mutations
│   ├── protocol/                      # Sync/stream/error builders across LLM protocols
│   ├── server/                        # HTTP router, /v1/* replay & /__mock/* control/proxy endpoints
│   ├── spec/                          # Zero-dependency OpenAPI parser & curl script generator
│   ├── sse/                           # SSE frame model, EOL/slicing renderer & stream trace analyzer
│   └── studio/                        # Headless Studio REST API, File/MySQL repos, coverage matrix, runners
└── openapi_contract_test.go           # Contract parity gate
```

## API Overview

### 1. Studio Headless API (`/api/v1/*`)

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/openapi.json` | Studio OpenAPI 3.0 specification |
| `GET /api/v1/meta` | Facet counts (provider, protocol, category, status, thinking 4-dim, suites) |
| `GET /api/v1/scenarios` | Search & filter scenarios (`include_payload` optional) |
| `GET /api/v1/scenario-groups` | Two-level logical scenario groups (`G001`–`G137`) |
| `GET /api/v1/coverage-matrix` | 11-dim coverage matrix + 6 converged L1/L2/L3 orthogonal coupling views |
| `POST /api/v1/scenarios` | Create a scenario directly in the SSOT store |
| `GET / PUT / DELETE /api/v1/scenarios/{id}` | Inspect (with generated cURL), edit metadata/notes/tags, or delete |
| `GET / POST /api/v1/suites`, `DELETE /api/v1/suites/{id}` | Manage test suites |
| `POST /api/v1/record/parse-curl` | Parse raw cURL into a structured request (auth headers scrubbed) |
| `POST /api/v1/record/execute` | Execute a live upstream call and persist directly to the SSOT cassette |
| `POST /api/v1/replay/runs`, `GET /api/v1/replay/runs[/{id}]` | Run batch regression tests and fetch reports |
| `POST /api/v1/replay/mount`, `POST /api/v1/replay/unmount` | Mount/unmount a suite onto the `/v1/*` replay surface |
| `GET / POST /api/v1/endpoints`, `GET / PUT / DELETE /api/v1/endpoints/{id}` | Manage upstream inference & target gateway endpoints |
| `POST /api/v1/endpoints/{id}/ping` | Probe endpoint connectivity and latency |

### 2. Mock Replay & Proxy Control (`/__mock/*`, `/v1/*`)

- **Protocol replay endpoints**: `POST /v1/chat/completions`, `POST /v1/responses`, `POST /v1/messages`, `POST /v1/completions`, `POST /v1/messages/count_tokens`, `GET /v1/models`, `GET /v1/models/{model}`.
- **Runtime replay control**: `GET /__mock/replay/cassettes`, `POST /__mock/replay/load`, `POST /__mock/replay/reset`.
- **One-shot fault trigger & request audit**: `POST /__mock/scenarios` (queues a fault directive for the next standard request without modifying client prompts or headers), `GET / DELETE /__mock/requests` (inspect/clear inbound requests sent by a gateway under test).
- **Transparent proxy recording**: `GET /__mock/record/status`, `PUT /__mock/record/config`, `POST /__mock/record/start`, `POST /__mock/record/stop`, `POST /__mock/record/proxy/*`.

## Current Coverage Snapshot

| Layer | Cross-Feature View | Covered / Space | Ratio |
|---|---|---:|---:|
| `L1` | Multimodal × Stream | `10 / 10` | `100.0%` |
| `L2` | Provider × Stream | `4 / 4` | `100.0%` |
| `L3` | Stream × Structured Format | `6 / 6` | `100.0%` |
| `L1` | Thinking × Structured Format | `7 / 9` | `77.8%` |
| `L1` | Thinking × Tool Choice | `9 / 15` | `60.0%` |
| `L1` | Multimodal × Effort | `9 / 15` | `60.0%` |

*Top-level card denominators exclude negative probe values (`*invalid*`) and the streaming-only `synthetic` fault suite; equivalent aliases (`ctk:*`, `any → required`, effort gradient `→ on`) are normalized semantically. The matrix table below always exposes all 11 raw dimensions and all 774 scenarios.*

## Common Examples

### Zero-Header Replay (Mount a Suite)

```bash
curl -sS -X POST http://127.0.0.1:18080/api/v1/replay/mount \
  -H 'Content-Type: application/json' \
  -d '{"suite":"volcengine-ark"}'
```

### Stateless Single-Case Replay

```bash
curl -sS -i -N -X POST http://127.0.0.1:18080/v1/responses \
  -H 'Content-Type: application/json' \
  -H 'X-Mock-Replay-Cassette: sglang-worker/responses/s6_multimodal' \
  -H 'X-Mock-Replay-Case: S6-02b_image_url_stream' \
  -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"input":"replay"}'
```

### Headless Batch Replay Self-Check

```bash
curl -sS -X POST http://127.0.0.1:18080/api/v1/replay/runs \
  -H 'Content-Type: application/json' \
  -d '{"suite":"volcengine-ark","interval_ms":0}'
```

### Transparent Proxy Session Recording

```bash
curl -sS -X POST http://127.0.0.1:18080/__mock/record/start \
  -H 'Content-Type: application/json' \
  -d '{"cassette":"my-suite/demo","profile":"default","overwrite":true}'

# Send requests through http://127.0.0.1:18080/__mock/record/proxy/v1/* ...

curl -sS -X POST http://127.0.0.1:18080/__mock/record/stop
```

## Storage Backends

- **File mode (default)**: `-storage=file -data-dir=data/studio -cassettes-dir=replay/cassettes`. Scenarios are loaded and persisted directly in `replay/cassettes/` with zero duplication.
- **MySQL mode**: `-storage=mysql -mysql-driver=mysql -mysql-dsn="$MOCK_LLM_MYSQL_DSN"`. Schema is provided at `internal/studio/mysql_schema.sql`.

## Testing an LLM Gateway

Use `mock-llm` as the deterministic upstream backend behind any LLM gateway to verify passthrough integrity, error propagation, streaming fault resilience, and cross-protocol conversion.

### Standard Configuration Items

Start `mock-llm` in the background:

```bash
go run ./cmd/mock-llm -addr 127.0.0.1:18080 -storage file -data-dir data/studio -cassettes-dir replay/cassettes
```

Point your gateway's upstream configuration to `http://127.0.0.1:18080` using the following standard parameters:

| Parameter | Value / Example | Notes |
|---|---|---|
| **Upstream Base URL** | `http://127.0.0.1:18080` | Standard HTTP endpoint exposed by `mock-llm` |
| **Chat Completions Path** | `/v1/chat/completions` | OpenAI Chat protocol |
| **Responses Path** | `/v1/responses` | OpenAI Responses protocol |
| **Messages Path** | `/v1/messages` | Anthropic Messages protocol |
| **Upstream API Key** | Any non-empty placeholder | `mock-llm` does not enforce auth unless a negative 401 case is replayed |
| **Gateway Base URL** | `http://127.0.0.1:<gateway-port>` | Passed as `api_base_url` (or `target_endpoint_id`) when launching replay runs |
| **Gateway API Key** | Your gateway's test token | Passed as `api_key` in the replay request |
| **Path Rewrite Mode** | `recorded` or `standard_v1` | `recorded` keeps each cassette's original path; `standard_v1` normalizes to `/v1/*` |
| **Coordinate Mock Server** | `use_mock_server: true` | Automatically routes replay assertions through `mock-llm` |

### Standard Verification Workflow

1. **Passthrough & Regression Test (with Declarative Assertions)**

   Run a full suite against your gateway and evaluate every scenario's persisted assertions (`status_eq`, `wire_format_eq`, `json_path_*`, `sse_*`, `text_contains`):

   ```bash
   curl -sS -X POST http://127.0.0.1:18080/api/v1/replay/runs \
     -H 'Content-Type: application/json' \
     -d '{
       "suite": "volcengine-ark",
       "api_base_url": "http://127.0.0.1:<gateway-port>",
       "api_key": "<gateway-test-token>",
       "use_mock_server": true,
       "path_mode": "standard_v1",
       "interval_ms": 0
     }'
   ```

2. **Streaming Wire-Fault Resilience Test**

   Replay the synthetic SSE fault suite (`suite: "synthetic-sse-faults"`) to verify how your gateway handles TCP RST, half-packet slicing, byte-by-byte streaming, CRLF/bare-CR, missing terminators, corrupt JSON chunks, missing usage frames, and mid-stream errors.

3. **Cross-Protocol Conversion Matrix (`3 × 3`)**

   Test every supported `(inbound → upstream)` pair across `chat`, `responses`, and `message` for at least 6 core capabilities (`sync`, `stream`, `thinking`, `tool_call`, `multimodal`, `error_400`):

   - Clear inbound audit buffer: `DELETE http://127.0.0.1:18080/__mock/requests`
   - Send the inbound protocol request to your gateway
   - Verify the **upstream leg** via `GET http://127.0.0.1:18080/__mock/requests` (target path & converted request schema)
   - Verify the **client leg** against the inbound protocol contract (HTTP status, SSE event names, required `reasoning`/`thinking` & `tool_calls`/`tool_use`/`function_call` blocks, and `usage`)

4. **One-Shot Fault Trigger (No Prompt/Header Changes)**

   When a client cannot attach custom headers or `[mock:...]` tags, queue a one-shot directive before sending a standard request:

   ```bash
   curl -sS -X POST http://127.0.0.1:18080/__mock/scenarios \
     -H 'Content-Type: application/json' \
     -d '{"scenario":"sse_tcp_reset","after_chunks":2}'
   ```

## Contributing Scenarios

Two workflows are supported out of the box — both reuse the same credential-scrubbing and SSOT persistence pipeline (`replay/cassettes/`).

### Option A: Local Self-Service (WebUI / API)

Use this when you want to import a `curl`, inspect frames visually, and replay immediately on your own machine:

1. Start the server:
   ```bash
   go run ./cmd/mock-llm -addr 127.0.0.1:18080 -storage file -data-dir data/studio -cassettes-dir replay/cassettes
   ```
2. Open `http://127.0.0.1:18080/record`, paste your `curl`, parse, and execute (or call `POST /api/v1/record/parse-curl` → `POST /api/v1/record/execute`).
3. Replay locally via `http://127.0.0.1:18080/replay` (or `POST /api/v1/replay/mount` / `POST /api/v1/replay/runs`).

### Option B: One-Command CLI → Commit & Push to Community

Use this to record a `curl` straight into the canonical Git-tracked cassette file under `replay/cassettes/` without starting the web server:

```bash
go run ./cmd/mock-llm record-curl \
  --suite my-provider \
  --category s1_basic \
  --case-id S1-01_my_case \
  --name "Single-turn basic chat" \
  --curl "curl -X POST https://api.example.com/v1/chat/completions \
    -H 'Authorization: Bearer \$API_KEY' \
    -H 'Content-Type: application/json' \
    -d '{\"model\":\"my-model\",\"messages\":[{\"role\":\"user\",\"content\":\"hello\"}]}'"
```

You can also read from a file (`--curl-file req.sh`) or stdin (`--curl-file -`), and preview the sanitized request without hitting upstream using `--dry-run`.

After recording, the CLI prints the exact file written and the next command:

```bash
git add replay/cassettes/my-provider/chat_completions/s1_basic.json
git commit -m "feat(cassettes): add my-provider S1-01_my_case"
git push
```

Before opening a PR, run `go test -race ./...` and verify no real API keys, account IDs, or internal hostnames exist in the diff.

## Security & Open-Source Hygiene

- Never commit `record/upstream.local.json`, `.env`, API keys, account IDs, or private network addresses.
- All recording flows automatically scrub auth headers (`Authorization`, `x-api-key`, etc.) before writing cassettes to disk.
- `/data/` is gitignored; only sanitized cassettes under `replay/cassettes/` are intended for version control.

## Verification

```bash
# Backend race tests & binary build
go test -race ./...
go build -o bin/mock-llm ./cmd/mock-llm

# Frontend typecheck, unit tests & production build
cd web && npx tsc -b && npx vitest run && npx vite build
```
