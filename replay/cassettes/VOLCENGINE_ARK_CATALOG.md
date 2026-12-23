# Volcengine Ark (`ark.cn-beijing.volces.com`) Real Wire Recordings Catalog

Captured directly from **Volcengine Ark** (`https://ark.cn-beijing.volces.com`) using **`doubao-seed-2-0-mini-260428`** and **`bot-20250101000000-demo0`** on `2026-12-21` (**227** raw protocol & auxiliary request/response pairs across **22** categorized cassettes, 0 transport errors, 0 secret or account-ID leaks).

## 1. Categorized Layout (22 Cassettes, 227 Raw Pairs)

Organized orthogonally under `replay/cassettes/volcengine-ark/` by **protocol × scenario group**:

| Subdirectory | Cassette File(s) | Cases | Upstream Path & Scope |
| --- | --- | ---: | --- |
| `chat_completions/` | `s1_basic.json` – `s7_errors_edge.json` | 76 | `POST /api/v3/chat/completions` — full S1–S7 matrix: sync/stream, usage, UTF-8/emoji, `developer` role, `thinking` toggle & `reasoning_effort` (`none`/`minimal`/`low`/`medium`/`high`/`xhigh`), reasoning history, single/empty/mixed/parallel/nested/2-turn tools, full `tool_choice`, sync & stream truncation, `stop`, `json_object`/`json_schema` (with & without thinking), `logprobs` 400 rejection, cache cold/warm + 3-turn incremental, base64 + remote URL (`200`) + multi-image + tool-result image (`200`) + 404 URL (`400`), overflow / malformed JSON / orphan tool / `GET` `404` / `text/plain` `400` / `401` auth |
| `responses/` | `s1_basic.json` – `s7_errors_edge.json` | 75 | `POST/GET /api/v3/responses` — full S1–S7 matrix: sync/stream (with Ark's trailing `data: [DONE]`), `instructions` + string/array input, `thinking` toggle & efforts, reasoning item history round-trip, single/empty/mixed/parallel/nested/2-turn tools, full `tool_choice`, truncation, `stop` (`200`), `json_object`/`json_schema`, `store=false`, `store=true` → `previous_response_id` → `GET /api/v3/responses/{id}`, `caching.type=enabled` (`403`), cache cold/warm + 3-turn incremental, base64 + remote URL + multi-image + tool-output image (`200`) + 404 URL (`400`), error & auth edges |
| `anthropic_messages/` | `s1_basic.json` – `s7_errors_edge.json` | 69 | `POST /api/compatible/v1/messages` — full S1–S7 matrix: sync/stream, string & array `system` blocks, `thinking` (`disabled`/`enabled`/`adaptive`) + `output_config.effort` + UUID `signature`, missing `signature` silent drop (`200`), single/empty/mixed/parallel/nested/2-turn tools, full `tool_choice`, sync & stream truncation, `stop_sequences`, `output_config.format=json_schema` (`200`), `top_k/metadata`, `cache_control` cold/warm + 3-turn incremental, base64 + remote URL + multi-image + tool-result image (`200`) + 404 URL (`400`), missing `max_tokens` (`200`), dual auth (`Bearer` & `x-api-key` both `200`), Volcengine-style error envelope (`400`/`401`/`404`) |
| `auxiliary/` | `s8_auxiliary.json` | 7 | `GET /api/v3/models` (55 models), `GET /api/v3/models/{id}` (`404` empty), `POST /api/compatible/v1/messages/count_tokens`, `POST /api/v3/tokenization`, `POST /api/v3/bots/chat/completions` (sync + `CRLF` no-space `data:{...}` stream with `bot_usage` & `references`), `POST /api/v3/responses` built-in `web_search` stream (`response.web_search_call.*` + `tool_usage.web_search`) |

Every interaction preserves both the **exact sanitized request** (`request.headers`, `request.body_json` / `request.raw_body`) and the **exact upstream response** (`status`, `content_type`, `eol`, `headers` including `X-Error-Code`, `json_body` / `sse_frames` / `EMPTY`).

## 2. Three Ways to Replay in `mock-llm`

### Mode A — Zero-Header Gateway Emulation (Recommended)
Load the entire `volcengine-ark` suite (`match_mode: "request"` is enabled automatically). Any gateway configured with Volcengine Ark paths (`/api/v3/...`, `/api/compatible/v1/messages`) can talk to `mock-llm` with **zero custom headers**:

```bash
curl -sS -X POST http://127.0.0.1:18080/__mock/replay/load \
  -H 'Content-Type: application/json' \
  -d '{"cassette":"volcengine-ark"}'

# Or launch pre-loaded:
./bin/mock-llm -addr 127.0.0.1:18080 -cassette volcengine-ark
```

### Mode B — Stateless Per-Case Replay via Headers
```bash
curl -sS -i -N --raw -X POST http://127.0.0.1:18080/api/v3/bots/chat/completions \
  -H 'Content-Type: application/json' \
  -H 'X-Mock-Replay-Cassette: volcengine-ark/auxiliary/s8_auxiliary' \
  -H 'X-Mock-Replay-Case: S8-05b_bot_stream' \
  -d '{"model":"bot-20250101000000-demo0","stream":true,"messages":[{"role":"user","content":"replay"}]}'
```

### Mode C — Composing SSE Chunk Slicing on Real Volcengine Streams
```bash
curl -sS -i -N --raw -X POST http://127.0.0.1:18080/api/v3/responses \
  -H 'Content-Type: application/json' \
  -H 'X-Mock-Replay-Cassette: volcengine-ark/auxiliary/s8_auxiliary' \
  -H 'X-Mock-Replay-Case: S8-06_responses_web_search_stream' \
  -H 'X-Mock-Scenario: sse_half_packet' \
  -d '{"model":"doubao-seed-2-0-mini-260428","stream":true,"input":"replay"}'
```

## 3. Verified Volcengine Ark Wire Quirks Captured Here

| Protocol / Endpoint | Case ID | Observed Live Wire Behavior |
| --- | --- | --- |
| Bots SSE (`/api/v3/bots/chat/completions`) | `S8-05b_bot_stream` | Uses **`CRLF` (`\r\n`)** line endings and **no space after `data:`** (`data:{...}`, `data:[DONE]`), plus `bot_usage` + `references` with no top-level `usage` |
| Responses SSE (`/api/v3/responses`) | `S1-02_basic_stream` | Appends trailing `data: [DONE]` after `event: response.completed` (unlike official OpenAI Responses) |
| Responses `web_search` | `S8-06_responses_web_search_stream` | Emits `response.web_search_call.{in_progress,searching,completed}`, `response.output_text.annotation.added`, and `usage.tool_usage.web_search=1` |
| Responses `caching` | `S4-05c_r1_caching_enabled` | Returns `403 AccessDenied.CacheService` when account has not activated caching for the model |
| Anthropic Errors (`/api/compatible/v1/messages`) | `S7-01` / `S7-03` / `S7-06a` | Returns **Volcengine/OpenAI error envelope** `{"error":{"code":...,"message":"... Request id: ...","param":...,"type":...}}` instead of Anthropic `{"type":"error",...}` |
| Anthropic `max_tokens` & Auth | `S7-02`, `S7-06c` | Missing `max_tokens` succeeds with `200`; accepts **both** `Authorization: Bearer` and `x-api-key` |
| Anthropic `thinking.signature` | `S2-04a` vs `S2-04b` | Emits UUID `signature`; omitting `signature` in history returns `200` and silently drops the unsigned thinking block |
| Wrong HTTP Method (`GET`) | `S7-04b_wrong_method_get` | Returns `404` (`PathNotFound` / `InvalidAction`) rather than `405` across Chat, Responses, and Anthropic |
