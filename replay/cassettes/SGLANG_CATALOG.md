# SGLang / `sgl-router` Real Wire Recordings Catalog

Captured from private-deployed **`DeepSeek-V4-Flash-Vision-Exp`** (weight `DeepSeek-V4.1-Flash-1017`, `max_model_len: 272000`) on `2026-12-21`, run ID `full-20261221` (442 protocol & auxiliary request/response pairs, 0 transport errors, 0 SSE byte mismatches).

## 1. Categorized Layout (44 Cassettes, 442 Raw Pairs)

- **`sglang-router/`** — Official Rust `sgl-router` (`http://127.0.0.1:30000`, 22 cassettes, 221 interactions)
- **`sglang-worker/`** — Direct Python SGLang Worker (`http://127.0.0.1:30001`, `Server: uvicorn`, 22 cassettes, 221 interactions)

Each target is organized orthogonally by **protocol × scenario group**:

| Subdirectory | Cassette File | Cases | Scope |
| --- | --- | ---: | --- |
| `chat_completions/` | `s1_basic.json` | 6 | Sync/stream baseline, usage, UTF-8/emoji, `system` & `developer` role |
| `chat_completions/` | `s2_thinking.json` | 13 | Default thinking, `reasoning_effort`, `chat_template_kwargs`, reasoning history |
| `chat_completions/` | `s3_tools.json` | 13 | Single/empty/mixed/parallel tools, 2-turn tool result, `tool_choice`, nested args |
| `chat_completions/` | `s4_limits_structured.json` | 11 | Thinking/content truncation, `stop`, `json_object`/`json_schema`, `seed`/`logprobs`/`n` |
| `chat_completions/` | `s5_cache.json` | 7 | Prefix cache cold vs warm (sync & stream), 3-turn incremental context |
| `chat_completions/` | `s6_multimodal.json` | 7 | Base64 image (`200`, `image_tokens: 184`), multi-image (`200`), remote URL rejected by private cluster SSRF/no-egress (`400`, URL domain anonymized) |
| `chat_completions/` | `s7_errors_edge.json` | 18 | Context overflow, bad model/params, empty messages, malformed JSON, `405`, wrong CT, auth |
| `responses/` | `s1_basic.json` – `s7_errors_edge.json` | 72 | Full OpenAI Responses (`/v1/responses`) matrix across `S1`–`S7` |
| `anthropic_messages/` | `s1_basic.json` – `s7_errors_edge.json` | 69 | Full Anthropic Messages (`/v1/messages`) matrix across `S1`–`S7` |
| `auxiliary/` | `s8_auxiliary.json` | 5 | `GET /v1/models`, `GET /v1/models/{id}`, `POST /v1/completions` (sync/stream), `POST /v1/messages/count_tokens` |

Every interaction preserves both the **exact recorded request** (`request.headers`, `request.body_json` or `request.raw_body`) and the **exact recorded upstream response** (`status`, `content_type`, `headers` including `Server`/`Allow`/`X-Router-Error-Code`, `json_body` / `sse_frames` / `EMPTY`).

## 2. Three Ways to Replay in `mock-llm`

### Mode A — Zero-Header Gateway Emulation (Recommended for Testing Any Gateway)
Load an entire target suite (`sglang-router` or `sglang-worker`). `mock-llm` automatically enables `match_mode: "request"` and matches incoming `(method, path, canonical JSON body, headers)` with **zero custom headers required from the gateway under test**:

```bash
# Emulate Rust sgl-router (221 cases across all 3 protocols + auxiliary)
curl -sS -X POST http://127.0.0.1:18080/__mock/replay/load \
  -H 'Content-Type: application/json' \
  -d '{"cassette":"sglang-router"}'

# Or emulate Direct Python SGLang Worker (221 cases)
curl -sS -X POST http://127.0.0.1:18080/__mock/replay/load \
  -H 'Content-Type: application/json' \
  -d '{"cassette":"sglang-worker"}'

# Or start mock-llm pre-loaded directly from CLI
./bin/mock-llm -addr 127.0.0.1:18080 -cassette sglang-router
```

### Mode B — Stateless Per-Case Replay via Headers
Address any specific recorded case without changing server state:

```bash
curl -sS -i -N -X POST http://127.0.0.1:18080/v1/responses \
  -H 'Content-Type: application/json' \
  -H 'X-Mock-Replay-Cassette: sglang-worker/responses/s6_multimodal' \
  -H 'X-Mock-Replay-Case: S6-02b_image_url_stream' \
  -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"input":"replay"}'
```

### Mode C — Composing SSE Chunk Slicing on Real SGLang Streams
Any replayed SSE interaction still flows through `mock-llm`'s SSE fault & slicing pipeline:

```bash
curl -sS -i -N --raw -X POST http://127.0.0.1:18080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -H 'X-Mock-Replay-Cassette: sglang-router/chat_completions/s3_tools' \
  -H 'X-Mock-Replay-Case: S3-04b_parallel_tools_stream' \
  -H 'X-Mock-Scenario: sse_half_packet' \
  -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"replay"}]}'
```

## 3. Verified Behavioral Differences: Rust `sgl-router` vs Direct Python Worker

| Protocol | Case ID | Rust `sgl-router` | Direct Python Worker (`uvicorn`) |
| --- | --- | --- | --- |
| `responses` | `S6-04b_tool_output_image` | `400` JSON (`x-router-error-code: bad_request`) | `200` JSON |
| `responses` | `S6-02b_image_url_stream` | `400` JSON (pre-stream; private cluster SSRF/no-egress) | `200` SSE (`response.created` → `response.failed`) |
| `responses` | `S7-01b_context_overflow_stream` | `400` JSON (pre-stream) | `200` SSE (mid-stream error) |
| `responses` | `S7-02a/b_nonexistent_model_*` | `200` (forwards despite unknown model) | `404` JSON |
| `anthropic_messages` | `S6-02b_image_url_stream` | `400` JSON (pre-stream; private cluster SSRF/no-egress) | `200` SSE (mid-stream error) |
| All 3 protocols | `S7-05d_wrong_content_type` | `200` (accepts `text/plain` JSON) | `400` JSON |
| All 3 protocols | `S7-05c_wrong_method_get` | `405` empty body (`Allow: POST`) | `405` JSON (`Allow: POST`, `Server: uvicorn`) |
| `auxiliary` | `S8-01b_get_model` | `404` empty body | `200` JSON (`max_model_len: 272000`) |

> **Notes on `S4-04` and `S6-02`**:
> - All 18 strict `json_schema` cases (`S4-04*`) across Router & Worker × 3 protocols use complete `required: ["ok", "reason", "confidence"]` with `additionalProperties: false` and return authentic `200` JSON/SSE.
> - On `S6-02*`, live probes confirmed the private GPU cluster has **no public internet egress** (`ConnectionError` after 6s on public PNGs) and SGLang's **SSRF guard rejects intranet private IPs** (`ValueError` on intranet fixture hosts / `127.0.0.1`), while the exact same 96B PNG passes as Base64 (`S6-01*`, `200`). Thus `S6-02*` faithfully captures this private cluster's real remote-URL rejection behavior (with the internal fixture domain anonymized to `example.com`).
