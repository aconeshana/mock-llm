import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import type {
  ScenarioDetailResponse,
  ScenarioGroupPage,
  ScenarioPage,
  StudioMeta,
} from "../types/studio";

const MOCK_META: StudioMeta = {
  storage_backend: "file",
  supported_backends: ["file", "mysql"],
  self_base_url: "http://127.0.0.1:18081",
  mount_status: { loaded: false },
  openapi_url: "/api/v1/openapi.json",
  endpoints: [],
  facets: {
    total_scenarios: 3,
    total_groups: 3,
    providers: [
      { key: "sglang", label: "sglang", count: 1, featured: true },
      { key: "vllm", label: "vllm", count: 0, featured: true },
      { key: "tensor-RT", label: "tensor-RT", count: 0, featured: true },
      { key: "volcengine-ark", label: "火山方舟", count: 1, featured: true },
      { key: "synthetic", label: "内置故障注入", count: 1, featured: false },
    ],
    protocols: [
      { key: "chat", label: "chat", count: 2, featured: true },
      { key: "responses", label: "Responses", count: 0, featured: true },
      { key: "message", label: "message", count: 0, featured: true },
      { key: "gemini", label: "gemini", count: 0, featured: true },
    ],
    categories: [
      { key: "s1_basic", label: "基础对话", count: 1, group_count: 1 },
      { key: "s2_thinking", label: "深度思考", count: 2, group_count: 1 },
      { key: "s3_tools", label: "工具调用", count: 0, group_count: 0 },
      { key: "s4_limits_structured", label: "输出与结构化", count: 0, group_count: 0 },
      { key: "s5_cache", label: "上下文缓存", count: 0, group_count: 0 },
      { key: "s6_multimodal", label: "多模态视觉", count: 0, group_count: 0 },
      { key: "s7_errors_edge", label: "异常与负例", count: 0, group_count: 0 },
      { key: "s8_auxiliary", label: "辅助与扩展", count: 0, group_count: 0 },
      { key: "s9_sse_faults", label: "SSE 传输故障", count: 1, group_count: 1 },
    ],
    vendor_exclusives: [
      { key: "doubao", label: "豆包独有", count: 1 },
      { key: "sglang", label: "SGLang 独有", count: 1 },
    ],
    sse_fault_types: [{ key: "sse_tcp_reset", label: "流中途 TCP RST 强制断链", count: 1 }],
    status_groups: [
      { key: "2xx", label: "正常响应 (2xx)", count: 1, featured: true },
      { key: "4xx", label: "协议异常 (4xx)", count: 1, featured: true },
      { key: "rst", label: "连接断链 (RST)", count: 1, featured: true },
    ],
    thinking_intents: [
      { key: "default", label: "默认行为", count: 1, featured: true },
      { key: "disable", label: "关闭思考", count: 1, featured: true },
      { key: "effort", label: "强度梯度", count: 1, featured: true },
    ],
    thinking_mechanisms: [
      { key: "effort_param", label: "effort 字段", count: 1, featured: true },
      { key: "ctk_deepseek", label: "模板参数 (DeepSeek)", count: 1, featured: true },
    ],
    thinking_levels: [
      { key: "off", label: "关闭 (off)", count: 1, featured: true },
      { key: "high", label: "高 (high)", count: 1, featured: true },
    ],
    thinking_effects: [
      { key: "thought", label: "产出思考", count: 1, featured: true },
      { key: "suppressed", label: "成功关闭", count: 1, featured: true },
      { key: "silent_noop", label: "静默失效", count: 1, featured: true },
      { key: "rejected", label: "参数被拒", count: 1, featured: true },
    ],
    suites: [
      {
        id: "sglang-router",
        name: "SGLang Router",
        scenario_count: 2,
        builtin: true,
        created_at: "2026-12-21T00:00:00Z",
        updated_at: "2026-12-21T00:00:00Z",
      },
    ],
    tools_count: 1,
    thinking_count: 1,
    multimodal_count: 0,
    sse_fault_count: 1,
  },
};

const MOCK_PAGE: ScenarioPage = {
  total: 2,
  page: 1,
  page_size: 15,
  total_pages: 1,
  items: [
    {
      id: "s1",
      seq_no: 1,
      case_id: "S1-01",
      name: "单轮 JSON",
      description: "真实录制：单轮 JSON 对话响应",
      note: "SGLang 严格按枚举校验返回 400，火山方舟兼容返回 200",
      negative_spec: {
        action: "invalid",
        field: "max_tokens",
        value: "300000",
        violation: "超上限 (>272000)",
      },
      source_type: "recorded",
      suite: "sglang-router",
      provider: "sglang",
      protocol: "chat",
      category: "s1_basic",
      wire_format: "JSON",
      model: "DeepSeek-V4",
      status: 200,
      frame_count: 0,
      turn_count: 1,
      has_sse_fault: false,
      has_tools: false,
      has_thinking: false,
      has_multimodal: false,
      request_method: "POST",
      request_path: "/v1/chat/completions",
      created_at: "2026-12-21T00:00:00Z",
      updated_at: "2026-12-21T00:00:00Z",
    },
    {
      id: "s2",
      seq_no: 2,
      case_id: "S1-02",
      name: "单轮 SSE",
      description: "真实录制：流式输出与末帧 Token 计费统计",
      source_type: "recorded",
      suite: "sglang-router",
      provider: "volcengine-ark",
      protocol: "chat",
      category: "s2_thinking",
      vendor_only: "doubao",
      wire_format: "SSE",
      model: "DeepSeek-V4",
      status: 200,
      frame_count: 3,
      turn_count: 1,
      has_sse_fault: false,
      has_tools: true,
      has_thinking: true,
      has_multimodal: false,
      request_method: "POST",
      request_path: "/v1/chat/completions",
      created_at: "2026-12-21T00:00:00Z",
      updated_at: "2026-12-21T00:00:00Z",
    },
    {
      id: "s3",
      seq_no: 3,
      case_id: "sse_tcp_reset",
      name: "SSE流中途TCP RST强制断链",
      description: "内置故障：流中途内核级 TCP RST 断链",
      source_type: "synthetic",
      suite: "synthetic-sse-faults",
      provider: "synthetic",
      protocol: "chat",
      category: "s9_sse_faults",
      wire_format: "SSE",
      model: "mock-sse-fault",
      status: 0,
      frame_count: 3,
      turn_count: 1,
      has_sse_fault: true,
      sse_fault_type: "sse_tcp_reset",
      has_tools: false,
      has_thinking: false,
      has_multimodal: false,
      request_method: "POST",
      request_path: "/v1/chat/completions",
      created_at: "2026-12-21T00:00:00Z",
      updated_at: "2026-12-21T00:00:00Z",
    },
  ],
};

const MOCK_DETAIL: ScenarioDetailResponse = {
  curl: "curl -X POST 'http://127.0.0.1:18081/v1/chat/completions' -d '{}'",
  scenario: {
    id: "s2",
    seq_no: 2,
    name: "单轮 SSE",
    description: "真实录制：流式输出与末帧 Token 计费统计",
    note: "直连 sgl-worker 先返回 200 SSE 再在流中途吐出错误帧。",
    source_type: "recorded",
    suite: "sglang-router",
    provider: "volcengine-ark",
    protocol: "chat",
    category: "s2_thinking",
    vendor_only: "doubao",
    wire_format: "SSE",
    model: "DeepSeek-V4",
    has_sse_fault: false,
    has_tools: true,
    has_thinking: true,
    has_multimodal: false,
    turn_count: 1,
    created_at: "2026-12-21T00:00:00Z",
    updated_at: "2026-12-21T00:00:00Z",
    request: {
      method: "POST",
      path: "/v1/chat/completions",
      headers: { "Content-Type": "application/json" },
      body_json: { model: "DeepSeek-V4", stream: true },
    },
    response: {
      status: 200,
      content_type: "text/event-stream",
      frame_count: 3,
      text_preview: "PONG_STREAM",
      sse_frames: [
        { Data: '{"choices":[{"delta":{"content":"PONG_STREAM"}}],"usage":null}', IsUsage: false },
        {
          Data: '{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}',
          IsUsage: true,
        },
        { Data: "[DONE]", IsDone: true },
      ],
    },
  },
};

const MOCK_GROUP_PAGE: ScenarioGroupPage = {
  total_groups: 3,
  total_scenarios: 4,
  page: 1,
  page_size: 15,
  total_pages: 1,
  items: [
    {
      group_seq_no: 1,
      group_id: "G001",
      group_key: "s1_basic--单轮 JSON",
      group_title: "单轮 JSON",
      category: "s1_basic",
      wire_formats: ["JSON"],
      providers: ["sglang"],
      suites: ["sglang-router"],
      protocols: ["chat"],
      count_total: 1,
      status_buckets: [{ status: 200, count: 1 }],
      has_sse_fault: false,
      negative_spec: MOCK_PAGE.items[0].negative_spec,
      summary_note: MOCK_PAGE.items[0].note,
      min_seq_no: 1,
      children: [MOCK_PAGE.items[0]],
    },
    {
      group_seq_no: 9,
      group_id: "G009",
      group_key: "s2_thinking--单轮 SSE",
      group_title: "单轮 SSE",
      category: "s2_thinking",
      wire_formats: ["SSE"],
      providers: ["sglang", "volcengine-ark"],
      suites: ["sglang-router", "volcengine-ark"],
      protocols: ["chat", "responses"],
      vendor_only: "doubao",
      count_total: 2,
      status_buckets: [{ status: 200, count: 2 }],
      has_sse_fault: false,
      thinking_spec: {
        intent: "disable",
        mechanism: "ctk_deepseek",
        level: "off",
        effect: "silent_noop",
      },
      thinking_effects: [
        { effect: "suppressed", label: "成功关闭", count: 1 },
        { effect: "silent_noop", label: "静默失效", count: 1 },
      ],
      min_seq_no: 2,
      children: [
        MOCK_PAGE.items[1],
        {
          ...MOCK_PAGE.items[1],
          id: "s2b",
          seq_no: 4,
          case_id: "S1-02_resp",
          provider: "sglang",
          suite: "sglang-router",
          protocol: "responses",
        },
      ],
    },
    {
      group_seq_no: 119,
      group_id: "G119",
      group_key: "s9_sse_faults--SSE流中途TCP RST强制断链",
      group_title: "SSE流中途TCP RST强制断链",
      category: "s9_sse_faults",
      wire_formats: ["SSE"],
      providers: ["synthetic"],
      suites: ["synthetic-sse-faults"],
      protocols: ["chat"],
      count_total: 1,
      status_buckets: [{ status: 0, is_rst: true, count: 1 }],
      has_sse_fault: true,
      min_seq_no: 3,
      children: [MOCK_PAGE.items[2]],
    },
  ],
};

function makeFetchMock() {
  const endpoints = [...(MOCK_META.endpoints ?? [])];
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";

    if (url.startsWith("/api/v1/meta")) {
      return new Response(JSON.stringify({ ...MOCK_META, endpoints: [...endpoints] }), { status: 200 });
    }
    if (url.startsWith("/api/v1/scenario-groups")) {
      return new Response(JSON.stringify(MOCK_GROUP_PAGE), { status: 200 });
    }
    if (url.startsWith("/api/v1/scenarios/s2")) {
      return new Response(JSON.stringify(MOCK_DETAIL), { status: 200 });
    }
    if (url.startsWith("/api/v1/scenarios")) {
      return new Response(JSON.stringify(MOCK_PAGE), { status: 200 });
    }
    if (url.startsWith("/api/v1/replay/runs") && method === "GET") {
      return new Response(JSON.stringify({ items: [], total: 0 }), { status: 200 });
    }
    if (url === "/api/v1/record/parse-curl" && method === "POST") {
      return new Response(
        JSON.stringify({
          method: "POST",
          protocol: "message",
          api_base_url: "https://api.anthropic.com",
          path: "/v1/messages",
          api_key: "sk-ant-demo",
          model: "claude-sonnet-4-5",
          request_body: '{"model":"claude-sonnet-4-5","stream":true}',
          provider: "anthropic",
          has_sse_fault: false,
          has_tools: false,
          has_thinking: true,
          has_multimodal: false,
          stream: true,
        }),
        { status: 200 }
      );
    }
    if (url.startsWith("/api/v1/endpoints") && method === "POST") {
      const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
      const isUpstream = body.kind === "upstream";
      const created = isUpstream
        ? {
            id: "upstream-ark",
            name: String(body.name || "火山方舟上游"),
            kind: "upstream" as const,
            provider: String(body.provider || "volcengine-ark"),
            base_url: String(body.base_url || "https://ark.cn-beijing.volces.com"),
            has_api_key: true,
            api_key_masked: "sk-a...1234",
            default_model: "doubao-seed-2-0-mini-260428",
            path_mode: "recorded" as const,
            is_default: true,
            last_check_status: "ok" as const,
            last_check_latency_ms: 18.4,
            last_check_detail: "HTTP 200",
            created_at: "2026-12-21T00:00:00Z",
            updated_at: "2026-12-21T00:00:00Z",
          }
        : {
            id: "target-demo-gw",
            name: String(body.name || "测试网关"),
            kind: "target" as const,
            base_url: String(body.base_url || "http://127.0.0.1:8080"),
            has_api_key: true,
            api_key_masked: "sk-t...7890",
            path_mode: "standard_v1" as const,
            is_default: true,
            last_check_status: "ok" as const,
            last_check_latency_ms: 2.3,
            last_check_detail: "HTTP 200",
            created_at: "2026-12-21T00:00:00Z",
            updated_at: "2026-12-21T00:00:00Z",
          };
      if (!endpoints.some((e) => e.id === created.id)) {
        endpoints.push(created);
      }
      return new Response(JSON.stringify(created), { status: 200 });
    }
    if (url === "/api/v1/replay/runs" && method === "POST") {
      return new Response(
        JSON.stringify({
          id: "run-1",
          suite: "all",
          target_endpoint_id: "target-demo-gw",
          target_endpoint_name: "测试网关",
          target_base_url: "http://127.0.0.1:8080",
          mock_base_url: "http://127.0.0.1:18081",
          use_mock_server: true,
          interval_ms: 0,
          status: "completed",
          total: 2,
          passed: 2,
          failed: 0,
          duration_ms: 42.5,
          started_at: "2026-12-21T00:00:00Z",
          items: [
            {
              scenario_id: "s1",
              seq_no: 1,
              name: "单轮 JSON",
              provider: "sglang",
              protocol: "chat",
              method: "POST",
              endpoint: "/v1/chat/completions",
              expected_status: 200,
              actual_status: 200,
              expected_format: "JSON",
              actual_format: "JSON",
              passed: true,
              duration_ms: 12,
            },
          ],
        }),
        { status: 200 }
      );
    }
    return new Response(JSON.stringify({ ok: true }), { status: 200 });
  });
}

describe("Mock LLM Studio 3-Page App", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    window.history.replaceState({}, "", "/scenarios");
  });

  it("deduplicates sidebar vs top filters, renders modern Radix selects, and shows accurate SSE Token计费帧 badge", async () => {
    const fetchMock = makeFetchMock();
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();

    render(<App />);

    // Default 2-level grouped view renders logical scenarios collapsed with stable global Group IDs & Case count pills
    expect(await screen.findByText("单轮 JSON")).toBeInTheDocument();
    expect(screen.getByText("G001")).toBeInTheDocument();
    expect(screen.getByText("G009")).toBeInTheDocument();
    expect(screen.getByText("G119")).toBeInTheDocument();
    expect(screen.getByText("单轮 SSE")).toBeInTheDocument();
    expect(screen.getByText("2 Case")).toBeInTheDocument();
    expect(screen.queryByText("S1-02_resp")).not.toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: "异常参数" })).toBeInTheDocument();
    expect(screen.getByText("错传")).toBeInTheDocument();
    expect(screen.getByText("max_tokens = 300000")).toBeInTheDocument();
    expect(screen.getByText("超上限 (>272000)")).toBeInTheDocument();
    // Note prose must NOT bloat the table inline; it reveals on hover and inside the detail drawer
    expect(screen.queryByText(/SGLang 严格按枚举校验返回 400/)).not.toBeInTheDocument();
    const noteTrigger = screen.getByLabelText("查看场景备注");
    await user.hover(noteTrigger);
    expect(await screen.findByText(/SGLang 严格按枚举校验返回 400/)).toBeInTheDocument();
    await user.unhover(noteTrigger);
    await waitFor(() => {
      expect(screen.queryByText(/SGLang 严格按枚举校验返回 400/)).not.toBeInTheDocument();
    });

    // No instructional page subtitle or prose micro-copy
    expect(document.querySelector(".page-subtitle")).toBeNull();
    expect(screen.queryByText(/统一检索与维护已录制/)).not.toBeInTheDocument();

    // Top bar must NOT duplicate Provider or 协议 dropdowns
    expect(screen.queryByLabelText("Provider筛选")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("协议筛选")).not.toBeInTheDocument();

    // 9-module capability tab bar exists
    expect(screen.getByRole("tablist", { name: "按功能模块筛选" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /基础对话/ })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /深度思考/ })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /上下文缓存/ })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /SSE 传输故障/ })).toBeInTheDocument();

    // 4 orthogonal modern Radix dropdown triggers exist
    expect(screen.getByLabelText("响应形态筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("响应状态筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("厂商特性筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("SSE异常筛选")).toBeInTheDocument();

    // Doubao-exclusive badge renders cleanly on scenario row
    expect(screen.getByText("豆包独有")).toBeInTheDocument();

    // Clicking 深度思考 tab triggers a category query AND reveals the 4 structured thinking dimension dropdowns
    await user.click(screen.getByRole("tab", { name: /深度思考/ }));
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([u]) => String(u).includes("category=s2_thinking"))
      ).toBe(true);
    });
    expect(screen.getByLabelText("思考意图筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("参数机制筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("思考档位筛选")).toBeInTheDocument();
    expect(screen.getByLabelText("实测生效筛选")).toBeInTheDocument();
    await user.click(screen.getByLabelText("实测生效筛选"));
    await user.click(await screen.findByRole("option", { name: /静默失效/ }));
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(([u]) => String(u).includes("thinking_effect=silent_noop"))
      ).toBe(true);
    });

    // Open 响应状态 Radix dropdown and verify 4xx and RST are split into separate options
    await user.click(screen.getByLabelText("响应状态筛选"));
    expect(await screen.findByRole("option", { name: /正常响应 \(2xx\)/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /协议异常 \(4xx\)/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /连接断链 \(RST\)/ })).toBeInTheDocument();
    expect(screen.queryByText(/协议负例与断链/)).not.toBeInTheDocument();
    await user.click(screen.getByRole("option", { name: /连接断链 \(RST\)/ }));
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([u]) => String(u).includes("status_group=rst"))).toBe(true);
    });
    expect(screen.getByText("状态: 连接断链 (RST)")).toBeInTheDocument();

    // Switch to 协议异常 (4xx) and verify status_group=4xx query + chip
    await user.click(screen.getByLabelText("响应状态筛选"));
    await user.click(await screen.findByRole("option", { name: /协议异常 \(4xx\)/ }));
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([u]) => String(u).includes("status_group=4xx"))).toBe(true);
    });
    expect(screen.getByText("状态: 协议异常 (4xx)")).toBeInTheDocument();
    const rstPill = screen.getByText("RST");
    expect(rstPill.className).toContain("pill-rst");

    // Open SSE 异常 Radix dropdown and verify Chinese anomaly label renders
    await user.click(screen.getByLabelText("SSE异常筛选"));
    expect(await screen.findByRole("option", { name: /流中途 TCP RST 强制断链/ })).toBeInTheDocument();
    await user.keyboard("{Escape}");

    // Zero-count providers (vllm, tensor-RT) and zero-count protocols (gemini) must be hidden
    expect(screen.queryByText("vllm")).not.toBeInTheDocument();
    expect(screen.queryByText("tensor-RT")).not.toBeInTheDocument();
    expect(screen.queryByText("gemini")).not.toBeInTheDocument();
    expect(screen.queryByText("volcanoEngine")).not.toBeInTheDocument();
    expect(screen.getAllByText("火山方舟").length).toBeGreaterThanOrEqual(2);
    expect(screen.getAllByText("内置故障注入").length).toBeGreaterThanOrEqual(2);

    // Expand the 2-case logical scenario group ("单轮 SSE") and verify Level-2 child cases appear
    await user.click(screen.getByRole("button", { name: "展开场景组 单轮 SSE" }));
    expect(await screen.findByText("S1-02_resp")).toBeInTheDocument();

    // Click [响应] on expanded child case s2 and verify SSE timeline badges + drawer note
    const respButtons = screen.getAllByRole("button", { name: "响应" });
    await user.click(respButtons[1]);

    expect(await screen.findByText(/SSE 事件帧时间线/)).toBeInTheDocument();
    expect(screen.getByText("直连 sgl-worker 先返回 200 SSE 再在流中途吐出错误帧。")).toBeInTheDocument();
    expect(screen.getAllByText("Token计费帧")).toHaveLength(1);
    expect(screen.getByText("流结束")).toBeInTheDocument();

    // Per-frame JSON beautify button expands minified JSON and toggles back to raw
    const prettyBtn = screen.getByRole("button", { name: "美化帧 #1 JSON" });
    await user.click(prettyBtn);
    expect(screen.getByRole("button", { name: "还原原始帧 #1 JSON" })).toBeInTheDocument();
    expect(screen.getByText(/"content": "PONG_STREAM"/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "还原原始帧 #1 JSON" }));
    expect(screen.getByRole("button", { name: "美化帧 #1 JSON" })).toBeInTheDocument();

    // Close drawer and toggle 平铺 vs 分组 view switcher
    await user.click(screen.getByRole("button", { name: "关闭抽屉" }));
    await user.click(screen.getByRole("button", { name: "平铺" }));
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([u]) => String(u).startsWith("/api/v1/scenarios?"))).toBe(true);
    });
    await user.click(screen.getByRole("button", { name: "分组" }));
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.filter(([u]) => String(u).startsWith("/api/v1/scenario-groups?")).length
      ).toBeGreaterThanOrEqual(2);
    });
  });

  it("navigates across 录制中心 and 回放测试 dedicated menu pages and executes cURL parse + Replay run", async () => {
    const fetchMock = makeFetchMock();
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();

    render(<App />);
    expect(await screen.findByText("单轮 JSON")).toBeInTheDocument();

    // Switch to dedicated Record page via left menu
    await user.click(screen.getByRole("button", { name: /录制中心/ }));
    expect(await screen.findByText("请求参数与特征标注")).toBeInTheDocument();
    expect(window.location.pathname).toBe("/record");
    expect(document.querySelector(".page-subtitle")).toBeNull();
    expect(screen.queryByText(/无头 REST 接口/)).not.toBeInTheDocument();

    // Dynamic protocol endpoint placeholder guides user without prose
    expect(screen.getByLabelText("自定义路径")).toHaveAttribute("placeholder", "/v1/chat/completions");
    await user.click(screen.getByLabelText("录制协议"));
    await user.click(await screen.findByRole("option", { name: /Responses/ }));
    expect(screen.getByLabelText("自定义路径")).toHaveAttribute("placeholder", "/v1/responses");

    // Open cURL import modal and parse
    await user.click(screen.getByRole("button", { name: /从 cURL 导入/ }));
    const curlBox = screen.getByLabelText("粘贴 cURL 命令");
    await user.type(curlBox, "curl https://api.anthropic.com/v1/messages");
    await user.click(screen.getByRole("button", { name: "解析并填充表单" }));

    await waitFor(() => {
      expect(screen.getByLabelText("录制 API_BASE_URL")).toHaveValue("https://api.anthropic.com");
    });
    expect(screen.getByLabelText("录制 Model")).toHaveValue("claude-sonnet-4-5");

    // Switch to dedicated Endpoints management page via left menu
    await user.click(screen.getByRole("button", { name: /端点管理/ }));
    expect(await screen.findByText("暂无模型推理端点")).toBeInTheDocument();
    expect(screen.getByText("暂无被测试端点")).toBeInTheDocument();
    expect(screen.queryByText("内置 Mock 回放服务")).not.toBeInTheDocument();
    expect(window.location.pathname).toBe("/endpoints");
    expect(document.querySelector(".page-subtitle")).toBeNull();

    // Create a new Upstream LLM Endpoint (Role 1) and a new Target Gateway Endpoint (Role 2)
    await user.click(screen.getByRole("button", { name: /新增推理端点/ }));
    await user.type(screen.getByLabelText("端点名称"), "火山方舟上游");
    await user.type(screen.getByLabelText("端点 Base URL"), "https://ark.cn-beijing.volces.com");
    await user.click(screen.getByRole("button", { name: "保存端点" }));
    expect(await screen.findByText("火山方舟上游")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /新增被测端点/ }));
    await user.type(screen.getByLabelText("端点名称"), "测试网关");
    await user.type(screen.getByLabelText("端点 Base URL"), "http://127.0.0.1:8080");
    await user.click(screen.getByRole("button", { name: "保存端点" }));
    expect(await screen.findByText("测试网关")).toBeInTheDocument();

    // Switch to dedicated Replay page via left menu
    await user.click(screen.getByRole("button", { name: /回放测试/ }));
    expect(await screen.findByText("批量回放配置")).toBeInTheDocument();
    expect(window.location.pathname).toBe("/replay");
    expect(document.querySelector(".page-subtitle")).toBeNull();
    expect(screen.queryByText(/无需携带 X-Mock-\* Header/)).not.toBeInTheDocument();
    expect(screen.getByLabelText("使用 Mock 服务协同回放")).toBeInTheDocument();

    // Execute Replay test run and verify KPI report + built-in Mock-coordinated payload
    await user.click(screen.getByRole("button", { name: /开始回放测试/ }));
    expect(await screen.findByText(/回放完成 · 通过 2 \/ 2/)).toBeInTheDocument();
    expect(screen.getByText("100%")).toBeInTheDocument();
    const replayCall = fetchMock.mock.calls.find(
      ([u, init]) => String(u) === "/api/v1/replay/runs" && init?.method === "POST"
    );
    expect(replayCall).toBeDefined();
    const replayPayload = JSON.parse(String(replayCall?.[1]?.body));
    expect(replayPayload.suite).toBe("all");
    expect(replayPayload.target_endpoint_id).toBe("target-demo-gw");
    expect(replayPayload.mock_endpoint_id).toBeUndefined();
    expect(replayPayload.use_mock_server).toBe(true);
  });
});
