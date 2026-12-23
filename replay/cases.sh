#!/usr/bin/env bash
# Code generated from replay/openapi.yaml by cmd/gen-debug. DO NOT EDIT.
# Run `make gen` after modifying OpenAPI specs.
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:18080}"

usage() {
  cat <<'EOF'
Usage: ./replay/cases.sh <command> [args...]

Commands:
  list                     列出所有从 replay/openapi.yaml 生成的用例
  show <case_id>           打印可直接复制的 curl 命令
  run  <case_id>           使用 curl -sS -i -N 执行用例
  raw  <case_id>           使用 curl -sS -i -N --raw 查看原始 HTTP chunked 边界
  suites                   列出 replay/cassettes/ 下的全部已沉淀磁带套件
  load <suite|cassette>    加载整套实录（如 sglang-router / sglang-worker）或单盒磁带
  replay <cassette> [case] 按磁带 ID 与可选 case_id 无状态回放单条实录
  reset                    卸载当前激活磁带，恢复无状态合成模式
  trace                    查看最近一次请求的 /__mock/requests?last=1
EOF
}

list_cases() {
  printf '%-34s %-8s %-38s %s\n' 'CASE_ID' 'METHOD' 'ENDPOINT' 'SUMMARY'
  printf '%-34s %-8s %-38s %s\n' '-------' '------' '--------' '-------'
  printf '%-34s %-8s %-38s %s\n' 'sse_normal_text' 'POST' '/v1/chat/completions' '基线：正常 SSE 流式回复（按帧发送，含 usage 与 [DONE]）'
  printf '%-34s %-8s %-38s %s\n' 'sse_lines' 'POST' '/v1/messages' '切片：逐行发送（event: / data: / 空行各自独立 chunk，参考 magpie）'
  printf '%-34s %-8s %-38s %s\n' 'sse_coalesced' 'POST' '/v1/chat/completions' '切片：多事件粘包 + 跨块截断（参考 Kong / LiteLLM）'
  printf '%-34s %-8s %-38s %s\n' 'sse_utf8_split' 'POST' '/v1/responses' '切片：多字节 UTF-8 跨包劈开（3 字节中文 + 4 字节 Emoji）'
  printf '%-34s %-8s %-38s %s\n' 'sse_crlf' 'POST' '/v1/messages' '换行：CRLF 分隔符（\r\n 与 \r\n\r\n）'
  printf '%-34s %-8s %-38s %s\n' 'sse_mixed_eol' 'POST' '/v1/messages' '换行：混合分隔符轮转（\n\n / \r\n\r\n / \n\r\n / \r\n\n）'
  printf '%-34s %-8s %-38s %s\n' 'sse_eof_unterminated' 'POST' '/v1/chat/completions' '边界：EOF 前最后一个事件缺少尾空行（参考 higress/Vertex AI）'
  printf '%-34s %-8s %-38s %s\n' 'sse_half_packet' 'POST' '/v1/chat/completions' '异常：固定步长半包切分 split_bytes=7（含中文与 Emoji）'
  printf '%-34s %-8s %-38s %s\n' 'sse_mid_error' 'POST' '/v1/messages' '异常：流中途吐出协议级错误事件（HTTP 200 后 overloaded_error）'
  printf '%-34s %-8s %-38s %s\n' 'sse_tcp_reset' 'POST' '/v1/chat/completions' '异常：流中途内核级 TCP RST 硬断链（after_chunks=2）'
  printf '%-34s %-8s %-38s %s\n' 'sse_corrupt_chunk' 'POST' '/v1/chat/completions' '异常：流中途混入畸形 JSON 帧（BROKEN_JSON）'
  printf '%-34s %-8s %-38s %s\n' 'sse_missing_done' 'POST' '/v1/chat/completions' '异常：流正常关闭但缺失 [DONE] / message_stop'
  printf '%-34s %-8s %-38s %s\n' 'sse_missing_usage' 'POST' '/v1/chat/completions' '异常：流缺失最终 usage 计费块'
  printf '%-34s %-8s %-38s %s\n' 'sse_keepalive_flood' 'POST' '/v1/chat/completions' '异常：穿插大量 : keep-alive 注释与 event: ping 心跳'
  printf '%-34s %-8s %-38s %s\n' 'sse_stall' 'POST' '/v1/chat/completions' '异常：首块发出后中途卡顿停顿（delay_ms=150）'
  printf '%-34s %-8s %-38s %s\n' 'sse_malformed_tool_json' 'POST' '/v1/chat/completions' '异常：工具调用流式参数 JSON 被截断'
  printf '%-34s %-8s %-38s %s\n' 'sse_out_of_order' 'POST' '/v1/chat/completions' '异常：终结帧后追加乱序尾包与重复 [DONE]'
  printf '%-34s %-8s %-38s %s\n' 'sse_oversized_event' 'POST' '/v1/messages' '异常：流中途注入超大 SSE 事件（测试 RESYNC 溢出自愈）'
  printf '%-34s %-8s %-38s %s\n' 'max_tokens_stop_anthropic' 'POST' '/v1/messages' '终止态：Anthropic SSE 返回 stop_reason=max_tokens（触发 QueryLoop 提额/续写恢复）'
  printf '%-34s %-8s %-38s %s\n' 'prompt_too_long_anthropic' 'POST' '/v1/messages' '不可恢复错误：Anthropic HTTP 400 prompt is too long（上下文超限）'
  printf '%-34s %-8s %-38s %s\n' 'replay_list_cassettes' 'GET' '/__mock/replay/cassettes' '回放控制：查询 replay/cassettes/ 已沉淀磁带目录与当前多轨游标'
}

replay_cassette() {
  local cas="$1"
  local case_id="${2:-}"
  local ep="/v1/chat/completions"
  case "$cas" in
    *responses*) ep="/v1/responses" ;;
    *anthropic*|*poco*) ep="/v1/messages" ;;
    *auxiliary*) ep="/v1/models" ;;
  esac
  local hdrs=(-H "X-Mock-Replay-Cassette: ${cas}")
  if [[ -n "$case_id" ]]; then hdrs+=(-H "X-Mock-Replay-Case: ${case_id}"); fi
  if [[ "$ep" == "/v1/models" ]]; then
    curl -sS -i "${BASE_URL}${ep}" "${hdrs[@]}"
  else
    curl -sS -i -N -X POST "${BASE_URL}${ep}" -H 'Content-Type: application/json' "${hdrs[@]}" -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"replay"}],"input":"replay"}'
  fi
  echo
}

run_case() {
  local mode="$1"
  local id="$2"
  local flags=(-sS -i -N)
  if [[ "$mode" == "raw" ]]; then flags+=(--raw); fi
  case "$id" in
    sse_normal_text)
      if [[ "$mode" == "show" ]]; then
        echo '# 基线：正常 SSE 流式回复（按帧发送，含 usage 与 [DONE]）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"Hello baseline SSE"}]}'\'''
      else
        echo '==> [sse_normal_text] 基线：正常 SSE 流式回复（按帧发送，含 usage 与 [DONE]）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"Hello baseline SSE"}]}'
        echo
      fi
      ;;
    sse_lines)
      if [[ "$mode" == "show" ]]; then
        echo '# 切片：逐行发送（event: / data: / 空行各自独立 chunk，参考 magpie）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_lines]"}]}'\'''
      else
        echo '==> [sse_lines] 切片：逐行发送（event: / data: / 空行各自独立 chunk，参考 magpie）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_lines]"}]}'
        echo
      fi
      ;;
    sse_coalesced)
      if [[ "$mode" == "show" ]]; then
        echo '# 切片：多事件粘包 + 跨块截断（参考 Kong / LiteLLM）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_coalesced]"}]}'\'''
      else
        echo '==> [sse_coalesced] 切片：多事件粘包 + 跨块截断（参考 Kong / LiteLLM）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_coalesced]"}]}'
        echo
      fi
      ;;
    sse_utf8_split)
      if [[ "$mode" == "show" ]]; then
        echo '# 切片：多字节 UTF-8 跨包劈开（3 字节中文 + 4 字节 Emoji）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/responses" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-5","stream":true,"input":"[mock:sse_utf8_split]"}'\'''
      else
        echo '==> [sse_utf8_split] 切片：多字节 UTF-8 跨包劈开（3 字节中文 + 4 字节 Emoji）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/responses" -H 'Content-Type: application/json' -d '{"model":"gpt-5","stream":true,"input":"[mock:sse_utf8_split]"}'
        echo
      fi
      ;;
    sse_crlf)
      if [[ "$mode" == "show" ]]; then
        echo '# 换行：CRLF 分隔符（\r\n 与 \r\n\r\n）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_crlf]"}]}'\'''
      else
        echo '==> [sse_crlf] 换行：CRLF 分隔符（\r\n 与 \r\n\r\n）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_crlf]"}]}'
        echo
      fi
      ;;
    sse_mixed_eol)
      if [[ "$mode" == "show" ]]; then
        echo '# 换行：混合分隔符轮转（\n\n / \r\n\r\n / \n\r\n / \r\n\n）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_mixed_eol]"}]}'\'''
      else
        echo '==> [sse_mixed_eol] 换行：混合分隔符轮转（\n\n / \r\n\r\n / \n\r\n / \r\n\n）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_mixed_eol]"}]}'
        echo
      fi
      ;;
    sse_eof_unterminated)
      if [[ "$mode" == "show" ]]; then
        echo '# 边界：EOF 前最后一个事件缺少尾空行（参考 higress/Vertex AI）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_eof_unterminated]"}]}'\'''
      else
        echo '==> [sse_eof_unterminated] 边界：EOF 前最后一个事件缺少尾空行（参考 higress/Vertex AI）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_eof_unterminated]"}]}'
        echo
      fi
      ;;
    sse_half_packet)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：固定步长半包切分 split_bytes=7（含中文与 Emoji）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_half_packet,split_bytes=7]"}]}'\'''
      else
        echo '==> [sse_half_packet] 异常：固定步长半包切分 split_bytes=7（含中文与 Emoji）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_half_packet,split_bytes=7]"}]}'
        echo
      fi
      ;;
    sse_mid_error)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：流中途吐出协议级错误事件（HTTP 200 后 overloaded_error）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_mid_error,after_chunks=2]"}]}'\'''
      else
        echo '==> [sse_mid_error] 异常：流中途吐出协议级错误事件（HTTP 200 后 overloaded_error）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_mid_error,after_chunks=2]"}]}'
        echo
      fi
      ;;
    sse_tcp_reset)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：流中途内核级 TCP RST 硬断链（after_chunks=2）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_tcp_reset,after_chunks=2]"}]}'\'''
      else
        echo '==> [sse_tcp_reset] 异常：流中途内核级 TCP RST 硬断链（after_chunks=2）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_tcp_reset,after_chunks=2]"}]}'
        echo
      fi
      ;;
    sse_corrupt_chunk)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：流中途混入畸形 JSON 帧（BROKEN_JSON）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_corrupt_chunk]"}]}'\'''
      else
        echo '==> [sse_corrupt_chunk] 异常：流中途混入畸形 JSON 帧（BROKEN_JSON）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_corrupt_chunk]"}]}'
        echo
      fi
      ;;
    sse_missing_done)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：流正常关闭但缺失 [DONE] / message_stop'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_missing_done]"}]}'\'''
      else
        echo '==> [sse_missing_done] 异常：流正常关闭但缺失 [DONE] / message_stop' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_missing_done]"}]}'
        echo
      fi
      ;;
    sse_missing_usage)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：流缺失最终 usage 计费块'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_missing_usage]"}]}'\'''
      else
        echo '==> [sse_missing_usage] 异常：流缺失最终 usage 计费块' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_missing_usage]"}]}'
        echo
      fi
      ;;
    sse_keepalive_flood)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：穿插大量 : keep-alive 注释与 event: ping 心跳'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_keepalive_flood]"}]}'\'''
      else
        echo '==> [sse_keepalive_flood] 异常：穿插大量 : keep-alive 注释与 event: ping 心跳' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_keepalive_flood]"}]}'
        echo
      fi
      ;;
    sse_stall)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：首块发出后中途卡顿停顿（delay_ms=150）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_stall,delay_ms=150,stall_after_chunk=1]"}]}'\'''
      else
        echo '==> [sse_stall] 异常：首块发出后中途卡顿停顿（delay_ms=150）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_stall,delay_ms=150,stall_after_chunk=1]"}]}'
        echo
      fi
      ;;
    sse_malformed_tool_json)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：工具调用流式参数 JSON 被截断'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_malformed_tool_json]"}]}'\'''
      else
        echo '==> [sse_malformed_tool_json] 异常：工具调用流式参数 JSON 被截断' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_malformed_tool_json]"}]}'
        echo
      fi
      ;;
    sse_out_of_order)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：终结帧后追加乱序尾包与重复 [DONE]'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/chat/completions" -H '\''Content-Type: application/json'\'' -d '\''{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_out_of_order]"}]}'\'''
      else
        echo '==> [sse_out_of_order] 异常：终结帧后追加乱序尾包与重复 [DONE]' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/chat/completions" -H 'Content-Type: application/json' -d '{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"[mock:sse_out_of_order]"}]}'
        echo
      fi
      ;;
    sse_oversized_event)
      if [[ "$mode" == "show" ]]; then
        echo '# 异常：流中途注入超大 SSE 事件（测试 RESYNC 溢出自愈）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_oversized_event,oversized_bytes=4096]"}]}'\'''
      else
        echo '==> [sse_oversized_event] 异常：流中途注入超大 SSE 事件（测试 RESYNC 溢出自愈）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"claude-sonnet-4-5","stream":true,"messages":[{"role":"user","content":"[mock:sse_oversized_event,oversized_bytes=4096]"}]}'
        echo
      fi
      ;;
    max_tokens_stop_anthropic)
      if [[ "$mode" == "show" ]]; then
        echo '# 终止态：Anthropic SSE 返回 stop_reason=max_tokens（触发 QueryLoop 提额/续写恢复）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"mock-sse-fault","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"[mock:max_tokens_stop]"}]}'\'''
      else
        echo '==> [max_tokens_stop_anthropic] 终止态：Anthropic SSE 返回 stop_reason=max_tokens（触发 QueryLoop 提额/续写恢复）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"mock-sse-fault","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"[mock:max_tokens_stop]"}]}'
        echo
      fi
      ;;
    prompt_too_long_anthropic)
      if [[ "$mode" == "show" ]]; then
        echo '# 不可恢复错误：Anthropic HTTP 400 prompt is too long（上下文超限）'
        echo 'curl -sS -i -N -X POST "${BASE_URL}/v1/messages" -H '\''Content-Type: application/json'\'' -d '\''{"model":"mock-sse-fault","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"[mock:prompt_too_long]"}]}'\'''
      else
        echo '==> [prompt_too_long_anthropic] 不可恢复错误：Anthropic HTTP 400 prompt is too long（上下文超限）' >&2
        curl "${flags[@]}" -X POST "${BASE_URL}/v1/messages" -H 'Content-Type: application/json' -d '{"model":"mock-sse-fault","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"[mock:prompt_too_long]"}]}'
        echo
      fi
      ;;
    replay_list_cassettes)
      if [[ "$mode" == "show" ]]; then
        echo '# 回放控制：查询 replay/cassettes/ 已沉淀磁带目录与当前多轨游标'
        echo 'curl -sS -i -N -X GET "${BASE_URL}/__mock/replay/cassettes"'
      else
        echo '==> [replay_list_cassettes] 回放控制：查询 replay/cassettes/ 已沉淀磁带目录与当前多轨游标' >&2
        curl "${flags[@]}" -X GET "${BASE_URL}/__mock/replay/cassettes"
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
  suites) curl -sS "${BASE_URL}/__mock/replay/cassettes"; echo ;;
  load)  curl -sS -i -X POST "${BASE_URL}/__mock/replay/load" -H 'Content-Type: application/json' -d "{\"cassette\":\"${2:?missing suite or cassette}\"}"; echo ;;
  replay) replay_cassette "${2:?missing cassette_id}" "${3:-}" ;;
  reset) curl -sS -i -X POST "${BASE_URL}/__mock/replay/reset" -H 'Content-Type: application/json' -d '{}'; echo ;;
  show|run|raw) run_case "$cmd" "${2:?missing case_id}" ;;
  *) usage ;;
esac
