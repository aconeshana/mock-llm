#!/usr/bin/env bash
# Code generated from record/openapi.yaml by cmd/gen-debug. DO NOT EDIT.
# Run `make gen` after modifying OpenAPI specs.
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:18080}"

usage() {
  cat <<'EOF'
Usage: ./record/cases.sh <command> [args...]

Commands:
  list                     列出所有从 record/openapi.yaml 生成的用例
  show <case_id>           打印可直接复制的 curl 命令
  run  <case_id>           使用 curl -sS -i -N 执行用例
  raw  <case_id>           使用 curl -sS -i -N --raw 查看原始 HTTP chunked 边界
  trace                    查看最近一次请求的 /__mock/requests?last=1
EOF
}

list_cases() {
  printf '%-34s %-8s %-38s %s\n' 'CASE_ID' 'METHOD' 'ENDPOINT' 'SUMMARY'
  printf '%-34s %-8s %-38s %s\n' '-------' '------' '--------' '-------'
  printf '%-34s %-8s %-38s %s\n' 'record_status_check' 'GET' '/__mock/record/status' '控制：查询录制器状态与本地上游 Profile 配置（密钥已脱敏）'
  printf '%-34s %-8s %-38s %s\n' 'record_anthropic_sse_thinking_turn' 'POST' '/__mock/record/proxy/v1/messages' '录制 P3 (Anthropic SSE)：主循环流式思考 + 文本回复（如 Claude / DeepSeek）'
  printf '%-34s %-8s %-38s %s\n' 'record_anthropic_sse_max_tokens' 'POST' '/__mock/record/proxy/v1/messages' '录制 P3 (Anthropic SSE)：达到 max_tokens 截断触发 stop_reason=max_tokens（用于复现 P0-1）'
  printf '%-34s %-8s %-38s %s\n' 'record_anthropic_sse_tool_use' 'POST' '/__mock/record/proxy/v1/messages' '录制 P3 (Anthropic SSE)：Agent 工具调用流式 input_json_delta（用于复现 P0-2 / P2-3）'
  printf '%-34s %-8s %-38s %s\n' 'record_anthropic_sse_stop_evaluator' 'POST' '/__mock/record/proxy/v1/messages' '录制 P3 (Anthropic SSE)：/goal StopConditionEvaluator 结构化 JSON Schema 判定（用于复现 P0-2 / P0-6 / P1-2 / P2-1）'
  printf '%-34s %-8s %-38s %s\n' 'record_anthropic_json_sync' 'POST' '/__mock/record/proxy/v1/messages' '录制 P3 (Anthropic JSON)：非流式同步 Messages JSON 响应（PromptHook / SideQuery）'
  printf '%-34s %-8s %-38s %s\n' 'record_openai_chat_sse' 'POST' '/__mock/record/proxy/v1/chat/completions' '录制 P1 (OpenAI Chat SSE)：Chat Completions 流式 chunk 序列'
  printf '%-34s %-8s %-38s %s\n' 'record_openai_chat_json' 'POST' '/__mock/record/proxy/v1/chat/completions' '录制 P1 (OpenAI Chat JSON)：Chat Completions 同步 JSON 响应'
  printf '%-34s %-8s %-38s %s\n' 'record_openai_responses_sse' 'POST' '/__mock/record/proxy/v1/responses' '录制 P2 (OpenAI Responses SSE)：Responses API 流式事件序列'
  printf '%-34s %-8s %-38s %s\n' 'record_gemini_sync_json' 'POST' '/__mock/record/proxy/v1beta/models/gemini-2.5-pro:generateContent' '录制 P4 (Google Gemini JSON)：GenerateContent 同步 JSON 响应'
  printf '%-34s %-8s %-38s %s\n' 'record_gemini_stream_sse' 'POST' '/__mock/record/proxy/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse' '录制 P4 (Google Gemini SSE)：StreamGenerateContent 流式 SSE 响应'
}

run_case() {
  local mode="$1"
  local id="$2"
  local flags=(-sS -i -N)
  if [[ "$mode" == "raw" ]]; then flags+=(--raw); fi
  case "$id" in
    record_status_check)
      if [[ "$mode" == "show" ]]; then
        echo '# 控制：查询录制器状态与本地上游 Profile 配置（密钥已脱敏）'
        echo 'curl -sS -i -N -X GET "${BASE_URL}/__mock/record/status"'
      else
        echo '==> [record_status_check] 控制：查询录制器状态与本地上游 Profile 配置（密钥已脱敏）' >&2
        curl "${flags[@]}" -X GET "${BASE_URL}/__mock/record/status"
        echo
      fi
      ;;
    record_anthropic_sse_thinking_turn)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P3 (Anthropic SSE)：主循环流式思考 + 文本回复（如 Claude / DeepSeek）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/anthropic_sse_thinking'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"Reply with a one-sentence confirmation that recording works."}]}'\'''
      else
        echo '==> [record_anthropic_sse_thinking_turn] 录制 P3 (Anthropic SSE)：主循环流式思考 + 文本回复（如 Claude / DeepSeek）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/anthropic_sse_thinking' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"Reply with a one-sentence confirmation that recording works."}]}'
        echo
      fi
      ;;
    record_anthropic_sse_max_tokens)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P3 (Anthropic SSE)：达到 max_tokens 截断触发 stop_reason=max_tokens（用于复现 P0-1）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/anthropic_sse_max_tokens'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"Write a detailed 300-word technical architecture overview."}]}'\'''
      else
        echo '==> [record_anthropic_sse_max_tokens] 录制 P3 (Anthropic SSE)：达到 max_tokens 截断触发 stop_reason=max_tokens（用于复现 P0-1）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/anthropic_sse_max_tokens' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"Write a detailed 300-word technical architecture overview."}]}'
        echo
      fi
      ;;
    record_anthropic_sse_tool_use)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P3 (Anthropic SSE)：Agent 工具调用流式 input_json_delta（用于复现 P0-2 / P2-3）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/anthropic_sse_tool_use'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":256,"stream":true,"tools":[{"name":"Bash","description":"Execute shell command","input_schema":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}}],"messages":[{"role":"user","content":"Use the Bash tool to run `echo RECORD_PROBE`."}]}'\'''
      else
        echo '==> [record_anthropic_sse_tool_use] 录制 P3 (Anthropic SSE)：Agent 工具调用流式 input_json_delta（用于复现 P0-2 / P2-3）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/anthropic_sse_tool_use' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":256,"stream":true,"tools":[{"name":"Bash","description":"Execute shell command","input_schema":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}}],"messages":[{"role":"user","content":"Use the Bash tool to run `echo RECORD_PROBE`."}]}'
        echo
      fi
      ;;
    record_anthropic_sse_stop_evaluator)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P3 (Anthropic SSE)：/goal StopConditionEvaluator 结构化 JSON Schema 判定（用于复现 P0-2 / P0-6 / P1-2 / P2-1）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/anthropic_sse_stop_evaluator'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":512,"stream":true,"thinking":{"type":"disabled"},"system":"You are evaluating a stop-condition hook in Claude Code. Return JSON with ok and reason.","output_config":{"format":{"type":"json_schema","schema":{"type":"object","properties":{"ok":{"type":"boolean"},"reason":{"type":"string"},"impossible":{"type":"boolean"}},"required":["ok","reason"],"additionalProperties":false}}},"messages":[{"role":"user","content":"Run tests"},{"role":"assistant","content":"I have not run the tests yet."},{"role":"user","content":"Based on the conversation transcript above, has the following stopping condition been satisfied? Answer based on transcript evidence only.\n\nCondition: All unit tests pass"}]}'\'''
      else
        echo '==> [record_anthropic_sse_stop_evaluator] 录制 P3 (Anthropic SSE)：/goal StopConditionEvaluator 结构化 JSON Schema 判定（用于复现 P0-2 / P0-6 / P1-2 / P2-1）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/anthropic_sse_stop_evaluator' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":512,"stream":true,"thinking":{"type":"disabled"},"system":"You are evaluating a stop-condition hook in Claude Code. Return JSON with ok and reason.","output_config":{"format":{"type":"json_schema","schema":{"type":"object","properties":{"ok":{"type":"boolean"},"reason":{"type":"string"},"impossible":{"type":"boolean"}},"required":["ok","reason"],"additionalProperties":false}}},"messages":[{"role":"user","content":"Run tests"},{"role":"assistant","content":"I have not run the tests yet."},{"role":"user","content":"Based on the conversation transcript above, has the following stopping condition been satisfied? Answer based on transcript evidence only.\n\nCondition: All unit tests pass"}]}'
        echo
      fi
      ;;
    record_anthropic_json_sync)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P3 (Anthropic JSON)：非流式同步 Messages JSON 响应（PromptHook / SideQuery）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/anthropic_json_sync'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":128,"stream":false,"thinking":{"type":"disabled"},"system":"You are evaluating a hook in Claude Code. Return {\"ok\": true, \"reason\": \"approved\"}.","messages":[{"role":"user","content":"Check whether echo is safe."}]}'\'''
      else
        echo '==> [record_anthropic_json_sync] 录制 P3 (Anthropic JSON)：非流式同步 Messages JSON 响应（PromptHook / SideQuery）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/messages" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/anthropic_json_sync' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","max_tokens":128,"stream":false,"thinking":{"type":"disabled"},"system":"You are evaluating a hook in Claude Code. Return {\"ok\": true, \"reason\": \"approved\"}.","messages":[{"role":"user","content":"Check whether echo is safe."}]}'
        echo
      fi
      ;;
    record_openai_chat_sse)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P1 (OpenAI Chat SSE)：Chat Completions 流式 chunk 序列'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/chat/completions" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/openai_chat_sse'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"Hello OpenAI Chat SSE recording"}]}'\'''
      else
        echo '==> [record_openai_chat_sse] 录制 P1 (OpenAI Chat SSE)：Chat Completions 流式 chunk 序列' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/chat/completions" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/openai_chat_sse' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"Hello OpenAI Chat SSE recording"}]}'
        echo
      fi
      ;;
    record_openai_chat_json)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P1 (OpenAI Chat JSON)：Chat Completions 同步 JSON 响应'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/chat/completions" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/openai_chat_json'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"gpt-4o","stream":false,"messages":[{"role":"user","content":"Hello OpenAI Chat JSON recording"}]}'\'''
      else
        echo '==> [record_openai_chat_json] 录制 P1 (OpenAI Chat JSON)：Chat Completions 同步 JSON 响应' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/chat/completions" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/openai_chat_json' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"gpt-4o","stream":false,"messages":[{"role":"user","content":"Hello OpenAI Chat JSON recording"}]}'
        echo
      fi
      ;;
    record_openai_responses_sse)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P2 (OpenAI Responses SSE)：Responses API 流式事件序列'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1/responses" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/openai_responses_sse'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"model":"gpt-5","stream":true,"input":"Hello OpenAI Responses SSE recording"}'\'''
      else
        echo '==> [record_openai_responses_sse] 录制 P2 (OpenAI Responses SSE)：Responses API 流式事件序列' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1/responses" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/openai_responses_sse' -H 'X-Mock-Record-Overwrite: true' -d '{"model":"gpt-5","stream":true,"input":"Hello OpenAI Responses SSE recording"}'
        echo
      fi
      ;;
    record_gemini_sync_json)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P4 (Google Gemini JSON)：GenerateContent 同步 JSON 响应'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1beta/models/gemini-2.5-pro:generateContent" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/gemini_sync_json'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"contents":[{"role":"user","parts":[{"text":"Hello Gemini JSON recording"}]}]}'\'''
      else
        echo '==> [record_gemini_sync_json] 录制 P4 (Google Gemini JSON)：GenerateContent 同步 JSON 响应' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1beta/models/gemini-2.5-pro:generateContent" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/gemini_sync_json' -H 'X-Mock-Record-Overwrite: true' -d '{"contents":[{"role":"user","parts":[{"text":"Hello Gemini JSON recording"}]}]}'
        echo
      fi
      ;;
    record_gemini_stream_sse)
      if [[ "$mode" == "show" ]]; then
        echo '# 录制 P4 (Google Gemini SSE)：StreamGenerateContent 流式 SSE 响应'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/__mock/record/proxy/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse" -H '\''Content-Type: application/json'\'' -H '\''X-Mock-Record-Cassette: examples/gemini_stream_sse'\'' -H '\''X-Mock-Record-Overwrite: true'\'' -d '\''{"contents":[{"role":"user","parts":[{"text":"Hello Gemini SSE recording"}]}]}'\'''
      else
        echo '==> [record_gemini_stream_sse] 录制 P4 (Google Gemini SSE)：StreamGenerateContent 流式 SSE 响应' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/__mock/record/proxy/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse" -H 'Content-Type: application/json' -H 'X-Mock-Record-Cassette: examples/gemini_stream_sse' -H 'X-Mock-Record-Overwrite: true' -d '{"contents":[{"role":"user","parts":[{"text":"Hello Gemini SSE recording"}]}]}'
        echo
      fi
      ;;
    *)
      echo "Unknown case: $id" >&2; exit 1 ;;
  esac
}

cmd="${1:-help}"
case "$cmd" in
  list)  list_cases ;;
  trace) curl -sS "${BASE_URL}/__mock/requests?last=1"; echo ;;
  show|run|raw) run_case "$cmd" "${2:?missing case_id}" ;;
  *) usage ;;
esac
