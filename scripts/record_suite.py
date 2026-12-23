#!/usr/bin/env python3
"""Universal S1-S8 Multi-Protocol Suite Recorder & Verifier for Mock LLM Studio.

Zero-dependency Python 3 (stdlib only) CLI that drives a running Mock LLM Studio
server (POST /api/v1/record/execute) to:
  1. Record a full S1-S8 real-upstream scenario suite across OpenAI Chat,
     OpenAI Responses, and Anthropic Messages directly into the SSOT store
     (replay/cassettes/<suite>/).
  2. Auto-generate & persist closed-set declarative assertions and 4xx/edge notes
     via PUT /api/v1/scenarios/{id}, plus perform a direct local SSOT audit.
  3. Execute full suite replay self-check via POST /api/v1/replay/runs.
  4. Run a disk zero-leak security scan and print the updated coverage matrix.

Examples:
  # List built-in provider presets
  python3 scripts/record_suite.py --list-presets

  # Preview plan without calling Studio or upstream
  python3 scripts/record_suite.py --preset deepseek --dry-run

  # Record DeepSeek Official (requires DEEPSEEK_API_KEY in environment)
  DEEPSEEK_API_KEY=sk-... python3 scripts/record_suite.py --preset deepseek

  # Record a custom provider / model
  MY_API_KEY=sk-... python3 scripts/record_suite.py \\
    --suite my-provider --provider my-provider \\
    --base-url https://api.example.com --model my-flash-model \\
    --api-key-env MY_API_KEY --protocols chat,responses,message

  # Re-verify assertions, replay, and leak scan on an already-recorded suite
  python3 scripts/record_suite.py --preset minimax --verify-only
"""

from __future__ import annotations

import argparse
import base64
import concurrent.futures
import json
import os
import re
import struct
import sys
import time
import urllib.error
import urllib.request
import zlib
from collections import Counter, defaultdict
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any


# ---------------------------------------------------------------------------
# Provider presets (public endpoints & model defaults only — NEVER store keys)
# ---------------------------------------------------------------------------

@dataclass
class Preset:
    name: str
    suite: str
    suite_title: str
    provider: str
    base_url: str
    model: str
    api_key_env: str
    chat_path: str = "/v1/chat/completions"
    responses_path: str = "/v1/responses"
    message_path: str = "/v1/messages"
    models_path: str = "/v1/models"
    completions_path: str = "/v1/completions"
    count_tokens_path: str = "/v1/messages/count_tokens"
    protocols: list[str] = field(default_factory=lambda: ["chat", "responses", "message"])
    skip_completions: bool = False
    always_thinking: bool = False
    default_chat_effort: str = ""
    responses_no_effort_none: bool = False
    vendor_extensions: str = "none"
    max_tokens: int = 1024


PRESETS: dict[str, Preset] = {
    "deepseek": Preset(
        name="deepseek",
        suite="deepseek-official",
        suite_title="DeepSeek 官方真实实录",
        provider="deepseek",
        base_url="https://api.deepseek.com",
        model="deepseek-flash",
        api_key_env="DEEPSEEK_API_KEY",
        chat_path="/v1/chat/completions",
        responses_path="/v1/responses",
        message_path="/anthropic/v1/messages",
        models_path="/v1/models",
        completions_path="/beta/completions",
        count_tokens_path="/anthropic/v1/messages/count_tokens",
    ),
    "minimax": Preset(
        name="minimax",
        suite="minimax-official",
        suite_title="MiniMax 官方真实实录",
        provider="minimax",
        base_url="https://api.minimaxi.com",
        model="MiniMax-M3.1-Flash",
        api_key_env="MINIMAX_API_KEY",
        chat_path="/v1/chat/completions",
        responses_path="/v1/responses",
        message_path="/anthropic/v1/messages",
        models_path="/v1/models",
        completions_path="/v1/completions",
        count_tokens_path="/anthropic/v1/messages/count_tokens",
        skip_completions=True,  # /v1/completions returns plain-text 404
        always_thinking=True,
        vendor_extensions="minimax",
    ),
    "zhipu": Preset(
        name="zhipu",
        suite="zhipu-glm",
        suite_title="智谱 GLM 官方真实实录",
        provider="zhipu-glm",
        base_url="https://open.bigmodel.cn",
        model="glm-5.3-flash",
        api_key_env="GLM_API_KEY",
        chat_path="/api/paas/v4/chat/completions",
        responses_path="/api/v1/responses",
        message_path="/api/anthropic/v1/messages",
        models_path="/api/paas/v4/models",
        completions_path="/api/paas/v4/completions",
        count_tokens_path="/api/anthropic/v1/messages/count_tokens",
        always_thinking=True,
        default_chat_effort="low",
        vendor_extensions="zhipu",
    ),
    "kimi": Preset(
        name="kimi",
        suite="moonshot-kimi",
        suite_title="月之暗面 Kimi 官方真实实录",
        provider="moonshot-kimi",
        base_url="https://api.moonshot.cn",
        model="kimi-k2.6",
        api_key_env="KIMI_API_KEY",
        chat_path="/v1/chat/completions",
        responses_path="/v1/responses",
        message_path="/anthropic/v1/messages",
        models_path="/v1/models",
        completions_path="/v1/completions",
        count_tokens_path="/anthropic/v1/messages/count_tokens",
        responses_no_effort_none=True,
        max_tokens=512,
    ),
    "dashscope": Preset(
        name="dashscope",
        suite="dashscope-bailian",
        suite_title="阿里百炼 DashScope 真实实录",
        provider="dashscope-bailian",
        base_url="https://dashscope.aliyuncs.com",
        model="qwen3.8-flash",
        api_key_env="DASHSCOPE_API_KEY",
        chat_path="/compatible-mode/v1/chat/completions",
        responses_path="/compatible-mode/v1/responses",
        message_path="/apps/anthropic/v1/messages",
        models_path="/compatible-mode/v1/models",
        completions_path="/compatible-mode/v1/completions",
        count_tokens_path="/apps/anthropic/v1/messages/count_tokens",
        vendor_extensions="dashscope",
        max_tokens=512,
    ),
    "tokenhub": Preset(
        name="tokenhub",
        suite="tencent-tokenhub",
        suite_title="腾讯云 TokenHub 真实实录",
        provider="tencent-tokenhub",
        base_url="https://tokenhub.tencentmaas.com",
        model="deepseek/deepseek-flash",
        api_key_env="TOKENHUB_API_KEY",
        chat_path="/v1/chat/completions",
        responses_path="/v1/responses",
        message_path="/v1/messages",
        models_path="/v1/models",
        completions_path="/v1/completions",
        count_tokens_path="/v1/messages/count_tokens",
        skip_completions=True,  # /v1/completions returns plain-text 404
        max_tokens=512,
    ),
    "volcengine": Preset(
        name="volcengine",
        suite="volcengine-ark",
        suite_title="火山方舟 Volcengine Ark 真实实录",
        provider="volcengine-ark",
        base_url="https://ark.cn-beijing.volces.com",
        model="doubao-seed-2-0-mini-260428",
        api_key_env="ARK_API_KEY",
        chat_path="/api/v3/chat/completions",
        responses_path="/api/v3/responses",
        message_path="/api/compatible/v1/messages",
        models_path="/api/v3/models",
        completions_path="/api/v3/completions",
        count_tokens_path="/api/compatible/v1/messages/count_tokens",
        skip_completions=True,
        max_tokens=512,
    ),
    "openai": Preset(
        name="openai",
        suite="openai-official",
        suite_title="OpenAI 官方真实实录",
        provider="openai",
        base_url="https://api.openai.com",
        model="gpt-4o-mini",
        api_key_env="OPENAI_API_KEY",
        protocols=["chat", "responses"],
        max_tokens=512,
    ),
    "anthropic": Preset(
        name="anthropic",
        suite="anthropic-official",
        suite_title="Anthropic 官方真实实录",
        provider="anthropic",
        base_url="https://api.anthropic.com",
        model="claude-haiku-4-5",
        api_key_env="ANTHROPIC_API_KEY",
        protocols=["message"],
        max_tokens=512,
    ),
}

PROTO_DIR = {
    "chat": "chat_completions",
    "responses": "responses",
    "message": "anthropic_messages",
}

ALL_CATEGORIES = (
    "s1_basic",
    "s2_thinking",
    "s3_tools",
    "s4_limits_structured",
    "s5_cache",
    "s6_multimodal",
    "s7_errors_edge",
    "s8_auxiliary",
)


# ---------------------------------------------------------------------------
# Deterministic PNG & text fixtures
# ---------------------------------------------------------------------------

def make_quadrant_png_b64(size: int = 64) -> str:
    """Generate a 64x64 4-quadrant RGB PNG (red/green/blue/yellow)."""
    half = size // 2
    raw = bytearray()
    for y in range(size):
        raw.append(0)
        for x in range(size):
            if y < half and x < half:
                raw.extend((255, 0, 0))
            elif y < half:
                raw.extend((0, 255, 0))
            elif x < half:
                raw.extend((0, 0, 255))
            else:
                raw.extend((255, 255, 0))

    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack("!I", len(data)) + tag + data + struct.pack("!I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    ihdr = struct.pack("!IIBBBBB", size, size, 8, 2, 0, 0, 0)
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(bytes(raw))) + chunk(b"IEND", b"")
    return base64.b64encode(png).decode("ascii")


def make_solid_png_b64(width: int, height: int, rgb: tuple[int, int, int]) -> str:
    r, g, b = rgb
    raw_rows = b"".join(b"\x00" + bytes([r, g, b]) * width for _ in range(height))

    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack("!I", len(data)) + tag + data + struct.pack("!I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    ihdr = struct.pack("!IIBBBBB", width, height, 8, 2, 0, 0, 0)
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(raw_rows)) + chunk(b"IEND", b"")
    return base64.b64encode(png).decode("ascii")


PNG1_B64 = make_quadrant_png_b64(64)
PNG2_B64 = make_solid_png_b64(64, 64, (30, 100, 230))
IMG1_URI = f"data:image/png;base64,{PNG1_B64}"
IMG2_URI = f"data:image/png;base64,{PNG2_B64}"

DEFAULT_PUBLIC_IMG_URL = "https://dashscope.oss-cn-beijing.aliyuncs.com/images/dog_and_girl.jpeg"
DEFAULT_MISSING_IMG_URL = "https://dashscope.oss-cn-beijing.aliyuncs.com/images/nonexistent-mock-llm-404.png"

REASONING_PROMPT = (
    "A bat and a ball cost $1.10 in total. The bat costs $1.00 more than the ball. "
    "How much does the ball cost? Reply concisely."
)

VERDICT_SCHEMA = {
    "type": "object",
    "properties": {
        "ok": {"type": "boolean"},
        "reason": {"type": "string"},
        "confidence": {"type": "number"},
    },
    "required": ["ok", "reason", "confidence"],
    "additionalProperties": False,
}


def build_cache_corpus(salt: str, sections: int = 90) -> str:
    lines = [
        f"CORPUS_SALT={salt}",
        "This technical reference manual specifies multi-protocol gateway verification criteria.",
        "",
    ]
    for i in range(1, sections + 1):
        lines.append(
            f"Section {i}: Gateway validation module #{i} checks request envelopes, streaming frame boundaries, "
            f"usage accounting fields, tool call identifiers, structured JSON schemas, and HTTP status propagation "
            f"under deterministic run marker {salt}."
        )
    lines.append("")
    lines.append(f"GOLDEN_FACT_CODE=MOCK_CACHE_{salt}")
    return "\n".join(lines) + "\n"


def extract_tool_defs(protocol: str):
    if protocol == "chat":
        weather = {
            "type": "function",
            "function": {
                "name": "get_weather",
                "description": "Get current weather for a city",
                "parameters": {
                    "type": "object",
                    "properties": {"city": {"type": "string", "description": "City name"}},
                    "required": ["city"],
                },
            },
        }
        stock = {
            "type": "function",
            "function": {
                "name": "get_stock_price",
                "description": "Get latest stock price for a ticker symbol",
                "parameters": {
                    "type": "object",
                    "properties": {"symbol": {"type": "string", "description": "Ticker symbol"}},
                    "required": ["symbol"],
                },
            },
        }
        srv_time = {
            "type": "function",
            "function": {
                "name": "get_server_time",
                "description": "Get current UTC server timestamp (takes no parameters)",
                "parameters": {"type": "object", "properties": {}},
            },
        }
        capture = {
            "type": "function",
            "function": {
                "name": "capture_screen",
                "description": "Capture a screenshot",
                "parameters": {"type": "object", "properties": {}},
            },
        }
        return weather, stock, srv_time, capture
    if protocol == "responses":
        weather = {
            "type": "function",
            "name": "get_weather",
            "description": "Get current weather for a city",
            "parameters": {
                "type": "object",
                "properties": {"city": {"type": "string", "description": "City name"}},
                "required": ["city"],
            },
        }
        stock = {
            "type": "function",
            "name": "get_stock_price",
            "description": "Get latest stock price for a ticker symbol",
            "parameters": {
                "type": "object",
                "properties": {"symbol": {"type": "string", "description": "Ticker symbol"}},
                "required": ["symbol"],
            },
        }
        srv_time = {
            "type": "function",
            "name": "get_server_time",
            "description": "Get current UTC server timestamp (takes no parameters)",
            "parameters": {"type": "object", "properties": {}},
        }
        capture = {
            "type": "function",
            "name": "capture_screen",
            "description": "Capture a screenshot",
            "parameters": {"type": "object", "properties": {}},
        }
        return weather, stock, srv_time, capture
    weather = {
        "name": "get_weather",
        "description": "Get current weather for a city",
        "input_schema": {
            "type": "object",
            "properties": {"city": {"type": "string", "description": "City name"}},
            "required": ["city"],
        },
    }
    stock = {
        "name": "get_stock_price",
        "description": "Get latest stock price for a ticker symbol",
        "input_schema": {
            "type": "object",
            "properties": {"symbol": {"type": "string", "description": "Ticker symbol"}},
            "required": ["symbol"],
        },
    }
    srv_time = {
        "name": "get_server_time",
        "description": "Get current UTC server timestamp (takes no parameters)",
        "input_schema": {"type": "object", "properties": {}},
    }
    capture = {
        "name": "capture_screen",
        "description": "Capture a screenshot",
        "input_schema": {"type": "object", "properties": {}},
    }
    return weather, stock, srv_time, capture


# ---------------------------------------------------------------------------
# Studio HTTP client
# ---------------------------------------------------------------------------

class StudioClient:
    def __init__(self, base_url: str, timeout: int = 180):
        self.base_url = base_url.rstrip("/")
        self.timeout = timeout

    def request(self, method: str, path: str, payload: dict[str, Any] | None = None, timeout: int | None = None) -> dict[str, Any]:
        data = json.dumps(payload, ensure_ascii=False).encode("utf-8") if payload is not None else None
        req = urllib.request.Request(
            f"{self.base_url}{path}",
            data=data,
            headers={"Content-Type": "application/json"},
            method=method,
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout or self.timeout) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as e:
            body = e.read().decode("utf-8", errors="replace")[:300]
            raise RuntimeError(f"Studio {method} {path} returned HTTP {e.code}: {body}") from e


# ---------------------------------------------------------------------------
# Recorder engine
# ---------------------------------------------------------------------------

@dataclass
class RunConfig:
    studio_url: str
    repo_root: Path
    suite: str
    suite_title: str
    provider: str
    base_url: str
    model: str
    api_key: str
    paths: dict[str, str]
    models_path: str
    completions_path: str
    count_tokens_path: str
    protocols: list[str]
    categories: set[str]
    skip_completions: bool
    always_thinking: bool
    default_chat_effort: str
    responses_no_effort_none: bool
    vendor_extensions: str
    max_tokens: int
    workers: int
    interval: float
    public_img_url: str
    missing_img_url: str
    dry_run: bool
    salt_tag: str


class SuiteRecorder:
    def __init__(self, cfg: RunConfig, client: StudioClient):
        self.cfg = cfg
        self.client = client

    def _chat_extra(self) -> dict[str, Any]:
        if self.cfg.default_chat_effort:
            return {"reasoning_effort": self.cfg.default_chat_effort}
        return {}

    def _nothink_chat_opt(self) -> dict[str, Any]:
        """For non-thinking functional cases (S4-03, S4-05, S5, S7-05): disable thinking only if supported."""
        if self.cfg.always_thinking:
            return self._chat_extra()
        return {"thinking": {"type": "disabled"}}

    def _nothink_resp_opt(self) -> dict[str, Any]:
        if self.cfg.always_thinking or self.cfg.responses_no_effort_none:
            return {}
        return {"reasoning": {"effort": "none"}}

    def _nothink_msg_opt(self) -> dict[str, Any]:
        if self.cfg.always_thinking:
            return {}
        return {"thinking": {"type": "disabled"}}

    def _enabled(self, category: str) -> bool:
        return category in self.cfg.categories

    def record_one(
        self,
        *,
        protocol: str,
        category: str,
        case_id: str,
        description: str = "",
        request_body: dict[str, Any] | None = None,
        raw_request_body: str = "",
        method: str = "POST",
        path: str | None = None,
        model: str | None = "__DEFAULT__",
        api_key: str | None = None,
        headers: dict[str, str] | None = None,
        skip_default_headers: bool = False,
        vendor_only: str = "",
    ) -> dict[str, Any]:
        if not self._enabled(category):
            return {"skipped": True, "protocol": protocol, "category": category, "case_id": case_id}

        eff_path = path or self.cfg.paths[protocol]
        eff_model = self.cfg.model if model == "__DEFAULT__" else model
        eff_key = self.cfg.api_key if api_key is None else api_key
        eff_headers = dict(headers or {})
        if protocol == "message" and not skip_default_headers and "anthropic-version" not in {k.lower() for k in eff_headers}:
            eff_headers["anthropic-version"] = "2023-06-01"

        if self.cfg.dry_run:
            return {
                "ok": True,
                "dry_run": True,
                "protocol": protocol,
                "category": category,
                "case_id": case_id,
                "method": method,
                "path": eff_path,
                "vendor_only": vendor_only,
            }

        payload: dict[str, Any] = {
            "case_id": case_id,
            "description": description,
            "suite": self.cfg.suite,
            "provider": self.cfg.provider,
            "protocol": protocol,
            "category": category,
            "vendor_only": vendor_only,
            "api_base_url": self.cfg.base_url,
            "api_key": eff_key,
            "method": method,
            "path": eff_path,
            "write_cassette": f"{self.cfg.suite}/{PROTO_DIR[protocol]}/{category}",
            "skip_default_headers": skip_default_headers,
        }
        if eff_model is not None:
            payload["model"] = eff_model
        if eff_headers:
            payload["headers"] = eff_headers
        if raw_request_body:
            payload["raw_request_body"] = raw_request_body
        elif request_body is not None:
            payload["request_body"] = request_body

        last_err = None
        last_res = None
        for attempt in range(1, 4):
            t0 = time.time()
            try:
                res = self.client.request("POST", "/api/v1/record/execute", payload, timeout=180)
                sc = res["scenario"]
                resp = sc.get("response") or {}
                dt = round(time.time() - t0, 2)
                st = resp.get("status")
                wf = sc.get("wire_format")
                fc = resp.get("frame_count", len(resp.get("sse_frames") or []))
                last_res = (sc, st, wf, fc, dt)
                if st in (429, 502, 503, 504) and attempt < 3:
                    wait_s = 3.0 * attempt
                    print(f"[RETRY {attempt}] {protocol:9s} | {case_id:45s} -> HTTP {st}, sleeping {wait_s}s", flush=True)
                    time.sleep(wait_s)
                    continue
                print(
                    f"[OK] {protocol:9s} | {category:20s} | {case_id:45s} -> HTTP {st} {wf:5s} ({fc:3d}f, {dt:4.1f}s)",
                    flush=True,
                )
                if self.cfg.interval > 0:
                    time.sleep(self.cfg.interval)
                return {
                    "ok": True,
                    "protocol": protocol,
                    "category": category,
                    "case_id": case_id,
                    "scenario_id": sc["id"],
                    "http_status": st,
                    "wire_format": wf,
                    "frame_count": fc,
                    "duration_s": dt,
                    "vendor_only": vendor_only,
                    "scenario": sc,
                }
            except Exception as e:
                last_err = str(e)
                if attempt < 3:
                    time.sleep(2.5 * attempt)

        if last_res is not None:
            sc, st, wf, fc, dt = last_res
            return {
                "ok": True,
                "protocol": protocol,
                "category": category,
                "case_id": case_id,
                "scenario_id": sc["id"],
                "http_status": st,
                "wire_format": wf,
                "frame_count": fc,
                "duration_s": dt,
                "vendor_only": vendor_only,
                "scenario": sc,
            }
        print(f"[ERR] {protocol:9s} | {category:20s} | {case_id:45s} -> {str(last_err)[:200]}", flush=True)
        return {
            "ok": False,
            "protocol": protocol,
            "category": category,
            "case_id": case_id,
            "error": last_err,
        }

    def run_chat(self) -> list[dict[str, Any]]:
        out: list[dict[str, Any]] = []
        p = "chat"
        M = self.cfg.model
        MT = self.cfg.max_tokens
        ce = self._chat_extra()
        nt = self._nothink_chat_opt()
        weather, stock, srv_time, capture = extract_tool_defs(p)

        # S1: s1_basic
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-01_basic_sync",
            description="Single-turn sync JSON basic chat",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [{"role": "user", "content": "Reply with exactly: PONG_SYNC"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-02_basic_stream",
            description="Single-turn SSE stream with include_usage=true",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce,
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Reply with exactly: PONG_STREAM"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-03_stream_without_stream_options",
            description="SSE stream omitting stream_options",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce,
                          "messages": [{"role": "user", "content": "Reply with exactly: PONG_NO_OPTS"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-04_utf8_emoji_code_stream",
            description="Chinese, emoji, and fenced code block stream",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce,
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "用中文简短回复，包含一个🚀表情和一段3行Python hello代码块。"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05_instructions_multiturn_stream",
            description="System prompt + multi-turn conversation stream",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce,
                          "stream_options": {"include_usage": True},
                          "messages": [
                              {"role": "system", "content": "You are a concise assistant. Always end replies with [END]."},
                              {"role": "user", "content": "My favorite color is teal."},
                              {"role": "assistant", "content": "Noted: your favorite color is teal. [END]"},
                              {"role": "user", "content": "What is my favorite color?"},
                          ]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05b_developer_role_sync",
            description="OpenAI developer role compatibility probe (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [
                              {"role": "developer", "content": "Always answer in uppercase."},
                              {"role": "user", "content": "Say hello."},
                          ]}))

        # S2: s2_thinking
        r_think = self.record_one(protocol=p, category="s2_thinking", case_id="S2-01a_default_thinking_sync",
            description="Default thinking behavior (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [{"role": "user", "content": "Compute 17 * 23 and give the result."}]})
        out.append(r_think)
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-01b_default_thinking_stream",
            description="Default thinking behavior (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Compute 19 * 29 and give the result."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02a_effort_none_sync",
            description="Disable thinking via reasoning_effort=none (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "reasoning_effort": "none",
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02_effort_none_stream",
            description="Disable thinking via reasoning_effort=none (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 256, "reasoning_effort": "none",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02a_thinking_disabled_sync",
            description="Disable thinking via thinking.type=disabled on Chat (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02b_thinking_disabled_stream",
            description="Disable thinking via thinking.type=disabled on Chat (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02c_thinking_enabled_stream",
            description="Explicit thinking.type=enabled on Chat (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "thinking": {"type": "enabled"},
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": REASONING_PROMPT}]}))

        # Optional vendor-specific Chat thinking extensions
        if self.cfg.vendor_extensions == "zhipu":
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03a_clear_thinking_false_sync",
                description="Zhipu preserved thinking via thinking.clear_thinking=false (sync)", vendor_only="zhipu",
                request_body={"model": M, "stream": False, "max_tokens": MT,
                              "thinking": {"type": "enabled", "clear_thinking": False},
                              "messages": [{"role": "user", "content": "What is 7 * 8? Reply concisely."}]}))
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03b_reasoning_effort_max_stream",
                description="Zhipu native reasoning_effort=max tier (stream)", vendor_only="zhipu",
                request_body={"model": M, "stream": True, "max_tokens": MT, "reasoning_effort": "max",
                              "stream_options": {"include_usage": True},
                              "messages": [{"role": "user", "content": REASONING_PROMPT}]}))
        elif self.cfg.vendor_extensions == "minimax":
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03a_reasoning_split_true_sync",
                description="MiniMax vendor parameter reasoning_split=true (sync)", vendor_only="minimax",
                request_body={"model": M, "stream": False, "max_tokens": MT, "reasoning_split": True,
                              "messages": [{"role": "user", "content": "What is 7 * 8? Reply concisely."}]}))
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03b_reasoning_effort_max_stream",
                description="MiniMax native reasoning_effort=max tier (stream)", vendor_only="minimax",
                request_body={"model": M, "stream": True, "max_tokens": MT, "reasoning_effort": "max",
                              "stream_options": {"include_usage": True},
                              "messages": [{"role": "user", "content": REASONING_PROMPT}]}))
        elif self.cfg.vendor_extensions == "dashscope":
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03a_enable_thinking_false_sync",
                description="DashScope enable_thinking=false (sync)", vendor_only="dashscope",
                request_body={"model": M, "stream": False, "max_tokens": 128, "enable_thinking": False,
                              "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03b_enable_thinking_false_stream",
                description="DashScope enable_thinking=false (stream)", vendor_only="dashscope",
                request_body={"model": M, "stream": True, "max_tokens": 128, "enable_thinking": False,
                              "stream_options": {"include_usage": True},
                              "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-03c_enable_thinking_true_budget_stream",
                description="DashScope enable_thinking=true + thinking_budget=1024 (stream)", vendor_only="dashscope",
                request_body={"model": M, "stream": True, "max_tokens": MT, "enable_thinking": True, "thinking_budget": 1024,
                              "stream_options": {"include_usage": True},
                              "messages": [{"role": "user", "content": REASONING_PROMPT}]}))

        for eff in ("minimal", "low", "medium", "high", "xhigh"):
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id=f"S2-02_effort_{eff}_stream",
                description=f"Chat reasoning_effort={eff} gradient probe (stream)",
                request_body={"model": M, "stream": True, "max_tokens": MT, "reasoning_effort": eff,
                              "stream_options": {"include_usage": True},
                              "messages": [{"role": "user", "content": REASONING_PROMPT}]}))

        real_rc, real_ans = "17 * 23 = 17 * 20 + 17 * 3 = 340 + 51 = 391.", "17 * 23 = 391."
        if r_think.get("ok") and not r_think.get("dry_run"):
            jb = (r_think["scenario"].get("response") or {}).get("json_body") or {}
            ch0 = (jb.get("choices") or [{}])[0].get("message") or {}
            real_rc = ch0.get("reasoning_content") or real_rc
            real_ans = ch0.get("content") or real_ans
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04a_history_with_real_signature",
            description="Multi-turn history preserving prior reasoning_content",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [
                              {"role": "user", "content": "Compute 17 * 23 and give the result."},
                              {"role": "assistant", "content": real_ans, "reasoning_content": real_rc},
                              {"role": "user", "content": "Now add 9 to that result."},
                          ]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04b_history_without_reasoning_content",
            description="Multi-turn history omitting prior reasoning_content",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [
                              {"role": "user", "content": "Compute 17 * 23 and give the result."},
                              {"role": "assistant", "content": real_ans},
                              {"role": "user", "content": "Now add 9 to that result."},
                          ]}))

        # S3: s3_tools
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-01a_single_tool_sync",
            description="Single tool call (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce, "tools": [weather], "tool_choice": "auto",
                          "messages": [{"role": "user", "content": "Check weather in Shanghai using get_weather."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-01b_single_tool_stream",
            description="Single tool call (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather], "tool_choice": "auto",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Check weather in Beijing using get_weather."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-02_empty_args_tool_stream",
            description="Zero-argument tool call (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [srv_time], "tool_choice": "auto",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Call get_server_time to check current UTC time."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-03_text_and_tool_mixed_stream",
            description="Mixed text explanation + tool call (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather], "tool_choice": "auto",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "First briefly explain that you will check Hangzhou weather, then call get_weather for Hangzhou."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-03_parallel_tools_sync",
            description="Parallel multiple tool calls (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce, "tools": [weather, stock],
                          "parallel_tool_calls": True,
                          "messages": [{"role": "user", "content": "In one step, call get_weather for Tokyo and get_stock_price for AAPL."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-04_parallel_tools_stream",
            description="Parallel multiple tool calls (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather, stock],
                          "parallel_tool_calls": True, "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "In one step, call get_weather for Shenzhen and get_stock_price for AAPL."}]}))
        r_t1 = self.record_one(protocol=p, category="s3_tools", case_id="S3-05_r1_tool_call",
            description="Multi-turn tool loop R1: model emits tool_call",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce, "tools": [weather],
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou?"}]})
        out.append(r_t1)
        call_id, call_args, t1_rc = "call_hz_01", '{"city": "Hangzhou"}', ""
        if r_t1.get("ok") and not r_t1.get("dry_run"):
            jb = (r_t1["scenario"].get("response") or {}).get("json_body") or {}
            msg0 = (jb.get("choices") or [{}])[0].get("message") or {}
            t1_rc = msg0.get("reasoning_content") or ""
            tcs = msg0.get("tool_calls") or []
            if tcs:
                call_id = tcs[0].get("id") or call_id
                call_args = (tcs[0].get("function") or {}).get("arguments") or call_args
        asst_t1: dict[str, Any] = {
            "role": "assistant", "content": "",
            "tool_calls": [{"id": call_id, "type": "function", "function": {"name": "get_weather", "arguments": call_args}}],
        }
        if t1_rc:
            asst_t1["reasoning_content"] = t1_rc
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-05_r2_tool_output_stream",
            description="Multi-turn tool loop R2: return tool result and stream final answer",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather],
                          "stream_options": {"include_usage": True},
                          "messages": [
                              {"role": "user", "content": "What is the weather in Hangzhou?"},
                              asst_t1,
                              {"role": "tool", "tool_call_id": call_id, "content": '{"city":"Hangzhou","temp_c":22,"condition":"sunny"}'},
                          ]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06a_tool_choice_none",
            description="tool_choice=none suppresses tool invocation",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather], "tool_choice": "none",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou?"}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06b_tool_choice_auto",
            description="tool_choice=auto lets model decide",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather], "tool_choice": "auto",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Say hello briefly without checking weather."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06c_tool_choice_required",
            description="tool_choice=required forces a tool call",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather], "tool_choice": "required",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Hello! Tell me about Hangzhou."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06d_tool_choice_named",
            description="tool_choice named function forces get_weather",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "tools": [weather, stock],
                          "tool_choice": {"type": "function", "function": {"name": "get_weather"}},
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Mention Chengdu."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-08a_thinking_disabled_tool_required_sync",
            description="Thinking disabled coupled with tool_choice=required (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "tools": [weather], "tool_choice": "required",
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou right now?"}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-08b_thinking_enabled_tool_required_stream",
            description="Thinking enabled coupled with tool_choice=required (stream)",
            request_body={"model": M, "stream": True, "max_tokens": max(MT, 1024), "thinking": {"type": "enabled"},
                          "stream_options": {"include_usage": True}, "tools": [weather], "tool_choice": "required",
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou right now?"}]}))

        # S4: s4_limits_structured
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-01a_thinking_truncation_sync",
            description="max_tokens=20 truncates during default thinking (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 20,
                          "messages": [{"role": "user", "content": "Explain quantum entanglement step by step."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-01_max_tokens_truncation_stream",
            description="max_tokens=20 truncates stream (finish_reason=length)",
            request_body={"model": M, "stream": True, "max_tokens": 20, "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Write a detailed essay on distributed consensus algorithms."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-02_content_truncation_stream",
            description="Thinking disabled + max_tokens=16 truncates content stream",
            request_body={"model": M, "stream": True, "max_tokens": 16, "thinking": {"type": "disabled"},
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Count from 1 to 100 separated by commas."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-03_stop_probe_stream",
            description="Custom stop sequence halts output (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **nt,
                          "stop": ["STOP_HERE"], "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": "Output exactly: ALPHA BETA STOP_HERE GAMMA DELTA"}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04a_json_object_sync",
            description="response_format json_object (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "response_format": {"type": "json_object"},
                          "messages": [{"role": "user", "content": "Return a JSON object with keys status='ok' and value=42."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04b_json_object_stream",
            description="response_format json_object (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce,
                          "stream_options": {"include_usage": True},
                          "response_format": {"type": "json_object"},
                          "messages": [{"role": "user", "content": "Return a JSON object with keys status='ok' and value=42."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04f_json_object_nothink_sync",
            description="json_object with thinking explicitly disabled (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "response_format": {"type": "json_object"},
                          "messages": [{"role": "user", "content": "Return a JSON object with keys status='ok' and value=42."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04a_json_schema_nothink_sync",
            description="Strict json_schema with thinking disabled (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "response_format": {"type": "json_schema", "json_schema": {"name": "verdict_schema", "strict": True, "schema": VERDICT_SCHEMA}},
                          "messages": [{"role": "user", "content": "Evaluate whether 2+2=4 and return JSON matching the schema."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04b_json_schema_nothink_stream",
            description="Strict json_schema with thinking disabled (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "stream_options": {"include_usage": True},
                          "response_format": {"type": "json_schema", "json_schema": {"name": "verdict_schema", "strict": True, "schema": VERDICT_SCHEMA}},
                          "messages": [{"role": "user", "content": "Evaluate whether 2+2=4 and return JSON matching the schema."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04c_json_schema_default_think_stream",
            description="Strict json_schema under default thinking (stream)",
            request_body={"model": M, "stream": True, "max_tokens": max(MT, 1024),
                          "stream_options": {"include_usage": True},
                          "response_format": {"type": "json_schema", "json_schema": {"name": "verdict_schema", "strict": True, "schema": VERDICT_SCHEMA}},
                          "messages": [{"role": "user", "content": "Evaluate whether 2+2=4 and return JSON matching the schema."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-05a_sampling_logprobs_max_completion_tokens",
            description="Sampling parameters: temperature, top_p, seed, logprobs, max_completion_tokens",
            request_body={"model": M, "stream": False, **nt,
                          "temperature": 0.2, "top_p": 0.9, "seed": 42, "logprobs": True, "top_logprobs": 2,
                          "max_completion_tokens": 512,
                          "messages": [{"role": "user", "content": "Reply with one word: hello"}]}))

        # S5: s5_cache
        st = self.cfg.salt_tag
        c_sync = build_cache_corpus(f"{self.cfg.suite}-chat-sync-{st}")
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01a_cache_cold_sync",
            description="Long prefix cache cold turn (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 512, **nt,
                          "messages": [{"role": "system", "content": c_sync}, {"role": "user", "content": "What is the GOLDEN_FACT_CODE?"}]}))
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01b_cache_control_warm_sync",
            description="Long prefix cache warm turn (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 512, **nt,
                          "messages": [{"role": "system", "content": c_sync}, {"role": "user", "content": "Repeat the GOLDEN_FACT_CODE only."}]}))
        c_str = build_cache_corpus(f"{self.cfg.suite}-chat-stream-{st}")
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01c_cache_cold_stream",
            description="Long prefix cache cold turn (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 512, **nt,
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "system", "content": c_str}, {"role": "user", "content": "What is the GOLDEN_FACT_CODE?"}]}))
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01c_cache_warm_stream",
            description="Long prefix cache warm turn (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 512, **nt,
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "system", "content": c_str}, {"role": "user", "content": "Repeat the GOLDEN_FACT_CODE only."}]}))
        c_inc = build_cache_corpus(f"{self.cfg.suite}-chat-inc-{st}")
        m1 = [{"role": "system", "content": c_inc}, {"role": "user", "content": "Turn 1: What is the GOLDEN_FACT_CODE?"}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn1",
            description="Incremental prefix cache Turn 1",
            request_body={"model": M, "stream": False, "max_tokens": 512, **nt, "messages": m1}))
        m2 = m1 + [{"role": "assistant", "content": f"MOCK_CACHE_{self.cfg.suite}-chat-inc-{st}"},
                   {"role": "user", "content": "Turn 2: How many sections are in the reference manual?"}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn2",
            description="Incremental prefix cache Turn 2",
            request_body={"model": M, "stream": False, "max_tokens": 512, **nt, "messages": m2}))
        m3 = m2 + [{"role": "assistant", "content": "There are 90 sections."},
                   {"role": "user", "content": "Turn 3: Confirm both GOLDEN_FACT_CODE and section count concisely."}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn3",
            description="Incremental prefix cache Turn 3",
            request_body={"model": M, "stream": False, "max_tokens": 512, **nt, "messages": m3}))

        # S6: s6_multimodal
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-01a_image_base64_sync",
            description="Single base64 PNG image understanding (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Name the colors in this 64x64 image briefly."},
                              {"type": "image_url", "image_url": {"url": IMG1_URI}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-01b_image_base64_stream",
            description="Single base64 PNG image understanding (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Name the colors in this 64x64 image briefly."},
                              {"type": "image_url", "image_url": {"url": IMG1_URI}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_image_url_sync",
            description="Remote public image URL understanding (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Briefly describe what is in this image."},
                              {"type": "image_url", "image_url": {"url": self.cfg.public_img_url}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_image_url_stream",
            description="Remote public image URL understanding (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Briefly describe what is in this image."},
                              {"type": "image_url", "image_url": {"url": self.cfg.public_img_url}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-03_image_url_404",
            description="Unreachable 404 image URL negative probe",
            request_body={"model": M, "stream": False, "max_tokens": 256, **ce,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Describe this image."},
                              {"type": "image_url", "image_url": {"url": self.cfg.missing_img_url}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04a_multi_image_sync",
            description="Dual base64 PNG multi-image comparison (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Compare the colors in these two 64x64 images briefly."},
                              {"type": "image_url", "image_url": {"url": IMG1_URI}},
                              {"type": "image_url", "image_url": {"url": IMG2_URI}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_multi_image_stream",
            description="Dual base64 PNG multi-image comparison (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Compare the colors in these two 64x64 images briefly."},
                              {"type": "image_url", "image_url": {"url": IMG1_URI}},
                              {"type": "image_url", "image_url": {"url": IMG2_URI}},
                          ]}]}))
        tool_img_msgs = [
            {"role": "user", "content": "Take a screenshot and describe its colors."},
            {"role": "assistant", "content": "", "tool_calls": [{"id": "call_img_01", "type": "function", "function": {"name": "capture_screen", "arguments": "{}"}}]},
            {"role": "tool", "tool_call_id": "call_img_01", "content": [
                {"type": "text", "text": "Screenshot captured:"},
                {"type": "image_url", "image_url": {"url": IMG1_URI}},
            ]},
        ]
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04b_tool_output_image",
            description="Tool result containing base64 image (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **ce, "tools": [capture], "messages": tool_img_msgs}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04_tool_result_image_stream",
            description="Tool result containing base64 image (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **ce, "stream_options": {"include_usage": True},
                          "tools": [capture], "messages": tool_img_msgs}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-05a_base64_effort_none_sync",
            description="Single base64 image + reasoning_effort=none (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "reasoning_effort": "none",
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "List the main colors in this 64x64 image briefly."},
                              {"type": "image_url", "image_url": {"url": IMG1_URI}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-05b_base64_effort_high_stream",
            description="Single base64 image + reasoning_effort=high (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "reasoning_effort": "high",
                          "stream_options": {"include_usage": True},
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Describe the quadrant color layout of this 64x64 image concisely."},
                              {"type": "image_url", "image_url": {"url": IMG1_URI}},
                          ]}]}))

        # S7: s7_errors_edge
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01a_context_overflow_sync",
            description="max_tokens=300000 overflow validation (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 300000, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01b_context_overflow_stream",
            description="max_tokens=300000 overflow validation (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 300000, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01_nonexistent_model",
            description="Nonexistent model name validation (sync)", model="nonexistent-diag-model-xyz",
            request_body={"model": "nonexistent-diag-model-xyz", "stream": False, "max_tokens": 32, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02b_nonexistent_model_stream",
            description="Nonexistent model name validation (stream)", model="nonexistent-diag-model-xyz",
            request_body={"model": "nonexistent-diag-model-xyz", "stream": True, "max_tokens": 32, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02_invalid_temperature",
            description="Out-of-range temperature=99.0 validation (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 32, "temperature": 99.0, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03b_invalid_temperature_stream",
            description="Out-of-range temperature=99.0 validation (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 32, "temperature": 99.0, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03c_invalid_reasoning_effort_stream",
            description="Invalid reasoning_effort enum validation (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 32, "reasoning_effort": "ultra_invalid_enum",
                          "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03_empty_input",
            description="Empty messages array validation (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 32, "messages": []}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04b_empty_input_stream",
            description="Empty messages array validation (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 32, "messages": []}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04c_orphan_function_call_output",
            description="Orphan tool role message without preceding assistant tool_calls",
            request_body={"model": M, "stream": False, "max_tokens": 32,
                          "messages": [{"role": "tool", "tool_call_id": "call_orphan_999", "content": '{"ok":true}'}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04a_malformed_json",
            description="Truncated malformed JSON request body",
            raw_request_body=f'{{"model":"{M}","messages":[{{"role":"user"'))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-05b_missing_required_input",
            description="Missing required messages field",
            request_body={"model": M, "stream": False, "max_tokens": 32}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04c_wrong_content_type",
            description="Wrong Content-Type: text/plain header",
            skip_default_headers=True, headers={"Content-Type": "text/plain"},
            raw_request_body="plain text body instead of json"))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-05_unknown_top_field",
            description="Unknown top-level extension field probe",
            request_body={"model": M, "stream": False, "max_tokens": 256, **nt,
                          "unknown_diag_extension_field": "probe_value_123",
                          "messages": [{"role": "user", "content": "Reply OK"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06a_no_auth_header",
            description="Missing Authorization header (401)", api_key="",
            request_body={"model": M, "stream": False, "max_tokens": 32, "messages": [{"role": "user", "content": "Reply OK"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06b_invalid_auth_header",
            description="Invalid API key probe (401)", api_key="sk-invalid-probe-token",
            request_body={"model": M, "stream": False, "max_tokens": 32, "messages": [{"role": "user", "content": "Reply OK"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06b_cross_proto_thinking_field",
            description="Cross-protocol Anthropic thinking object with budget_tokens sent to Chat endpoint",
            request_body={"model": M, "stream": False, "max_tokens": 512,
                          "thinking": {"type": "enabled", "budget_tokens": 1024},
                          "messages": [{"role": "user", "content": "Reply OK"}]}))

        # S8: s8_auxiliary
        if self.cfg.models_path:
            out.append(self.record_one(protocol=p, category="s8_auxiliary", case_id="S8-01a_list_models",
                description=f"List available {self.cfg.provider} models",
                method="GET", path=self.cfg.models_path, model=""))
            out.append(self.record_one(protocol=p, category="s8_auxiliary", case_id="S8-01b_get_model",
                description=f"Retrieve single model metadata (GET {self.cfg.models_path}/{{id}})",
                method="GET", path=f"{self.cfg.models_path.rstrip('/')}/{M}", model=M))
        if not self.cfg.skip_completions and self.cfg.completions_path:
            out.append(self.record_one(protocol=p, category="s8_auxiliary", case_id="S8-02a_completions_sync",
                description=f"Legacy {self.cfg.completions_path} endpoint probe (sync)",
                path=self.cfg.completions_path,
                request_body={"model": M, "prompt": "Say hello:", "max_tokens": 16, "stream": False}))
            out.append(self.record_one(protocol=p, category="s8_auxiliary", case_id="S8-02b_completions_stream",
                description=f"Legacy {self.cfg.completions_path} endpoint probe (stream)",
                path=self.cfg.completions_path,
                request_body={"model": M, "prompt": "Say hello:", "max_tokens": 16, "stream": True}))
        return [r for r in out if not r.get("skipped")]

    def run_responses(self) -> list[dict[str, Any]]:
        out: list[dict[str, Any]] = []
        p = "responses"
        M = self.cfg.model
        MT = self.cfg.max_tokens
        nt = self._nothink_resp_opt()
        weather, stock, srv_time, capture = extract_tool_defs(p)

        # S1: s1_basic
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-01_basic_sync",
            description="Responses single-turn sync JSON",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, "input": "Reply with exactly: PONG_RESP_SYNC"}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-02_basic_stream",
            description="Responses single-turn SSE stream",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "input": "Reply with exactly: PONG_RESP_STREAM"}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-04_utf8_emoji_code_stream",
            description="Responses UTF-8 Chinese, emoji, and code block stream",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "input": "用中文简短回复，包含一个🚀表情和一段3行Python hello代码块。"}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05_instructions_multiturn_stream",
            description="Responses instructions + multi-turn conversation stream",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "instructions": "You are a concise assistant. Always end replies with [END].",
                          "input": [
                              {"role": "user", "content": "My favorite color is teal."},
                              {"role": "assistant", "content": "Noted: your favorite color is teal. [END]"},
                              {"role": "user", "content": "What is my favorite color?"},
                          ]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05b_developer_role_sync",
            description="Responses developer role compatibility (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "input": [
                              {"role": "developer", "content": "Always answer in uppercase."},
                              {"role": "user", "content": "Say hello."},
                          ]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05b_string_input_sync",
            description="Responses plain string input with instructions (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "instructions": "Reply in one short sentence.",
                          "input": "What is the capital of Zhejiang?"}))

        # S2: s2_thinking
        r_think = self.record_one(protocol=p, category="s2_thinking", case_id="S2-01a_default_thinking_sync",
            description="Responses default thinking (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "input": "Compute 17 * 23 and give the result."})
        out.append(r_think)
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-01b_default_thinking_stream",
            description="Responses default thinking (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "input": "Compute 19 * 29 and give the result."}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02a_effort_none_sync",
            description="Responses reasoning.effort=none (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 256,
                          "reasoning": {"effort": "none"},
                          "input": "What is 7 * 8? Reply with number only."}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02_effort_none_stream",
            description="Responses reasoning.effort=none (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 256,
                          "reasoning": {"effort": "none"},
                          "input": "What is 7 * 8? Reply with number only."}))
        for eff in ("minimal", "low", "medium", "high", "xhigh"):
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id=f"S2-02_effort_{eff}_stream",
                description=f"Responses reasoning.effort={eff} gradient probe (stream)",
                request_body={"model": M, "stream": True, "max_output_tokens": MT,
                              "reasoning": {"effort": eff}, "input": REASONING_PROMPT}))
        rs_items: list[dict[str, Any]] = []
        ans_text = "17 * 23 = 391."
        if r_think.get("ok") and not r_think.get("dry_run"):
            jb = (r_think["scenario"].get("response") or {}).get("json_body") or {}
            for item in jb.get("output") or []:
                if item.get("type") == "reasoning":
                    rs_items.append(item)
                elif item.get("type") == "message":
                    parts = [c.get("text", "") for c in (item.get("content") or []) if c.get("text")]
                    if parts:
                        ans_text = "".join(parts)
        hist_with_rs: list[dict[str, Any]] = [{"role": "user", "content": "Compute 17 * 23 and give the result."}]
        if rs_items:
            hist_with_rs.extend(rs_items)
        else:
            hist_with_rs.append({"type": "reasoning", "summary": [{"type": "summary_text", "text": "17*23=391"}]})
        hist_with_rs.append({"role": "assistant", "content": ans_text})
        hist_with_rs.append({"role": "user", "content": "Now add 9 to that result."})
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04a_history_with_real_signature",
            description="Responses multi-turn history carrying prior reasoning output item",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, "input": hist_with_rs}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04b_history_without_reasoning_content",
            description="Responses multi-turn history omitting prior reasoning item",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "input": [
                              {"role": "user", "content": "Compute 17 * 23 and give the result."},
                              {"role": "assistant", "content": ans_text},
                              {"role": "user", "content": "Now add 9 to that result."},
                          ]}))

        # S3: s3_tools
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-01a_single_tool_sync",
            description="Responses single tool call (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, "tools": [weather], "tool_choice": "auto",
                          "input": "Check weather in Shanghai using get_weather."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-01b_single_tool_stream",
            description="Responses single tool call (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather], "tool_choice": "auto",
                          "input": "Check weather in Beijing using get_weather."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-02_empty_args_tool_stream",
            description="Responses zero-argument tool call (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [srv_time], "tool_choice": "auto",
                          "input": "Call get_server_time to check current UTC time."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-03_text_and_tool_mixed_stream",
            description="Responses mixed text + tool call (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather], "tool_choice": "auto",
                          "input": "First briefly explain that you will check Hangzhou weather, then call get_weather for Hangzhou."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-03_parallel_tools_sync",
            description="Responses parallel multiple tool calls (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, "tools": [weather, stock],
                          "parallel_tool_calls": True,
                          "input": "In one step, call get_weather for Tokyo and get_stock_price for AAPL."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-04_parallel_tools_stream",
            description="Responses parallel multiple tool calls (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather, stock],
                          "parallel_tool_calls": True,
                          "input": "In one step, call get_weather for Shenzhen and get_stock_price for AAPL."}))
        r_t1 = self.record_one(protocol=p, category="s3_tools", case_id="S3-05_r1_tool_call",
            description="Responses multi-turn tool loop R1: function_call",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, "tools": [weather],
                          "input": "What is the weather in Hangzhou?"})
        out.append(r_t1)
        cid, cargs = "call_resp_hz_01", '{"city": "Hangzhou"}'
        if r_t1.get("ok") and not r_t1.get("dry_run"):
            jb = (r_t1["scenario"].get("response") or {}).get("json_body") or {}
            for item in jb.get("output") or []:
                if item.get("type") == "function_call":
                    cid = item.get("call_id") or cid
                    cargs = item.get("arguments") or cargs
                    break
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-05_r2_tool_output_stream",
            description="Responses multi-turn tool loop R2: function_call_output stream",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather],
                          "input": [
                              {"role": "user", "content": "What is the weather in Hangzhou?"},
                              {"type": "function_call", "call_id": cid, "name": "get_weather", "arguments": cargs},
                              {"type": "function_call_output", "call_id": cid, "output": '{"city":"Hangzhou","temp_c":22,"condition":"sunny"}'},
                          ]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06a_tool_choice_none",
            description="Responses tool_choice=none",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather], "tool_choice": "none",
                          "input": "What is the weather in Hangzhou?"}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06b_tool_choice_auto",
            description="Responses tool_choice=auto",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather], "tool_choice": "auto",
                          "input": "Say hello briefly without checking weather."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06c_tool_choice_required",
            description="Responses tool_choice=required",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather], "tool_choice": "required",
                          "input": "Hello! Tell me about Hangzhou."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06d_tool_choice_named",
            description="Responses tool_choice named function",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [weather, stock],
                          "tool_choice": {"type": "function", "name": "get_weather"},
                          "input": "Mention Chengdu."}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-08a_thinking_disabled_tool_required_sync",
            description="Responses reasoning.effort=none + tool_choice=required (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 256,
                          "reasoning": {"effort": "none"}, "tools": [weather], "tool_choice": "required",
                          "input": "What is the weather in Hangzhou right now?"}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-08b_thinking_enabled_tool_required_stream",
            description="Responses reasoning.effort=high + tool_choice=required (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": max(MT, 1024),
                          "reasoning": {"effort": "high"}, "tools": [weather], "tool_choice": "required",
                          "input": "What is the weather in Hangzhou right now?"}))

        # S4: s4_limits_structured
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-01a_thinking_truncation_sync",
            description="Responses max_output_tokens=20 truncation during thinking (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 20,
                          "input": "Explain quantum entanglement step by step."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-01_max_tokens_truncation_stream",
            description="Responses max_output_tokens=20 truncation (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 20,
                          "input": "Write a detailed essay on distributed consensus algorithms."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-02_content_truncation_stream",
            description="Responses reasoning.effort=none + max_output_tokens=16 content truncation",
            request_body={"model": M, "stream": True, "max_output_tokens": 16, "reasoning": {"effort": "none"},
                          "input": "Count from 1 to 100 separated by commas."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-03_stop_probe_stream",
            description="Responses stop probe (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, **nt,
                          "stop": ["STOP_HERE"],
                          "input": "Output exactly: ALPHA BETA STOP_HERE GAMMA DELTA"}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04a_json_object_sync",
            description="Responses text.format json_object (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "text": {"format": {"type": "json_object"}},
                          "input": "Return a JSON object with keys status='ok' and value=42."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04b_json_object_stream",
            description="Responses text.format json_object (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "text": {"format": {"type": "json_object"}},
                          "input": "Return a JSON object with keys status='ok' and value=42."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04f_json_object_nothink_sync",
            description="Responses json_object with effort=none (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 256,
                          "reasoning": {"effort": "none"}, "text": {"format": {"type": "json_object"}},
                          "input": "Return a JSON object with keys status='ok' and value=42."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04a_json_schema_nothink_sync",
            description="Responses strict json_schema with effort=none (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 256, "reasoning": {"effort": "none"},
                          "text": {"format": {"type": "json_schema", "name": "verdict_schema", "strict": True, "schema": VERDICT_SCHEMA}},
                          "input": "Evaluate whether 2+2=4 and return JSON matching the schema."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04b_json_schema_nothink_stream",
            description="Responses strict json_schema with effort=none (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 256, "reasoning": {"effort": "none"},
                          "text": {"format": {"type": "json_schema", "name": "verdict_schema", "strict": True, "schema": VERDICT_SCHEMA}},
                          "input": "Evaluate whether 2+2=4 and return JSON matching the schema."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04c_json_schema_default_think_stream",
            description="Responses strict json_schema under default thinking (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": max(MT, 1024),
                          "text": {"format": {"type": "json_schema", "name": "verdict_schema", "strict": True, "schema": VERDICT_SCHEMA}},
                          "input": "Evaluate whether 2+2=4 and return JSON matching the schema."}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-05a_store_false",
            description="Responses store=false stateless request",
            request_body={"model": M, "stream": False, "store": False, "max_output_tokens": MT, **nt,
                          "input": "Reply with exactly: STATELESS_OK"}))
        r_store = self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-05b_r1_store_true",
            description="Responses store=true Turn 1",
            request_body={"model": M, "stream": False, "store": True, "max_output_tokens": MT, **nt,
                          "input": "Remember the secret token: DELTA_7788. Reply OK."})
        out.append(r_store)
        prev_id = "resp_fallback_id"
        if r_store.get("ok") and not r_store.get("dry_run"):
            jb = (r_store["scenario"].get("response") or {}).get("json_body") or {}
            prev_id = jb.get("id") or prev_id
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-05b_r2_previous_response_id",
            description="Responses previous_response_id stateful Turn 2",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, **nt,
                          "previous_response_id": prev_id,
                          "input": "What secret token did I ask you to remember?"}))

        # S5: s5_cache
        st = self.cfg.salt_tag
        c_sync = build_cache_corpus(f"{self.cfg.suite}-resp-sync-{st}")
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01a_cache_cold_sync",
            description="Responses prefix cache cold turn (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, **nt,
                          "instructions": c_sync, "input": "What is the GOLDEN_FACT_CODE?"}))
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01b_cache_control_warm_sync",
            description="Responses prefix cache warm turn (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, **nt,
                          "instructions": c_sync, "input": "Repeat the GOLDEN_FACT_CODE only."}))
        c_str = build_cache_corpus(f"{self.cfg.suite}-resp-stream-{st}")
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01c_cache_cold_stream",
            description="Responses prefix cache cold turn (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, **nt,
                          "instructions": c_str, "input": "What is the GOLDEN_FACT_CODE?"}))
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01c_cache_warm_stream",
            description="Responses prefix cache warm turn (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, **nt,
                          "instructions": c_str, "input": "Repeat the GOLDEN_FACT_CODE only."}))
        c_inc = build_cache_corpus(f"{self.cfg.suite}-resp-inc-{st}")
        i1 = [{"role": "user", "content": "Turn 1: What is the GOLDEN_FACT_CODE?"}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn1",
            description="Responses incremental prefix cache Turn 1",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, **nt, "instructions": c_inc, "input": i1}))
        i2 = i1 + [{"role": "assistant", "content": f"MOCK_CACHE_{self.cfg.suite}-resp-inc-{st}"},
                   {"role": "user", "content": "Turn 2: How many sections are in the reference manual?"}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn2",
            description="Responses incremental prefix cache Turn 2",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, **nt, "instructions": c_inc, "input": i2}))
        i3 = i2 + [{"role": "assistant", "content": "There are 90 sections."},
                   {"role": "user", "content": "Turn 3: Confirm both GOLDEN_FACT_CODE and section count concisely."}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn3",
            description="Responses incremental prefix cache Turn 3",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, **nt, "instructions": c_inc, "input": i3}))

        # S6: s6_multimodal
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-01a_image_base64_sync",
            description="Responses single base64 PNG image (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Name the colors in this 64x64 image briefly."},
                              {"type": "input_image", "image_url": IMG1_URI},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-01b_image_base64_stream",
            description="Responses single base64 PNG image (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Name the colors in this 64x64 image briefly."},
                              {"type": "input_image", "image_url": IMG1_URI},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_image_url_sync",
            description="Responses remote image URL (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Briefly describe what is in this image."},
                              {"type": "input_image", "image_url": self.cfg.public_img_url},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_image_url_stream",
            description="Responses remote image URL (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Briefly describe what is in this image."},
                              {"type": "input_image", "image_url": self.cfg.public_img_url},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-03_image_url_404",
            description="Responses unreachable 404 image URL probe",
            request_body={"model": M, "stream": False, "max_output_tokens": 256,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Describe this image."},
                              {"type": "input_image", "image_url": self.cfg.missing_img_url},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04a_multi_image_sync",
            description="Responses dual base64 PNG multi-image (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Compare the colors of these two 64x64 images briefly."},
                              {"type": "input_image", "image_url": IMG1_URI},
                              {"type": "input_image", "image_url": IMG2_URI},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_multi_image_stream",
            description="Responses dual base64 PNG multi-image (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT,
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Compare the colors of these two 64x64 images briefly."},
                              {"type": "input_image", "image_url": IMG1_URI},
                              {"type": "input_image", "image_url": IMG2_URI},
                          ]}]}))
        tool_img_input = [
            {"role": "user", "content": "Take a screenshot and describe its colors."},
            {"type": "function_call", "call_id": "call_resp_img_01", "name": "capture_screen", "arguments": "{}"},
            {"type": "function_call_output", "call_id": "call_resp_img_01", "output": [
                {"type": "input_text", "text": "Screenshot captured:"},
                {"type": "input_image", "image_url": IMG1_URI},
            ]},
        ]
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04b_tool_output_image",
            description="Responses function_call_output containing base64 image (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": MT, "tools": [capture], "input": tool_img_input}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04_tool_result_image_stream",
            description="Responses function_call_output containing base64 image (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "tools": [capture], "input": tool_img_input}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-05a_base64_effort_none_sync",
            description="Responses single base64 image + reasoning.effort=none (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 256, "reasoning": {"effort": "none"},
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "List the main colors in this 64x64 image briefly."},
                              {"type": "input_image", "image_url": IMG1_URI},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-05b_base64_effort_high_stream",
            description="Responses single base64 image + reasoning.effort=high (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": MT, "reasoning": {"effort": "high"},
                          "input": [{"role": "user", "content": [
                              {"type": "input_text", "text": "Describe the quadrant color layout of this 64x64 image concisely."},
                              {"type": "input_image", "image_url": IMG1_URI},
                          ]}]}))

        # S7: s7_errors_edge
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01a_context_overflow_sync",
            description="Responses max_output_tokens=300000 overflow (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 300000, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01b_context_overflow_stream",
            description="Responses max_output_tokens=300000 overflow (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 300000, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01_nonexistent_model",
            description="Responses nonexistent model (sync)", model="nonexistent-diag-model-xyz",
            request_body={"model": "nonexistent-diag-model-xyz", "stream": False, "max_output_tokens": 32, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02b_nonexistent_model_stream",
            description="Responses nonexistent model (stream)", model="nonexistent-diag-model-xyz",
            request_body={"model": "nonexistent-diag-model-xyz", "stream": True, "max_output_tokens": 32, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02_invalid_temperature",
            description="Responses temperature=99.0 validation (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 32, "temperature": 99.0, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03b_invalid_temperature_stream",
            description="Responses temperature=99.0 validation (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 32, "temperature": 99.0, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03c_invalid_reasoning_effort_stream",
            description="Responses invalid reasoning.effort enum (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 32,
                          "reasoning": {"effort": "ultra_invalid_enum"}, "input": "Hi"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03_empty_input",
            description="Responses empty input array (sync)",
            request_body={"model": M, "stream": False, "max_output_tokens": 32, "input": []}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04b_empty_input_stream",
            description="Responses empty input array (stream)",
            request_body={"model": M, "stream": True, "max_output_tokens": 32, "input": []}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04c_orphan_function_call_output",
            description="Responses orphan function_call_output without prior function_call",
            request_body={"model": M, "stream": False, "max_output_tokens": 32,
                          "input": [{"type": "function_call_output", "call_id": "call_orphan_999", "output": '{"ok":true}'}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04a_malformed_json",
            description="Responses truncated malformed JSON body",
            raw_request_body=f'{{"model":"{M}","input":[{{"role":"user"'))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-05b_missing_required_input",
            description="Responses missing required input field",
            request_body={"model": M, "stream": False, "max_output_tokens": 32}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04c_wrong_content_type",
            description="Responses wrong Content-Type: text/plain",
            skip_default_headers=True, headers={"Content-Type": "text/plain"},
            raw_request_body="plain text body instead of json"))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-05_unknown_top_field",
            description="Responses unknown top-level field probe",
            request_body={"model": M, "stream": False, "max_output_tokens": 256, **nt,
                          "unknown_diag_extension_field": "probe_value_123", "input": "Reply OK"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06a_no_auth_header",
            description="Responses missing Authorization header (401)", api_key="",
            request_body={"model": M, "stream": False, "max_output_tokens": 32, "input": "Reply OK"}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06b_invalid_auth_header",
            description="Responses invalid API key probe (401)", api_key="sk-invalid-probe-token",
            request_body={"model": M, "stream": False, "max_output_tokens": 32, "input": "Reply OK"}))
        return [r for r in out if not r.get("skipped")]

    def run_message(self) -> list[dict[str, Any]]:
        out: list[dict[str, Any]] = []
        p = "message"
        M = self.cfg.model
        MT = self.cfg.max_tokens
        nt = self._nothink_msg_opt()
        weather, stock, srv_time, capture = extract_tool_defs(p)

        # S1: s1_basic
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-01_basic_sync",
            description="Anthropic single-turn sync JSON",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [{"role": "user", "content": "Reply with exactly: PONG_ANTH_SYNC"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-02_basic_stream",
            description="Anthropic single-turn SSE stream",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "messages": [{"role": "user", "content": "Reply with exactly: PONG_ANTH_STREAM"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-04_utf8_emoji_code_stream",
            description="Anthropic UTF-8 Chinese, emoji, and code block stream",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "messages": [{"role": "user", "content": "用中文简短回复，包含一个🚀表情和一段3行Python hello代码块。"}]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05_instructions_multiturn_stream",
            description="Anthropic system prompt + multi-turn stream",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "system": "You are a concise assistant. Always end replies with [END].",
                          "messages": [
                              {"role": "user", "content": "My favorite color is teal."},
                              {"role": "assistant", "content": "Noted: your favorite color is teal. [END]"},
                              {"role": "user", "content": "What is my favorite color?"},
                          ]}))
        out.append(self.record_one(protocol=p, category="s1_basic", case_id="S1-05_system_blocks_sync",
            description="Anthropic structured system blocks (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "system": [{"type": "text", "text": "You are concise. Reply in 1 word."}],
                          "messages": [{"role": "user", "content": "What is 2+2?"}]}))

        # S2: s2_thinking
        r_think = self.record_one(protocol=p, category="s2_thinking", case_id="S2-01a_default_thinking_sync",
            description="Anthropic default thinking (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [{"role": "user", "content": "Compute 17 * 23 and give the result."}]})
        out.append(r_think)
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-01b_default_thinking_stream",
            description="Anthropic default thinking (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "messages": [{"role": "user", "content": "Compute 19 * 29 and give the result."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02a_thinking_disabled_sync",
            description="Anthropic thinking.type=disabled (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02b_thinking_disabled_stream",
            description="Anthropic thinking.type=disabled (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02e_output_config_effort_none",
            description="Anthropic output_config.effort=none probe",
            request_body={"model": M, "stream": True, "max_tokens": 256, "output_config": {"effort": "none"},
                          "messages": [{"role": "user", "content": "What is 7 * 8? Reply with number only."}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02b_thinking_enabled_budget_stream",
            description="Anthropic thinking.type=enabled + budget_tokens=1024 (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 2048,
                          "thinking": {"type": "enabled", "budget_tokens": 1024},
                          "messages": [{"role": "user", "content": REASONING_PROMPT}]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-02d_thinking_adaptive_effort_high",
            description="Anthropic thinking.type=adaptive + output_config.effort=high probe",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "thinking": {"type": "adaptive"}, "output_config": {"effort": "high"},
                          "messages": [{"role": "user", "content": REASONING_PROMPT}]}))
        for eff in ("minimal", "low", "medium", "high", "xhigh"):
            out.append(self.record_one(protocol=p, category="s2_thinking", case_id=f"S2-02_effort_{eff}_stream",
                description=f"Anthropic output_config.effort={eff} gradient probe (stream)",
                request_body={"model": M, "stream": True, "max_tokens": MT,
                              "output_config": {"effort": eff},
                              "messages": [{"role": "user", "content": REASONING_PROMPT}]}))
        th_text, th_sig, ans_text = "17 * 23 = 391.", "sig_fallback", "17 * 23 = 391."
        if r_think.get("ok") and not r_think.get("dry_run"):
            jb = (r_think["scenario"].get("response") or {}).get("json_body") or {}
            for blk in jb.get("content") or []:
                if blk.get("type") == "thinking":
                    th_text = blk.get("thinking") or th_text
                    th_sig = blk.get("signature") or th_sig
                elif blk.get("type") == "text" and blk.get("text"):
                    ans_text = blk["text"]
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04a_history_with_real_signature",
            description="Anthropic multi-turn history with thinking + real signature block",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [
                              {"role": "user", "content": "Compute 17 * 23 and give the result."},
                              {"role": "assistant", "content": [
                                  {"type": "thinking", "thinking": th_text, "signature": th_sig},
                                  {"type": "text", "text": ans_text},
                              ]},
                              {"role": "user", "content": "Now add 9 to that result."},
                          ]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04b_history_missing_signature",
            description="Anthropic multi-turn history with thinking block missing signature",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [
                              {"role": "user", "content": "Compute 17 * 23 and give the result."},
                              {"role": "assistant", "content": [
                                  {"type": "thinking", "thinking": th_text},
                                  {"type": "text", "text": ans_text},
                              ]},
                              {"role": "user", "content": "Now add 9 to that result."},
                          ]}))
        out.append(self.record_one(protocol=p, category="s2_thinking", case_id="S2-04b_history_without_reasoning_content",
            description="Anthropic multi-turn history omitting prior thinking block",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [
                              {"role": "user", "content": "Compute 17 * 23 and give the result."},
                              {"role": "assistant", "content": [{"type": "text", "text": ans_text}]},
                              {"role": "user", "content": "Now add 9 to that result."},
                          ]}))

        # S3: s3_tools
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-01a_single_tool_sync",
            description="Anthropic single tool call (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, "tools": [weather], "tool_choice": {"type": "auto"},
                          "messages": [{"role": "user", "content": "Check weather in Shanghai using get_weather."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-01b_single_tool_stream",
            description="Anthropic single tool call (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather], "tool_choice": {"type": "auto"},
                          "messages": [{"role": "user", "content": "Check weather in Beijing using get_weather."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-02_empty_args_tool_stream",
            description="Anthropic zero-argument tool call (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [srv_time], "tool_choice": {"type": "auto"},
                          "messages": [{"role": "user", "content": "Call get_server_time to check current UTC time."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-03_text_and_tool_mixed_stream",
            description="Anthropic mixed text + tool_use (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather], "tool_choice": {"type": "auto"},
                          "messages": [{"role": "user", "content": "First briefly explain that you will check Hangzhou weather, then call get_weather for Hangzhou."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-03_parallel_tools_sync",
            description="Anthropic parallel multiple tool calls (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, "tools": [weather, stock],
                          "messages": [{"role": "user", "content": "In one step, call get_weather for Tokyo and get_stock_price for AAPL."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-04_parallel_tools_stream",
            description="Anthropic parallel multiple tool calls (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather, stock],
                          "messages": [{"role": "user", "content": "In one step, call get_weather for Shenzhen and get_stock_price for AAPL."}]}))
        r_t1 = self.record_one(protocol=p, category="s3_tools", case_id="S3-05_r1_tool_call",
            description="Anthropic multi-turn tool loop R1: tool_use",
            request_body={"model": M, "stream": False, "max_tokens": MT, "tools": [weather],
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou?"}]})
        out.append(r_t1)
        tid, tinp = "toolu_hz_01", {"city": "Hangzhou"}
        if r_t1.get("ok") and not r_t1.get("dry_run"):
            jb = (r_t1["scenario"].get("response") or {}).get("json_body") or {}
            for blk in jb.get("content") or []:
                if blk.get("type") == "tool_use":
                    tid = blk.get("id") or tid
                    tinp = blk.get("input") if isinstance(blk.get("input"), dict) else tinp
                    break
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-05_r2_tool_output_stream",
            description="Anthropic multi-turn tool loop R2: tool_result stream",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather],
                          "messages": [
                              {"role": "user", "content": "What is the weather in Hangzhou?"},
                              {"role": "assistant", "content": [{"type": "tool_use", "id": tid, "name": "get_weather", "input": tinp}]},
                              {"role": "user", "content": [{"type": "tool_result", "tool_use_id": tid, "content": '{"city":"Hangzhou","temp_c":22,"condition":"sunny"}'}]},
                          ]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06a_tool_choice_none",
            description="Anthropic tool_choice=none",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather], "tool_choice": {"type": "none"},
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou?"}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06b_tool_choice_auto",
            description="Anthropic tool_choice=auto",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather], "tool_choice": {"type": "auto"},
                          "messages": [{"role": "user", "content": "Say hello briefly without checking weather."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06c_tool_choice_required",
            description="Anthropic tool_choice=any forces a tool call",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather], "tool_choice": {"type": "any"},
                          "messages": [{"role": "user", "content": "Hello! Tell me about Hangzhou."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-06d_tool_choice_named",
            description="Anthropic tool_choice=tool forces get_weather",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [weather, stock],
                          "tool_choice": {"type": "tool", "name": "get_weather"},
                          "messages": [{"role": "user", "content": "Mention Chengdu."}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-08a_thinking_disabled_tool_required_sync",
            description="Anthropic thinking.type=disabled + tool_choice=any (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256,
                          "thinking": {"type": "disabled"}, "tools": [weather], "tool_choice": {"type": "any"},
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou right now?"}]}))
        out.append(self.record_one(protocol=p, category="s3_tools", case_id="S3-08b_thinking_enabled_tool_required_stream",
            description="Anthropic thinking.type=enabled (budget 1024) + tool_choice=any (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 2048,
                          "thinking": {"type": "enabled", "budget_tokens": 1024},
                          "tools": [weather], "tool_choice": {"type": "any"},
                          "messages": [{"role": "user", "content": "What is the weather in Hangzhou right now?"}]}))

        # S4: s4_limits_structured
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-01a_thinking_truncation_sync",
            description="Anthropic max_tokens=20 truncation during thinking (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 20,
                          "messages": [{"role": "user", "content": "Explain quantum entanglement step by step."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-01_max_tokens_truncation_stream",
            description="Anthropic max_tokens=20 truncation (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 20,
                          "messages": [{"role": "user", "content": "Write a detailed essay on distributed consensus algorithms."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-02_content_truncation_stream",
            description="Anthropic thinking disabled + max_tokens=16 content truncation",
            request_body={"model": M, "stream": True, "max_tokens": 16, "thinking": {"type": "disabled"},
                          "messages": [{"role": "user", "content": "Count from 1 to 100 separated by commas."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-03_stop_probe_stream",
            description="Anthropic stop_sequences probe (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **nt,
                          "stop_sequences": ["STOP_HERE"],
                          "messages": [{"role": "user", "content": "Output exactly: ALPHA BETA STOP_HERE GAMMA DELTA"}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04a_json_schema_nothink_sync",
            description="Anthropic output_config.format json_schema with thinking disabled (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "output_config": {"format": {"type": "json_schema", "schema": VERDICT_SCHEMA}},
                          "messages": [{"role": "user", "content": "Evaluate whether 2+2=4 and return JSON matching the schema."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04b_json_schema_nothink_stream",
            description="Anthropic output_config.format json_schema with thinking disabled (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "output_config": {"format": {"type": "json_schema", "schema": VERDICT_SCHEMA}},
                          "messages": [{"role": "user", "content": "Evaluate whether 2+2=4 and return JSON matching the schema."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-04c_json_schema_default_think_stream",
            description="Anthropic output_config.format json_schema under default thinking (stream)",
            request_body={"model": M, "stream": True, "max_tokens": max(MT, 1024),
                          "output_config": {"format": {"type": "json_schema", "schema": VERDICT_SCHEMA}},
                          "messages": [{"role": "user", "content": "Evaluate whether 2+2=4 and return JSON matching the schema."}]}))
        out.append(self.record_one(protocol=p, category="s4_limits_structured", case_id="S4-05_sampling_top_k_metadata",
            description="Anthropic top_k and metadata sampling parameters",
            request_body={"model": M, "stream": False, "max_tokens": 512, **nt,
                          "temperature": 0.3, "top_k": 20, "metadata": {"user_id": "mock-llm-test"},
                          "messages": [{"role": "user", "content": "Reply with one word: hello"}]}))

        # S5: s5_cache
        st = self.cfg.salt_tag
        c_sync = build_cache_corpus(f"{self.cfg.suite}-anth-sync-{st}")
        sys_sync = [{"type": "text", "text": c_sync, "cache_control": {"type": "ephemeral"}}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01a_cache_cold_sync",
            description="Anthropic cache_control cold turn (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **nt,
                          "system": sys_sync, "messages": [{"role": "user", "content": "What is the GOLDEN_FACT_CODE?"}]}))
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01b_cache_control_warm_sync",
            description="Anthropic cache_control warm turn (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, **nt,
                          "system": sys_sync, "messages": [{"role": "user", "content": "Repeat the GOLDEN_FACT_CODE only."}]}))
        c_str = build_cache_corpus(f"{self.cfg.suite}-anth-stream-{st}")
        sys_str = [{"type": "text", "text": c_str, "cache_control": {"type": "ephemeral"}}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01c_cache_cold_stream",
            description="Anthropic cache_control cold turn (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **nt,
                          "system": sys_str, "messages": [{"role": "user", "content": "What is the GOLDEN_FACT_CODE?"}]}))
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-01c_cache_warm_stream",
            description="Anthropic cache_control warm turn (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, **nt,
                          "system": sys_str, "messages": [{"role": "user", "content": "Repeat the GOLDEN_FACT_CODE only."}]}))
        c_inc = build_cache_corpus(f"{self.cfg.suite}-anth-inc-{st}")
        sys_inc = [{"type": "text", "text": c_inc, "cache_control": {"type": "ephemeral"}}]
        m1 = [{"role": "user", "content": "Turn 1: What is the GOLDEN_FACT_CODE?"}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn1",
            description="Anthropic incremental prefix cache Turn 1",
            request_body={"model": M, "stream": False, "max_tokens": MT, **nt, "system": sys_inc, "messages": m1}))
        m2 = m1 + [{"role": "assistant", "content": f"MOCK_CACHE_{self.cfg.suite}-anth-inc-{st}"},
                   {"role": "user", "content": "Turn 2: How many sections are in the reference manual?"}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn2",
            description="Anthropic incremental prefix cache Turn 2",
            request_body={"model": M, "stream": False, "max_tokens": MT, **nt, "system": sys_inc, "messages": m2}))
        m3 = m2 + [{"role": "assistant", "content": "There are 90 sections."},
                   {"role": "user", "content": "Turn 3: Confirm both GOLDEN_FACT_CODE and section count concisely."}]
        out.append(self.record_one(protocol=p, category="s5_cache", case_id="S5-02_inc_turn3",
            description="Anthropic incremental prefix cache Turn 3",
            request_body={"model": M, "stream": False, "max_tokens": MT, **nt, "system": sys_inc, "messages": m3}))

        # S6: s6_multimodal
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-01a_image_base64_sync",
            description="Anthropic single base64 PNG image (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Name the colors in this 64x64 image briefly."},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-01b_image_base64_stream",
            description="Anthropic single base64 PNG image (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Name the colors in this 64x64 image briefly."},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_image_url_sync",
            description="Anthropic remote image URL (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Briefly describe what is in this image."},
                              {"type": "image", "source": {"type": "url", "url": self.cfg.public_img_url}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_image_url_stream",
            description="Anthropic remote image URL (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Briefly describe what is in this image."},
                              {"type": "image", "source": {"type": "url", "url": self.cfg.public_img_url}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-03_image_url_404",
            description="Anthropic unreachable 404 image URL probe",
            request_body={"model": M, "stream": False, "max_tokens": 256,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Describe this image."},
                              {"type": "image", "source": {"type": "url", "url": self.cfg.missing_img_url}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04a_multi_image_sync",
            description="Anthropic dual base64 PNG multi-image (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Compare the colors in these two 64x64 images briefly."},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG2_B64}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-02_multi_image_stream",
            description="Anthropic dual base64 PNG multi-image (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT,
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Compare the colors in these two 64x64 images briefly."},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG2_B64}},
                          ]}]}))
        tool_img_msgs = [
            {"role": "user", "content": "Take a screenshot and describe its colors."},
            {"role": "assistant", "content": [{"type": "tool_use", "id": "toolu_img_01", "name": "capture_screen", "input": {}}]},
            {"role": "user", "content": [{
                "type": "tool_result", "tool_use_id": "toolu_img_01",
                "content": [
                    {"type": "text", "text": "Screenshot captured:"},
                    {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                ],
            }]},
        ]
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04b_tool_output_image",
            description="Anthropic tool_result containing base64 image (sync)",
            request_body={"model": M, "stream": False, "max_tokens": MT, "tools": [capture], "messages": tool_img_msgs}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-04_tool_result_image_stream",
            description="Anthropic tool_result containing base64 image (stream)",
            request_body={"model": M, "stream": True, "max_tokens": MT, "tools": [capture], "messages": tool_img_msgs}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-05a_base64_effort_none_sync",
            description="Anthropic single base64 image + thinking.type=disabled (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 256, "thinking": {"type": "disabled"},
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "List the main colors in this 64x64 image briefly."},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                          ]}]}))
        out.append(self.record_one(protocol=p, category="s6_multimodal", case_id="S6-05b_base64_effort_high_stream",
            description="Anthropic single base64 image + thinking budget_tokens=1024 (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 2048,
                          "thinking": {"type": "enabled", "budget_tokens": 1024},
                          "messages": [{"role": "user", "content": [
                              {"type": "text", "text": "Describe the quadrant color layout of this 64x64 image concisely."},
                              {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG1_B64}},
                          ]}]}))

        # S7: s7_errors_edge
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01a_context_overflow_sync",
            description="Anthropic max_tokens=300000 overflow (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 300000, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01b_context_overflow_stream",
            description="Anthropic max_tokens=300000 overflow (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 300000, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-01_nonexistent_model",
            description="Anthropic nonexistent model (sync)", model="nonexistent-diag-model-xyz",
            request_body={"model": "nonexistent-diag-model-xyz", "stream": False, "max_tokens": 32, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02b_nonexistent_model_stream",
            description="Anthropic nonexistent model (stream)", model="nonexistent-diag-model-xyz",
            request_body={"model": "nonexistent-diag-model-xyz", "stream": True, "max_tokens": 32, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02_invalid_temperature",
            description="Anthropic temperature=99.0 validation (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 32, "temperature": 99.0, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03b_invalid_temperature_stream",
            description="Anthropic temperature=99.0 validation (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 32, "temperature": 99.0, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-02_missing_max_tokens",
            description="Anthropic omitting required max_tokens field",
            request_body={"model": M, "stream": False, "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03c_invalid_reasoning_effort_stream",
            description="Anthropic invalid thinking.type enum (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 32, "thinking": {"type": "invalid_type"},
                          "messages": [{"role": "user", "content": "Hi"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-03_empty_input",
            description="Anthropic empty messages array (sync)",
            request_body={"model": M, "stream": False, "max_tokens": 32, "messages": []}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04b_empty_input_stream",
            description="Anthropic empty messages array (stream)",
            request_body={"model": M, "stream": True, "max_tokens": 32, "messages": []}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04c_orphan_function_call_output",
            description="Anthropic orphan tool_result without preceding tool_use",
            request_body={"model": M, "stream": False, "max_tokens": 32,
                          "messages": [{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "toolu_orphan_999", "content": '{"ok":true}'}]}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04a_malformed_json",
            description="Anthropic truncated malformed JSON body",
            raw_request_body=f'{{"model":"{M}","max_tokens":32,"messages":[{{"role":"user"'))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-05b_missing_required_input",
            description="Anthropic missing required messages field",
            request_body={"model": M, "stream": False, "max_tokens": 32}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-04c_wrong_content_type",
            description="Anthropic wrong Content-Type: text/plain",
            skip_default_headers=True, headers={"Content-Type": "text/plain", "anthropic-version": "2023-06-01"},
            raw_request_body="plain text body instead of json"))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-05_unknown_top_field",
            description="Anthropic unknown top-level extension field probe",
            request_body={"model": M, "stream": False, "max_tokens": 256, **nt,
                          "unknown_diag_extension_field": "probe_value_123",
                          "messages": [{"role": "user", "content": "Reply OK"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06b_missing_anthropic_version",
            description="Anthropic omitting anthropic-version header",
            skip_default_headers=True, headers={"Content-Type": "application/json"},
            request_body={"model": M, "stream": False, "max_tokens": 256, **nt,
                          "messages": [{"role": "user", "content": "Reply OK"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06a_no_auth_header",
            description="Anthropic missing auth header (401)", api_key="",
            request_body={"model": M, "stream": False, "max_tokens": 32, "messages": [{"role": "user", "content": "Reply OK"}]}))
        out.append(self.record_one(protocol=p, category="s7_errors_edge", case_id="S7-06b_invalid_auth_header",
            description="Anthropic invalid API key probe (401)", api_key="sk-invalid-probe-token",
            request_body={"model": M, "stream": False, "max_tokens": 32, "messages": [{"role": "user", "content": "Reply OK"}]}))

        # S8: s8_auxiliary
        if self.cfg.count_tokens_path:
            out.append(self.record_one(protocol=p, category="s8_auxiliary", case_id="S8-02_anthropic_count_tokens",
                description=f"Anthropic {self.cfg.count_tokens_path} token estimation probe",
                path=self.cfg.count_tokens_path,
                request_body={"model": M, "messages": [{"role": "user", "content": "Hello, count the tokens in this short sentence."}]}))
        return [r for r in out if not r.get("skipped")]

    def run(self) -> list[dict[str, Any]]:
        if not self.cfg.dry_run:
            try:
                self.client.request("POST", "/api/v1/suites", {
                    "id": self.cfg.suite,
                    "name": self.cfg.suite_title,
                    "description": f"{self.cfg.suite_title} ({self.cfg.model})",
                    "provider": self.cfg.provider,
                })
            except Exception as e:
                print(f"[WARN] suite upsert: {e}", flush=True)

        runners = {"chat": self.run_chat, "responses": self.run_responses, "message": self.run_message}
        active = [p for p in self.cfg.protocols if p in runners]
        all_results: list[dict[str, Any]] = []
        t0 = time.time()

        if self.cfg.dry_run or self.cfg.workers <= 1 or len(active) == 1:
            for p in active:
                res = runners[p]()
                all_results.extend(res)
                if not self.cfg.dry_run:
                    print(f"=== Protocol {p} finished: {len(res)} cases ===", flush=True)
        else:
            with concurrent.futures.ThreadPoolExecutor(max_workers=min(self.cfg.workers, len(active))) as ex:
                futs = {ex.submit(runners[p]): p for p in active}
                for fut in concurrent.futures.as_completed(futs):
                    p = futs[fut]
                    res = fut.result()
                    all_results.extend(res)
                    print(f"=== Protocol {p} finished: {len(res)} cases ===", flush=True)

        if self.cfg.dry_run:
            by_cat = defaultdict(Counter)
            for r in all_results:
                by_cat[r["category"]][r["protocol"]] += 1
            print(f"DRY-RUN plan for suite={self.cfg.suite} provider={self.cfg.provider} model={self.cfg.model}")
            print(f"  base_url={self.cfg.base_url} | protocols={active} | total={len(all_results)} cases")
            for p in active:
                print(f"  path[{p:9s}] = {self.cfg.paths[p]}")
            print("\n  Category breakdown:")
            for cat in ALL_CATEGORIES:
                if cat in by_cat:
                    c = by_cat[cat]
                    print(f"    {cat:22s}: total={sum(c.values()):2d} | chat={c['chat']:2d}, responses={c['responses']:2d}, message={c['message']:2d}")
            return all_results

        ok_cnt = sum(1 for r in all_results if r.get("ok"))
        fail_cnt = len(all_results) - ok_cnt
        print(f"\n=== RECORDING DONE in {time.time() - t0:.1f}s: total={len(all_results)}, ok={ok_cnt}, failed={fail_cnt} ===", flush=True)
        if fail_cnt:
            raise RuntimeError(f"{fail_cnt} recording request(s) failed")
        return all_results


# ---------------------------------------------------------------------------
# Closed-set assertion generator, SSOT direct auditor & 4xx note writer
# ---------------------------------------------------------------------------

def fmt_scalar(v: Any) -> str:
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        if isinstance(v, float) and v.is_integer():
            return str(int(v))
        return str(v)
    return str(v)


def is_nonempty(v: Any) -> bool:
    if v is None:
        return False
    if isinstance(v, str):
        return bool(v.strip())
    if isinstance(v, (list, dict)):
        return len(v) > 0
    return True


def lookup_json_path(obj: Any, path: str) -> list[Any]:
    """Evaluate Studio-compatible dot/bracket paths (e.g. choices[0].message, output[].type)."""
    tokens = re.findall(r"[^.\[\]]+|\[\d*\]", path)
    cur = [obj]
    for tok in tokens:
        nxt: list[Any] = []
        if tok == "[]":
            for item in cur:
                if isinstance(item, list):
                    nxt.extend(item)
        elif tok.startswith("[") and tok.endswith("]"):
            idx = int(tok[1:-1])
            for item in cur:
                if isinstance(item, list) and 0 <= idx < len(item):
                    nxt.append(item[idx])
        else:
            for item in cur:
                if isinstance(item, dict) and tok in item:
                    nxt.append(item[tok])
        cur = nxt
        if not cur:
            break
    return cur


def _frame_field(frame: dict[str, Any], lower_name: str, upper_name: str) -> Any:
    return frame.get(lower_name) if lower_name in frame else frame.get(upper_name)


def parse_frame_jsons(frames: list[dict[str, Any]]) -> list[dict[str, Any]]:
    out: list[dict[str, Any]] = []
    for f in frames or []:
        data = _frame_field(f, "data", "Data") or ""
        if isinstance(data, str) and data.strip() and data.strip() != "[DONE]":
            try:
                parsed = json.loads(data)
                if isinstance(parsed, dict):
                    out.append(parsed)
            except Exception:
                pass
    return out


def sse_event_present(frames: list[dict[str, Any]], target: str) -> bool:
    for f in frames or []:
        ev = _frame_field(f, "event", "Event") or ""
        if ev == target:
            return True
        data = _frame_field(f, "data", "Data") or ""
        if isinstance(data, str) and data.strip() and data.strip() != "[DONE]":
            try:
                obj = json.loads(data)
                if isinstance(obj, dict) and (obj.get("type") == target or obj.get("object") == target):
                    return True
            except Exception:
                pass
    return False


def has_sse_terminator(frames: list[dict[str, Any]]) -> bool:
    for f in frames or []:
        data = (_frame_field(f, "data", "Data") or "").strip()
        ev = (_frame_field(f, "event", "Event") or "").strip()
        if data == "[DONE]" or ev in ("message_stop", "response.completed", "response.incomplete", "response.failed"):
            return True
        if data.startswith("{"):
            try:
                obj = json.loads(data)
                if isinstance(obj, dict) and obj.get("type") in ("message_stop", "response.completed", "response.incomplete", "response.failed"):
                    return True
            except Exception:
                pass
    return False


def has_sse_usage(frames: list[dict[str, Any]]) -> bool:
    for f in frames or []:
        if _frame_field(f, "is_usage", "IsUsage"):
            return True
        data = (_frame_field(f, "data", "Data") or "").strip()
        if data.startswith("{"):
            try:
                obj = json.loads(data)
            except Exception:
                continue
            if not isinstance(obj, dict):
                continue
            for u in (obj.get("usage"), (obj.get("response") or {}).get("usage") if isinstance(obj.get("response"), dict) else None,
                      (obj.get("message") or {}).get("usage") if isinstance(obj.get("message"), dict) else None):
                if isinstance(u, dict) and any(
                    isinstance(u.get(k), (int, float)) and u.get(k, 0) > 0
                    for k in ("prompt_tokens", "completion_tokens", "total_tokens", "input_tokens", "output_tokens")
                ):
                    return True
    return False


def build_assertions_and_note(label: str, sc: dict[str, Any]) -> tuple[list[dict[str, Any]], str]:
    resp = sc.get("response") or {}
    status = int(resp.get("status") or sc.get("status") or 0)
    wf = sc.get("wire_format") or "JSON"
    proto = sc.get("protocol") or "chat"
    cid = sc.get("case_id") or ""
    jb = resp.get("json_body")
    frames = resp.get("sse_frames") or []
    rb = resp.get("raw_body") or ""
    fjs = parse_frame_jsons(frames)

    assertions: list[dict[str, Any]] = []

    def add(atype: str, alabel: str, severity: str = "error", target: str = "", expected: str = ""):
        a: dict[str, Any] = {"id": f"a{len(assertions) + 1}", "type": atype, "label": alabel, "severity": severity}
        if target:
            a["target"] = target
        if expected:
            a["expected"] = expected
        assertions.append(a)

    add("status_eq", f"HTTP 状态码为 {status}", "error", expected=str(status))
    is_plain_text_nonjson = wf == "JSON" and jb is None and bool(rb.strip())
    if not is_plain_text_nonjson:
        add("wire_format_eq", f"响应格式为 {wf}", "error", expected=wf)

    note = ""

    # 4xx / 5xx responses
    if status >= 400:
        err_code, err_msg = "", ""
        if wf == "JSON" and isinstance(jb, dict):
            if isinstance(jb.get("error"), dict):
                add("json_path_exists", "包含 error 错误对象", "error", target="error")
                eo = jb["error"]
                if is_nonempty(eo.get("message")):
                    add("json_path_nonempty", "错误消息 error.message 非空", "error", target="error.message")
                    err_msg = str(eo["message"])
                if is_nonempty(eo.get("code")):
                    add("json_path_eq", "错误码 error.code 一致", "warn", target="error.code", expected=fmt_scalar(eo["code"]))
                    err_code = fmt_scalar(eo["code"])
                if is_nonempty(eo.get("type")):
                    add("json_path_eq", "错误类型 error.type 一致", "warn", target="error.type", expected=fmt_scalar(eo["type"]))
            else:
                if is_nonempty(jb.get("error")) and isinstance(jb.get("error"), str):
                    add("json_path_nonempty", "顶层 error 字段非空", "error", target="error")
                    err_msg = str(jb["error"])
                if is_nonempty(jb.get("message")):
                    add("json_path_nonempty", "顶层错误消息 message 非空", "error", target="message")
                    err_msg = str(jb["message"])
                if is_nonempty(jb.get("code")):
                    add("json_path_eq", "顶层错误码 code 一致", "warn", target="code", expected=fmt_scalar(jb["code"]))
                    err_code = fmt_scalar(jb["code"])
                if is_nonempty(jb.get("type")):
                    add("json_path_eq", "顶层错误类型 type 一致", "warn", target="type", expected=fmt_scalar(jb["type"]))
                if is_nonempty(jb.get("msg")):
                    add("json_path_nonempty", "顶层错误消息 msg 非空", "error", target="msg")
                    err_msg = err_msg or str(jb["msg"])
        elif wf == "SSE" and frames:
            if sse_event_present(frames, "error"):
                add("sse_event_exists", "包含 SSE error 事件", "error", target="error")
            if fjs and isinstance(fjs[0], dict):
                f0 = fjs[0]
                if isinstance(f0.get("error"), dict) and is_nonempty(f0["error"].get("message")):
                    add("json_path_nonempty", "SSE 错误帧 error.message 非空", "error", target="error.message")
                    err_msg = str(f0["error"]["message"])
                elif is_nonempty(f0.get("message")):
                    add("json_path_nonempty", "SSE 错误帧 message 非空", "error", target="message")
                    err_msg = str(f0["message"])
                if is_nonempty(f0.get("code")):
                    add("json_path_eq", "SSE 错误帧 code 一致", "warn", target="code", expected=fmt_scalar(f0["code"]))
                    err_code = fmt_scalar(f0["code"])
        elif rb.strip():
            err_msg = rb.strip()[:120]

        short_msg = err_msg.replace("\n", " ")[:130]
        if is_plain_text_nonjson:
            note = f"{label} {proto} 返回纯文本 HTTP {status}（{short_msg}）"
        else:
            code_part = f"code={err_code}，" if err_code else ""
            note = f"{label} {proto} 真实上游返回 HTTP {status}（{wf}，{code_part}{short_msg}）"
        return assertions, note

    # 2xx JSON responses (including HTTP 200 wrapper error envelopes like {"success": false, "code": 401})
    if wf == "JSON" and isinstance(jb, dict):
        if jb.get("success") is False and ("code" in jb or "msg" in jb):
            add("json_path_eq", "包装字段 success 为 false", "error", target="success", expected="false")
            if jb.get("code") is not None:
                add("json_path_eq", f"业务错误码 code 为 {jb['code']}", "error", target="code", expected=fmt_scalar(jb["code"]))
            if is_nonempty(jb.get("msg")):
                add("json_path_nonempty", "错误消息 msg 非空", "error", target="msg")
            note = f"{label} {proto} 返回 HTTP 200 业务错误包装（code={jb.get('code')}, success=false, {str(jb.get('msg', ''))[:100]}）"
            return assertions, note

        if proto == "chat":
            if cid == "S8-01a_list_models":
                if jb.get("object"):
                    add("json_path_eq", "对象类型为 list", "error", target="object", expected=fmt_scalar(jb["object"]))
                if is_nonempty(jb.get("data")):
                    add("json_path_nonempty", "模型列表 data 非空", "error", target="data")
            elif cid == "S8-01b_get_model":
                if is_nonempty(jb.get("id")):
                    add("json_path_nonempty", "模型 id 非空", "error", target="id")
                if jb.get("object"):
                    add("json_path_eq", "对象类型为 model", "warn", target="object", expected=fmt_scalar(jb["object"]))
            else:
                if lookup_json_path(jb, "choices[0].message"):
                    add("json_path_exists", "包含 choices[0].message", "error", target="choices[0].message")
                if jb.get("object"):
                    add("json_path_eq", "对象类型为 chat.completion", "warn", target="object", expected=fmt_scalar(jb["object"]))
                if any(is_nonempty(v) for v in lookup_json_path(jb, "choices[0].message.reasoning_content")):
                    add("json_path_nonempty", "包含思考内容 reasoning_content", "error", target="choices[0].message.reasoning_content")
                if any(is_nonempty(v) for v in lookup_json_path(jb, "choices[0].message.tool_calls")):
                    add("json_path_nonempty", "包含 tool_calls 工具调用", "error", target="choices[0].message.tool_calls")
                elif any(is_nonempty(v) for v in lookup_json_path(jb, "choices[0].message.content")):
                    add("json_path_nonempty", "回复正文 content 非空", "error", target="choices[0].message.content")
                if "usage" in jb and jb["usage"] is not None:
                    add("json_path_exists", "包含 usage 用量信息", "error", target="usage")
                if lookup_json_path(jb, "usage.prompt_tokens_details.cached_tokens"):
                    add("json_path_exists", "包含 cached_tokens 字段", "warn", target="usage.prompt_tokens_details.cached_tokens")
                if lookup_json_path(jb, "usage.completion_tokens_details.reasoning_tokens"):
                    add("json_path_exists", "包含 reasoning_tokens 统计", "warn", target="usage.completion_tokens_details.reasoning_tokens")
        elif proto == "responses":
            if jb.get("object"):
                add("json_path_eq", "对象类型为 response", "error", target="object", expected=fmt_scalar(jb["object"]))
            if is_nonempty(jb.get("output")):
                add("json_path_nonempty", "output 数组非空", "error", target="output")
            if is_nonempty(jb.get("status")):
                add("json_path_eq", f"响应状态为 {jb['status']}", "warn", target="status", expected=fmt_scalar(jb["status"]))
            out_types = [fmt_scalar(v) for v in lookup_json_path(jb, "output[].type")]
            if "function_call" in out_types:
                add("json_path_eq", "包含 function_call 工具调用项", "error", target="output[].type", expected="function_call")
            if "reasoning" in out_types:
                add("json_path_eq", "包含 reasoning 思考项", "warn", target="output[].type", expected="reasoning")
            if "usage" in jb and jb["usage"] is not None:
                add("json_path_exists", "包含 usage 用量信息", "error", target="usage")
        elif proto == "message":
            if cid == "S8-02_anthropic_count_tokens":
                if "input_tokens" in jb:
                    add("json_path_exists", "包含 input_tokens 计数", "error", target="input_tokens")
            else:
                if jb.get("type"):
                    add("json_path_eq", "消息类型为 message", "error", target="type", expected=fmt_scalar(jb["type"]))
                if is_nonempty(jb.get("content")):
                    add("json_path_nonempty", "content 数组非空", "error", target="content")
                if is_nonempty(jb.get("stop_reason")):
                    add("json_path_eq", f"停止原因为 {jb['stop_reason']}", "warn", target="stop_reason", expected=fmt_scalar(jb["stop_reason"]))
                blk_types = [fmt_scalar(v) for v in lookup_json_path(jb, "content[].type")]
                if "tool_use" in blk_types:
                    add("json_path_eq", "包含 tool_use 工具调用块", "error", target="content[].type", expected="tool_use")
                if "thinking" in blk_types:
                    add("json_path_eq", "包含 thinking 思考块", "warn", target="content[].type", expected="thinking")
                if "usage" in jb and jb["usage"] is not None:
                    add("json_path_exists", "包含 usage 用量信息", "error", target="usage")

        if cid in (
            "S7-01a_context_overflow_sync", "S7-02_invalid_temperature", "S7-02_missing_max_tokens",
            "S7-03_empty_input", "S7-05b_missing_required_input", "S7-06b_missing_anthropic_version",
            "S7-06b_cross_proto_thinking_field", "S7-04c_orphan_function_call_output", "S7-05_unknown_top_field",
        ):
            note = f"{label} {proto} 对该边界/负例容忍并返回 HTTP 200（{cid}）"
        return assertions, note

    # 2xx SSE responses
    if wf == "SSE" and frames:
        if proto == "chat":
            if sse_event_present(frames, "chat.completion.chunk"):
                add("sse_event_exists", "包含 chat.completion.chunk 分片", "error", target="chat.completion.chunk")
            if has_sse_terminator(frames):
                add("sse_has_terminator", "包含标准 SSE 终止帧", "error")
            if has_sse_usage(frames):
                req_b = (sc.get("request") or {}).get("body_json") or {}
                inc_u = isinstance(req_b, dict) and isinstance(req_b.get("stream_options"), dict) and req_b["stream_options"].get("include_usage")
                add("sse_has_usage", "包含流式 usage 统计", "error" if inc_u else "warn")
            has_tc = any(is_nonempty(v) for fj in fjs for v in lookup_json_path(fj, "choices[].delta.tool_calls"))
            has_rc = any(is_nonempty(v) for fj in fjs for v in lookup_json_path(fj, "choices[].delta.reasoning_content"))
            has_ct = any(is_nonempty(v) for fj in fjs for v in lookup_json_path(fj, "choices[].delta.content"))
            if has_tc:
                add("json_path_nonempty", "包含流式 tool_calls 增量", "error", target="choices[].delta.tool_calls")
            elif has_ct:
                add("json_path_nonempty", "包含流式 content 正文增量", "error", target="choices[].delta.content")
            if has_rc:
                add("json_path_nonempty", "包含流式 reasoning_content 思考增量", "warn", target="choices[].delta.reasoning_content")
        elif proto == "responses":
            if sse_event_present(frames, "response.failed"):
                add("sse_event_exists", "包含流内 response.failed 错误事件", "error", target="response.failed")
                if has_sse_terminator(frames):
                    add("sse_has_terminator", "包含流终结事件", "error")
                note = f"{label} Responses 流式下先回 HTTP 200 SSE，随后吐出 response.failed 流中报错（{cid}）"
            else:
                if sse_event_present(frames, "response.created"):
                    add("sse_event_exists", "包含 response.created 事件", "error", target="response.created")
                if sse_event_present(frames, "response.completed"):
                    add("sse_event_exists", "包含 response.completed 事件", "error", target="response.completed")
                elif sse_event_present(frames, "response.incomplete"):
                    add("sse_event_exists", "包含 response.incomplete 截断事件", "error", target="response.incomplete")
                if has_sse_terminator(frames):
                    add("sse_has_terminator", "包含标准 SSE 终止事件", "error")
                if has_sse_usage(frames):
                    add("sse_has_usage", "包含流式 usage 统计", "error")
                if any(fmt_scalar(v) == "function_call" for fj in fjs for v in lookup_json_path(fj, "item.type")):
                    add("json_path_eq", "包含 function_call 输出项", "error", target="item.type", expected="function_call")
        elif proto == "message":
            if sse_event_present(frames, "error") and not sse_event_present(frames, "message_stop"):
                add("sse_event_exists", "包含流内 error 错误事件", "error", target="error")
                note = f"{label} Anthropic 流式下先回 HTTP 200 SSE，随后吐出 error 流中报错（{cid}）"
            else:
                if sse_event_present(frames, "message_start"):
                    add("sse_event_exists", "包含 message_start 事件", "error", target="message_start")
                if sse_event_present(frames, "message_stop"):
                    add("sse_event_exists", "包含 message_stop 事件", "error", target="message_stop")
                if has_sse_terminator(frames):
                    add("sse_has_terminator", "包含标准 SSE 终止事件", "error")
                if has_sse_usage(frames):
                    add("sse_has_usage", "包含流式 usage 统计", "error")
                if any(fmt_scalar(v) == "tool_use" for fj in fjs for v in lookup_json_path(fj, "content_block.type")):
                    add("json_path_eq", "包含 tool_use 工具调用块", "error", target="content_block.type", expected="tool_use")
                if any(fmt_scalar(v) == "thinking_delta" for fj in fjs for v in lookup_json_path(fj, "delta.type")):
                    add("json_path_eq", "包含 thinking_delta 思考增量", "warn", target="delta.type", expected="thinking_delta")

        if cid in ("S7-01b_context_overflow_stream", "S7-03b_invalid_temperature_stream", "S7-03c_invalid_reasoning_effort_stream") and not note:
            note = f"{label} {proto} 流式对该负例静默容忍/回退并返回 HTTP 200 SSE（{cid}）"

    return assertions, note


def evaluate_assertion_local(a: dict[str, Any], status: int, wf: str, jb: Any, frames: list[dict[str, Any]], fjs: list[dict[str, Any]]) -> bool:
    t = a["type"]
    if t == "status_eq":
        return str(status) == str(a.get("expected"))
    if t == "wire_format_eq":
        return wf == a.get("expected")
    if t == "json_path_exists":
        objs = [jb] if isinstance(jb, dict) else fjs
        return any(bool(lookup_json_path(o, a["target"])) for o in objs)
    if t == "json_path_nonempty":
        objs = [jb] if isinstance(jb, dict) else fjs
        return any(is_nonempty(v) for o in objs for v in lookup_json_path(o, a["target"]))
    if t == "json_path_eq":
        objs = [jb] if isinstance(jb, dict) else fjs
        return any(fmt_scalar(v) == str(a.get("expected")) for o in objs for v in lookup_json_path(o, a["target"]))
    if t == "sse_event_exists":
        return sse_event_present(frames, a["target"])
    if t == "sse_has_terminator":
        return has_sse_terminator(frames)
    if t == "sse_has_usage":
        return has_sse_usage(frames)
    return True


def enrich_and_audit(client: StudioClient, cfg: RunConfig) -> int:
    print(f"\n=== Stage 2: Generating assertions & notes for suite={cfg.suite} ===", flush=True)
    page = client.request("GET", f"/api/v1/scenarios?suite={cfg.suite}&page_size=500&include_payload=true")
    items = page.get("items") or []
    print(f"Loaded {len(items)} scenarios from Studio", flush=True)

    label = f"{cfg.suite_title} ({cfg.model})"
    by_cat = defaultdict(Counter)
    status_cnt = Counter()
    total_assertions = 0
    notes_written = 0
    transient = []

    for sc in items:
        by_cat[sc["category"]][sc["protocol"]] += 1
        status_cnt[(sc["status"], sc["wire_format"])] += 1
        if sc["status"] == 429 or sc["status"] >= 500:
            transient.append((sc["protocol"], sc["case_id"], sc["status"]))
        assertions, note = build_assertions_and_note(label, sc)
        patch: dict[str, Any] = {"assertions": assertions}
        if note:
            patch["note"] = note
            notes_written += 1
        client.request("PUT", f"/api/v1/scenarios/{sc['id']}", patch)
        total_assertions += len(assertions)

    print(f"Persisted {total_assertions} assertions across {len(items)} scenarios (notes written: {notes_written})")
    if transient:
        print(f"[WARN] Transient 429/5xx cases detected: {transient}")

    print("\nCounts by category x protocol:")
    for cat in sorted(by_cat):
        c = by_cat[cat]
        print(f"  {cat:22s}: total={sum(c.values()):2d} | chat={c['chat']:2d}, responses={c['responses']:2d}, message={c['message']:2d}")

    print("\nStatus x WireFormat distribution:")
    for (st, wf), cnt in sorted(status_cnt.items()):
        print(f"  HTTP {st} {wf:5s}: {cnt}")

    # Direct local SSOT baseline audit
    cassette_dir = cfg.repo_root / "replay" / "cassettes" / cfg.suite
    aud_sc = aud_sc_ok = aud_as = aud_as_ok = 0
    for fp in sorted(cassette_dir.glob("*/*.json")):
        tape = json.loads(fp.read_text(encoding="utf-8"))
        for it in tape.get("interactions") or []:
            aud_sc += 1
            asserts = (it.get("studio") or {}).get("assertions") or []
            resp = it.get("response") or {}
            st = int(resp.get("status") or 0)
            wf = it.get("wire_format") or "JSON"
            jb = resp.get("json_body")
            frames = resp.get("sse_frames") or []
            fjs = parse_frame_jsons(frames)
            ok_all = True
            for a in asserts:
                aud_as += 1
                if evaluate_assertion_local(a, st, wf, jb, frames, fjs):
                    aud_as_ok += 1
                else:
                    ok_all = False
                    print(f"  [AUDIT_FAIL] {fp.name}::{it.get('case_id')} -> {a}")
            if ok_all:
                aud_sc_ok += 1
    print(f"\nDirect SSOT local audit: scenarios={aud_sc_ok}/{aud_sc}, assertions={aud_as_ok}/{aud_as}")
    return 0 if aud_sc == aud_sc_ok else 1


def run_replay_check(client: StudioClient, suite: str) -> int:
    print(f"\n=== Stage 3: Running POST /api/v1/replay/runs (suite={suite}, interval_ms=0) ===", flush=True)
    res = client.request("POST", "/api/v1/replay/runs", {"suite": suite, "interval_ms": 0}, timeout=240)
    run = res.get("run") or res
    items = run.get("items") or []
    exec_a = sum(len(it.get("assertion_results") or []) for it in items)
    pass_a = sum(1 for it in items for ar in (it.get("assertion_results") or []) if ar.get("passed"))
    warn_f = sum(1 for it in items for ar in (it.get("assertion_results") or []) if not ar.get("passed") and ar.get("severity") == "warn")
    err_f = sum(1 for it in items for ar in (it.get("assertion_results") or []) if not ar.get("passed") and ar.get("severity") != "warn")
    print(
        f"Replay Run ID={run.get('id')} status={run.get('status')} "
        f"passed={run.get('passed')}/{run.get('total')} failed={run.get('failed')} "
        f"duration_ms={run.get('duration_ms')}"
    )
    print(f"Assertions executed={exec_a}, passed={pass_a}, error_failed={err_f}, warn_failed={warn_f}")
    for it in items:
        if not it.get("passed"):
            print(f"  [FAIL] {it.get('scenario_id')} -> {it.get('assertion_summary')}")
    return 0 if int(run.get("failed") or 0) == 0 else 1


def run_leak_scan(cfg: RunConfig, extra_patterns: list[str]) -> int:
    print(f"\n=== Stage 4: Disk Zero-Leak Scan ===", flush=True)
    patterns: list[tuple[str, str]] = [
        ("PRIVATE_IPV4", r"\b(?:10\.\d{1,3}|192\.168|172\.(?:1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}\b"),
        ("LOOPBACK_HOST", r"\b127\.0\.0\.1\b|\blocalhost\b"),
        ("UNREDACTED_BEARER", r"Bearer\s+(?!sk-mock-redacted|sk-diag-invalid-probe-token|sk-dummy-probe-token|sk-invalid-probe-token)[A-Za-z0-9._-]{12,}"),
        ("UNREDACTED_SK", r"\bsk-(?!mock-redacted|diag-invalid-probe-token|dummy-probe-token|invalid-probe-token)[A-Za-z0-9_-]{16,}\b"),
    ]
    if cfg.api_key and len(cfg.api_key) >= 12:
        p1 = re.escape(cfg.api_key[:10])
        p2 = re.escape(cfg.api_key[-10:])
        patterns.insert(0, ("ACTIVE_API_KEY", f"{p1}|{p2}"))
    for i, raw_rx in enumerate(extra_patterns, 1):
        patterns.append((f"CUSTOM_{i}", raw_rx))

    scopes = [
        (f"replay/cassettes/{cfg.suite}", cfg.repo_root / "replay" / "cassettes" / cfg.suite, False),
        ("data/studio (excl runs/)", cfg.repo_root / "data" / "studio", True),
    ]
    total_hits = 0
    for name, root, skip_runs in scopes:
        print(f"  -- Scope: {name} --")
        for label, rx in patterns:
            hits = []
            if root.exists():
                for dirpath, dirs, files in os.walk(root):
                    if skip_runs and "runs" in dirs:
                        dirs.remove("runs")
                    for fn in files:
                        fp = Path(dirpath) / fn
                        txt = fp.read_text(encoding="utf-8", errors="ignore")
                        m = re.search(rx, txt)
                        if m:
                            hits.append(str(fp.relative_to(cfg.repo_root)))
            total_hits += len(hits)
            print(f"    {label:20s}: {len(hits)} hits" + (f" -> {hits[:3]}" if hits else ""))
    return 0 if total_hits == 0 else 1


def print_coverage(client: StudioClient, suite: str) -> None:
    print("\n=== Coverage Matrix Snapshot ===", flush=True)
    for label, qs in [(f"suite={suite}", f"?suite={suite}&page_size=1"), ("global", "?page_size=1")]:
        cm = client.request("GET", f"/api/v1/coverage-matrix{qs}")
        print(f"  [{label}] total_scenarios={cm.get('total_scenarios')}")
        for s in cm.get("layered_summaries") or []:
            print(f"    {s['key']:28s} ({s['layer']} {s['label']}): {s['covered_combinations']}/{s['space_size']} ({s['coverage_ratio']}%)")


# ---------------------------------------------------------------------------
# CLI entrypoint
# ---------------------------------------------------------------------------

def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Universal S1-S8 multi-protocol suite recorder & verifier for Mock LLM Studio.",
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    ap.add_argument("--list-presets", action="store_true", help="List built-in provider presets and exit")
    ap.add_argument("--preset", choices=sorted(PRESETS), help="Built-in provider preset (overridable by flags)")
    ap.add_argument("--studio", default=os.environ.get("MOCK_LLM_STUDIO", "http://127.0.0.1:18080"),
                    help="Mock LLM Studio base URL (default: http://127.0.0.1:18080 or $MOCK_LLM_STUDIO)")
    ap.add_argument("--repo-root", default=str(Path(__file__).resolve().parent.parent),
                    help="Path to mock-llm repository root (auto-detected from script location)")

    ap.add_argument("--suite", help="Target suite slug (writes to replay/cassettes/<suite>/)")
    ap.add_argument("--suite-title", help="Human-readable suite display name")
    ap.add_argument("--provider", help="Provider identifier stored on recorded scenarios")
    ap.add_argument("--base-url", help="Upstream LLM API base URL (e.g. https://api.deepseek.com)")
    ap.add_argument("--model", help="Target model ID to record")
    ap.add_argument("--api-key-env", help="Environment variable holding the upstream API key (default: preset env or LLM_API_KEY)")
    ap.add_argument("--allow-empty-key", action="store_true", help="Allow recording without an API key (for auth-free local/private clusters)")

    ap.add_argument("--protocols", help="Comma-separated protocols to record: chat,responses,message")
    ap.add_argument("--categories", help=f"Comma-separated categories to record (default: all 8: {','.join(ALL_CATEGORIES)})")
    ap.add_argument("--chat-path", help="OpenAI Chat Completions path")
    ap.add_argument("--responses-path", help="OpenAI Responses path")
    ap.add_argument("--message-path", help="Anthropic Messages path")
    ap.add_argument("--models-path", help="List/Get models path (pass '' to skip S8-01)")
    ap.add_argument("--completions-path", help="Legacy completions path")
    ap.add_argument("--count-tokens-path", help="Anthropic count_tokens path (pass '' to skip)")
    ap.add_argument("--skip-completions", action="store_true", default=None, help="Skip legacy /completions probes in S8")

    ap.add_argument("--always-thinking", action="store_true", default=None,
                    help="Model enforces thinking; omit thinking=disabled from non-thinking functional cases (S4-03/S4-05/S5/S7-05)")
    ap.add_argument("--default-chat-effort", help="Optional default reasoning_effort for Chat functional cases (e.g. low)")
    ap.add_argument("--responses-no-effort-none", action="store_true", default=None,
                    help="Omit reasoning.effort=none from Responses functional cases (S4-03/S4-05/S5/S7-05)")
    ap.add_argument("--vendor-extensions", choices=["none", "dashscope", "zhipu", "minimax"],
                    help="Include vendor-specific S2 extension cases")
    ap.add_argument("--max-tokens", type=int, help="Default max_tokens / max_output_tokens for normal cases (default: 512 or 1024)")
    ap.add_argument("--public-img-url", default=DEFAULT_PUBLIC_IMG_URL, help="Public reachable image URL for S6-02")
    ap.add_argument("--missing-img-url", default=DEFAULT_MISSING_IMG_URL, help="Unreachable 404 image URL for S6-03")
    ap.add_argument("--workers", type=int, default=3, help="Concurrent protocol worker threads (default: 3)")
    ap.add_argument("--interval", type=float, default=0.2, help="Polite sleep seconds between requests per protocol (default: 0.2)")

    ap.add_argument("--dry-run", action="store_true", help="Print recording plan counts without calling Studio or upstream")
    ap.add_argument("--verify-only", action="store_true", help="Skip recording; only run assertion enrich, replay, leak scan, and coverage")
    ap.add_argument("--skip-enrich", action="store_true", help="Skip Stage 2 assertion & note persistence")
    ap.add_argument("--skip-replay", action="store_true", help="Skip Stage 3 Studio replay self-check")
    ap.add_argument("--skip-leak-scan", action="store_true", help="Skip Stage 4 disk zero-leak scan")
    ap.add_argument("--leak-pattern", action="append", default=[], help="Extra regex pattern to include in zero-leak scan (repeatable)")
    return ap.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(sys.argv[1:] if argv is None else argv)

    if args.list_presets:
        print(f"{'Preset':12s} | {'Suite':18s} | {'Model':28s} | {'Env Var':18s} | {'Base URL'}")
        print("-" * 115)
        for p in PRESETS.values():
            print(f"{p.name:12s} | {p.suite:18s} | {p.model:28s} | {p.api_key_env:18s} | {p.base_url}")
        return 0

    base = PRESETS[args.preset] if args.preset else None
    suite = args.suite or (base.suite if base else None)
    provider = args.provider or (base.provider if base else suite)
    base_url = args.base_url or (base.base_url if base else None)
    model = args.model or (base.model if base else None)
    api_key_env = args.api_key_env or (base.api_key_env if base else "LLM_API_KEY")

    if not suite:
        print("Error: --suite (or --preset) is required.", file=sys.stderr)
        return 2
    if not args.verify_only and (not base_url or not model):
        print("Error: --base-url and --model (or --preset) are required for recording.", file=sys.stderr)
        return 2

    api_key = os.environ.get(api_key_env, "").strip()
    if not args.dry_run and not args.verify_only and not args.allow_empty_key and not api_key:
        print(
            f"Error: environment variable {api_key_env} is empty. "
            f"Export {api_key_env}=<your-key> or pass --allow-empty-key.",
            file=sys.stderr,
        )
        return 2

    protocols = [x.strip() for x in args.protocols.split(",") if x.strip()] if args.protocols else (list(base.protocols) if base else ["chat", "responses", "message"])
    categories = {x.strip() for x in args.categories.split(",") if x.strip()} if args.categories else set(ALL_CATEGORIES)
    unknown_cats = categories - set(ALL_CATEGORIES)
    if unknown_cats:
        print(f"Error: unknown categories {sorted(unknown_cats)}. Valid: {', '.join(ALL_CATEGORIES)}", file=sys.stderr)
        return 2

    paths = {
        "chat": args.chat_path or (base.chat_path if base else "/v1/chat/completions"),
        "responses": args.responses_path or (base.responses_path if base else "/v1/responses"),
        "message": args.message_path or (base.message_path if base else "/v1/messages"),
    }

    cfg = RunConfig(
        studio_url=args.studio,
        repo_root=Path(args.repo_root).resolve(),
        suite=suite,
        suite_title=args.suite_title or (base.suite_title if base else f"{suite} 真实实录"),
        provider=provider or suite,
        base_url=(base_url or "").rstrip("/"),
        model=model or "",
        api_key=api_key,
        paths=paths,
        models_path=args.models_path if args.models_path is not None else (base.models_path if base else "/v1/models"),
        completions_path=args.completions_path if args.completions_path is not None else (base.completions_path if base else "/v1/completions"),
        count_tokens_path=args.count_tokens_path if args.count_tokens_path is not None else (base.count_tokens_path if base else "/v1/messages/count_tokens"),
        protocols=protocols,
        categories=categories,
        skip_completions=args.skip_completions if args.skip_completions is not None else (base.skip_completions if base else False),
        always_thinking=args.always_thinking if args.always_thinking is not None else (base.always_thinking if base else False),
        default_chat_effort=args.default_chat_effort if args.default_chat_effort is not None else (base.default_chat_effort if base else ""),
        responses_no_effort_none=args.responses_no_effort_none if args.responses_no_effort_none is not None else (base.responses_no_effort_none if base else False),
        vendor_extensions=args.vendor_extensions or (base.vendor_extensions if base else "none"),
        max_tokens=args.max_tokens or (base.max_tokens if base else 1024),
        workers=max(1, args.workers),
        interval=max(0.0, args.interval),
        public_img_url=args.public_img_url,
        missing_img_url=args.missing_img_url,
        dry_run=args.dry_run,
        salt_tag=datetime.now(timezone.utc).strftime("%Y%m%d%H%M%S"),
    )

    client = StudioClient(cfg.studio_url)
    rc = 0

    if not args.verify_only:
        if not cfg.dry_run:
            # Preflight Studio health check
            client.request("GET", "/api/v1/meta", timeout=10)
        recorder = SuiteRecorder(cfg, client)
        recorder.run()
        if cfg.dry_run:
            return 0

    if not args.skip_enrich:
        rc |= enrich_and_audit(client, cfg)
    if not args.skip_replay:
        rc |= run_replay_check(client, cfg.suite)
    if not args.skip_leak_scan:
        rc |= run_leak_scan(cfg, args.leak_pattern)
    print_coverage(client, cfg.suite)
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
