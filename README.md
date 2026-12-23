# Mock LLM Studio

Zero-dependency Go server with an embedded React/TypeScript console for **recording, governing, and deterministically replaying multi-protocol LLM traffic** across **OpenAI Chat Completions**, **OpenAI Responses**, **Anthropic Messages**, and **Google Gemini GenerateContent**.

Every UI action is backed by a headless REST API (`/api/v1/*`, `/api/v1/openapi.json`) so both humans and AI agents can record, organize, inspect coverage, and run regression suites programmatically.

## Highlights

- **Single Source of Truth (`replay/cassettes/`)**: All **1,990+ scenarios** (**160+ logical groups**) across **10 suites** — including real upstream recordings (Volcengine Ark, SGLang Router/Worker, Alibaba DashScope, Tencent TokenHub, Zhipu GLM, Moonshot Kimi, MiniMax, Google Gemini) and 17 synthetic SSE wire-fault cases — live in one canonical JSON store under `replay/cassettes/` with governance metadata and declarative assertions embedded on each interaction (`mock-llm.cassette.v1`). No duplicate scenario mirror is written to disk.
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
        CS["replay/cassettes/ (SSOT)\n- volcengine-ark / dashscope-bailian / tencent-tokenhub\n- zhipu-glm / moonshot-kimi / minimax-official / google-gemini\n- sglang-router / sglang-worker / synthetic-sse-faults"]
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
│   ├── cassettes/                     # [SSOT] Canonical credential-scrubbed cassettes (1,990+ scenarios)
│   │   ├── volcengine-ark/            # Real recordings (Volcengine Ark: Chat / Responses / Messages / Auxiliary)
│   │   ├── dashscope-bailian/         # Real recordings (Alibaba DashScope: Chat / Responses / Messages / Auxiliary)
│   │   ├── tencent-tokenhub/          # Real recordings (Tencent Cloud TokenHub: Chat / Responses / Messages)
│   │   ├── zhipu-glm/                 # Real recordings (Zhipu GLM Official: Chat / Responses / Messages / Auxiliary)
│   │   ├── moonshot-kimi/             # Real recordings (Moonshot Kimi Official: Chat / Responses / Messages / Auxiliary)
│   │   ├── minimax-official/          # Real recordings (MiniMax Official: Chat / Responses / Messages / Auxiliary)
│   │   ├── google-gemini/             # Real recordings (Google Gemini GenerateContent)
│   │   ├── sglang-router/             # Real recordings (private sgl-router)
│   │   ├── sglang-worker/             # Real recordings (private Python SGLang worker)
│   │   └── synthetic-sse-faults/      # 17 wire-level SSE fault scenarios (TCP RST, slicing, EOL, etc.)
│   ├── openapi.yaml                   # AI-facing OpenAPI spec for replay & SSE fault directives
│   └── cases.sh                       # Generated curl CLI runner
├── scripts/
│   └── record_suite.py                # Zero-dependency Python CLI for full S1–S8 suite recording & verification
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
| `L2` | Provider × Stream | `16 / 16` | `100.0%` |
| `L3` | Stream × Structured Format | `6 / 6` | `100.0%` |
| `L1` | Multimodal × Effort | `12 / 15` | `80.0%` |
| `L1` | Thinking × Structured Format | `7 / 9` | `77.8%` |
| `L1` | Thinking × Tool Choice | `9 / 15` | `60.0%` |

*Top-level card denominators exclude negative probe values (`*invalid*`) and the streaming-only `synthetic` fault suite; equivalent aliases (`ctk:*`, `any → required`, effort gradient `→ on`) are normalized semantically. The matrix table below always exposes all 11 raw dimensions and all 1,990+ scenarios.*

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

Three workflows are supported out of the box — all reuse the same credential-scrubbing and SSOT persistence pipeline (`replay/cassettes/`).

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

### Option C: Full-Suite `S1–S8` Batch Recorder (`scripts/record_suite.py`)

When onboarding a new public LLM provider or re-recording an entire `S1–S8` multi-protocol matrix (`chat` + `responses` + `message`, ~241 scenarios covering basic chat, deep thinking & effort gradients, tools & thinking×tool coupling, truncation/structured output, prefix cache, multimodal vision, error/edge negative probes, and auxiliary endpoints), use the zero-dependency Python 3 CLI [`scripts/record_suite.py`](scripts/record_suite.py).

It drives a running Studio server (`POST /api/v1/record/execute`) through a 4-stage pipeline:
1. **Record**: Concurrently records all selected protocols directly into SSOT `replay/cassettes/<suite>/` (with retry/backoff on `429/5xx`, 64×64 PNG vision fixtures, and multi-turn state chaining).
2. **Enrich & Audit**: Auto-generates and persists closed-set declarative `assertions` and 4xx/anomaly `note`s (`PUT /api/v1/scenarios/{id}`), then audits them locally against the disk cassettes.
3. **Replay Self-Check**: Executes `POST /api/v1/replay/runs` (`interval_ms=0`) to confirm `passed == total` and `failed == 0`.
4. **Zero-Leak Scan & Coverage**: Scans `replay/cassettes/<suite>/` and `data/studio/` for the active API key, unredacted Bearer/`sk-*` tokens, and private/loopback IPs, then prints the updated coverage matrix.

```bash
# 1. Start Mock LLM Studio (default port :18080; override via --studio or $MOCK_LLM_STUDIO)
go run ./cmd/mock-llm -addr 127.0.0.1:18080 -storage file -data-dir data/studio -cassettes-dir replay/cassettes

# 2. List built-in provider presets & preview a recording plan without hitting upstream
python3 scripts/record_suite.py --list-presets
python3 scripts/record_suite.py --preset deepseek --dry-run

# 3. Record a full suite using a built-in preset (API key is read strictly from env, never written to disk)
DEEPSEEK_API_KEY=sk-xxx python3 scripts/record_suite.py --preset deepseek

# 4. Record a custom provider, subset of protocols/categories, or always-thinking model
MY_API_KEY=sk-xxx python3 scripts/record_suite.py \
  --suite my-provider \
  --provider my-provider \
  --base-url https://api.example.com \
  --model my-flash-model \
  --api-key-env MY_API_KEY \
  --protocols chat,responses,message \
  --categories s1_basic,s2_thinking,s3_tools \
  --always-thinking \
  --skip-completions

# 5. Re-run assertion generation, replay self-check, and leak scan on an existing suite
python3 scripts/record_suite.py --preset minimax --verify-only
```

**Built-in presets** (`--preset`): `deepseek`, `minimax`, `zhipu`, `kimi`, `dashscope`, `tokenhub`, `volcengine`, `openai`, `anthropic`.

> **Tip (Private VPC / Air-Gapped Clusters)**: For internal deployments unreachable from your local workstation (such as private SGLang clusters), run the recording inside the VPC (or expose a temporary SSH tunnel / proxy) and pass `--allow-empty-key` if the cluster does not require auth headers.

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

## License

This project is licensed under the [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE) (`LicenseRef-MITNC-1.0`). It is a source-available license granting MIT-style permissions to everyone except Anthropic, PBC and its affiliates, automated crawlers, products, and research pipelines (not OSI-approved open source due to the entity exclusion).
