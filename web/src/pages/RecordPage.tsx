import { useEffect, useState } from "react";
import {
  CheckCircle2,
  Eye,
  EyeOff,
  FileSearch,
  KeyRound,
  Play,
  Plus,
  Radio,
  Settings2,
  Sparkles,
  Terminal,
  Wand2,
} from "lucide-react";
import { studioApi } from "../api/client";
import { ModernCheckbox } from "../components/ui/Checkbox";
import { ModernSelect, type SelectOption } from "../components/ui/Select";
import { CATEGORY_OPTIONS, VENDOR_ONLY_OPTIONS, formatProviderLabel } from "../utils/labels";
import type { FacetCount, ProtocolKey, Scenario, StudioEndpoint, TestSuite } from "../types/studio";

export interface RecordDraft {
  name: string;
  suite: string;
  protocol: ProtocolKey;
  category: string;
  vendorOnly: string;
  apiBaseUrl: string;
  apiKey: string;
  model: string;
  path: string;
  query: string;
  requestBody: string;
  provider: string;
  hasSSEFault: boolean;
  sseFaultType: string;
  hasTools: boolean;
  hasThinking: boolean;
  hasMultimodal: boolean;
}

const PROTOCOL_OPTIONS = [
  { value: "chat", label: "chat", hint: "/v1/chat/completions" },
  { value: "responses", label: "Responses", hint: "/v1/responses" },
  { value: "message", label: "message", hint: "/v1/messages" },
  { value: "gemini", label: "gemini", hint: "/v1beta/models" },
];

const PROVIDER_OPTIONS = [
  { value: "sglang", label: "sglang" },
  { value: "volcengine-ark", label: "火山方舟", hint: "Volcengine Ark" },
  { value: "vllm", label: "vllm" },
  { value: "tensor-RT", label: "tensor-RT" },
  { value: "openai", label: "openai" },
  { value: "anthropic", label: "anthropic" },
  { value: "google", label: "google" },
  { value: "glm", label: "glm" },
];

const DEFAULT_BODIES: Record<ProtocolKey, string> = {
  chat: JSON.stringify(
    {
      model: "DeepSeek-V4-Flash-Vision-Exp",
      stream: true,
      messages: [{ role: "user", content: "Reply with PONG_RECORD_OK" }],
    },
    null,
    2
  ),
  responses: JSON.stringify(
    {
      model: "DeepSeek-V4-Flash-Vision-Exp",
      stream: true,
      input: "Reply with PONG_RESPONSES_OK",
    },
    null,
    2
  ),
  message: JSON.stringify(
    {
      model: "DeepSeek-V4-Flash-Vision-Exp",
      max_tokens: 256,
      stream: true,
      messages: [{ role: "user", content: "Reply with PONG_ANTHROPIC_OK" }],
    },
    null,
    2
  ),
  gemini: JSON.stringify(
    {
      contents: [{ role: "user", parts: [{ text: "Reply with PONG_GEMINI_OK" }] }],
    },
    null,
    2
  ),
};

const PROVIDER_UPSTREAM_PLACEHOLDERS: Record<string, string> = {
  sglang: "http://127.0.0.1:30000",
  "volcengine-ark": "https://ark.cn-beijing.volces.com",
  vllm: "http://127.0.0.1:8000",
  "tensor-RT": "http://127.0.0.1:8000",
  openai: "https://api.openai.com",
  anthropic: "https://api.anthropic.com",
  google: "https://generativelanguage.googleapis.com",
  glm: "https://open.bigmodel.cn/api/paas",
};

function buildSampleCurl(provider: string): string {
  const base = (PROVIDER_UPSTREAM_PLACEHOLDERS[provider] || "http://127.0.0.1:30000").replace(/\/+$/, "");
  const endpointPath = provider === "volcengine-ark" ? "/api/v3/chat/completions" : "/v1/chat/completions";
  const sampleModel =
    provider === "volcengine-ark" ? "doubao-seed-2-0-mini-260428" : "DeepSeek-V4-Flash-Vision-Exp";
  return `curl -X POST '${base}${endpointPath}' \\
  -H 'Content-Type: application/json' \\
  -H 'Authorization: Bearer sk-your-upstream-key' \\
  -d '{"model":"${sampleModel}","stream":true,"messages":[{"role":"user","content":"Explain HTTP chunked SSE in one sentence"}]}'`;
}

function prettyJSON(val: unknown): string {
  if (val === undefined || val === null) return "";
  if (typeof val === "string") {
    try {
      return JSON.stringify(JSON.parse(val), null, 2);
    } catch {
      return val;
    }
  }
  return JSON.stringify(val, null, 2);
}

interface RecordPageProps {
  suites: TestSuite[];
  sseFaultTypes: FacetCount[];
  endpoints: StudioEndpoint[];
  initialUpstreamEndpointId?: string;
  externalDraft: Partial<RecordDraft> | null;
  onRecorded: (scenario: Scenario, curl: string) => void;
  onInspectScenario: (scenario: Scenario, curl: string) => void;
  onReplayScenario: (scenario: Scenario) => void;
  onManageEndpoints: () => void;
}

export function RecordPage({
  suites,
  sseFaultTypes,
  endpoints,
  initialUpstreamEndpointId,
  externalDraft,
  onRecorded,
  onInspectScenario,
  onReplayScenario,
  onManageEndpoints,
}: RecordPageProps) {
  const upstreamEndpoints = endpoints.filter((ep) => ep.kind === "upstream");
  const defaultUpstreamEp = upstreamEndpoints.find((ep) => ep.is_default) ?? upstreamEndpoints[0];

  const [upstreamEndpointId, setUpstreamEndpointId] = useState(
    initialUpstreamEndpointId || defaultUpstreamEp?.id || "__custom__"
  );
  const [upstreamTouched, setUpstreamTouched] = useState(false);
  const [name, setName] = useState("");
  const [suite, setSuite] = useState("recorded-studio");
  const [protocol, setProtocol] = useState<ProtocolKey>("chat");
  const [category, setCategory] = useState("");
  const [vendorOnly, setVendorOnly] = useState("");
  const [apiBaseUrl, setApiBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [showKey, setShowKey] = useState(false);
  const [model, setModel] = useState("DeepSeek-V4-Flash-Vision-Exp");
  const [reqPath, setReqPath] = useState("");
  const [reqQuery, setReqQuery] = useState("");
  const [requestBody, setRequestBody] = useState(DEFAULT_BODIES.chat);
  const [provider, setProvider] = useState("sglang");
  const [hasSSEFault, setHasSSEFault] = useState(false);
  const [sseFaultType, setSseFaultType] = useState("");
  const [hasTools, setHasTools] = useState(false);
  const [hasThinking, setHasThinking] = useState(false);
  const [hasMultimodal, setHasMultimodal] = useState(false);

  const [curlModalOpen, setCurlModalOpen] = useState(false);
  const [curlInput, setCurlInput] = useState("");
  const [curlParsing, setCurlParsing] = useState(false);
  const [curlError, setCurlError] = useState("");

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [sessionHistory, setSessionHistory] = useState<{ scenario: Scenario; curl: string }[]>([]);
  const [activeResult, setActiveResult] = useState<{ scenario: Scenario; curl: string } | null>(null);

  useEffect(() => {
    if (initialUpstreamEndpointId) {
      const ep = upstreamEndpoints.find((item) => item.id === initialUpstreamEndpointId);
      if (ep) {
        setUpstreamEndpointId(ep.id);
        setUpstreamTouched(true);
        if (ep.provider) setProvider(ep.provider);
        if (ep.default_model) setModel(ep.default_model);
      }
    }
  }, [initialUpstreamEndpointId, upstreamEndpoints]);

  useEffect(() => {
    if (upstreamEndpoints.length > 0 && upstreamEndpointId !== "__custom__") {
      if (!upstreamEndpoints.some((ep) => ep.id === upstreamEndpointId)) {
        setUpstreamEndpointId(defaultUpstreamEp?.id ?? "__custom__");
      }
    } else if (upstreamEndpoints.length > 0 && upstreamEndpointId === "__custom__" && !upstreamTouched) {
      if (defaultUpstreamEp) {
        setUpstreamEndpointId(defaultUpstreamEp.id);
        if (defaultUpstreamEp.provider) setProvider(defaultUpstreamEp.provider);
        if (defaultUpstreamEp.default_model) setModel(defaultUpstreamEp.default_model);
      }
    } else if (upstreamEndpoints.length === 0 && upstreamEndpointId !== "__custom__") {
      setUpstreamEndpointId("__custom__");
    }
  }, [upstreamEndpoints, upstreamEndpointId, defaultUpstreamEp, upstreamTouched]);

  useEffect(() => {
    if (!externalDraft) return;
    if (externalDraft.name !== undefined) setName(externalDraft.name);
    if (externalDraft.suite !== undefined) setSuite(externalDraft.suite);
    if (externalDraft.protocol !== undefined) setProtocol(externalDraft.protocol);
    if (externalDraft.category !== undefined) setCategory(externalDraft.category);
    if (externalDraft.vendorOnly !== undefined) setVendorOnly(externalDraft.vendorOnly);
    if (externalDraft.apiBaseUrl) {
      setUpstreamEndpointId("__custom__");
      setUpstreamTouched(true);
      setApiBaseUrl(externalDraft.apiBaseUrl);
    }
    if (externalDraft.model !== undefined) setModel(externalDraft.model);
    if (externalDraft.path !== undefined) setReqPath(externalDraft.path);
    if (externalDraft.query !== undefined) setReqQuery(externalDraft.query);
    if (externalDraft.requestBody !== undefined) setRequestBody(externalDraft.requestBody);
    if (externalDraft.provider !== undefined) setProvider(externalDraft.provider);
    if (externalDraft.hasSSEFault !== undefined) setHasSSEFault(externalDraft.hasSSEFault);
    if (externalDraft.sseFaultType !== undefined) setSseFaultType(externalDraft.sseFaultType);
    if (externalDraft.hasTools !== undefined) setHasTools(externalDraft.hasTools);
    if (externalDraft.hasThinking !== undefined) setHasThinking(externalDraft.hasThinking);
    if (externalDraft.hasMultimodal !== undefined) setHasMultimodal(externalDraft.hasMultimodal);
  }, [externalDraft]);

  const selectedUpstreamEp = upstreamEndpoints.find((ep) => ep.id === upstreamEndpointId) ?? null;

  function handleSelectUpstream(nextId: string) {
    setUpstreamEndpointId(nextId);
    setUpstreamTouched(true);
    const ep = upstreamEndpoints.find((item) => item.id === nextId);
    if (ep) {
      if (ep.provider) setProvider(ep.provider);
      if (ep.default_model) setModel(ep.default_model);
    }
  }

  function handleProtocolChange(next: ProtocolKey) {
    setProtocol(next);
    setReqPath("");
    setReqQuery("");
    setRequestBody(DEFAULT_BODIES[next]);
    if (next === "chat") setModel("DeepSeek-V4-Flash-Vision-Exp");
    if (next === "responses") setModel("DeepSeek-V4-Flash-Vision-Exp");
    if (next === "message") setModel("DeepSeek-V4-Flash-Vision-Exp");
    if (next === "gemini") setModel("gemini-2.5-pro");
  }

  function handleFormatBody() {
    try {
      const parsed = JSON.parse(requestBody);
      setRequestBody(JSON.stringify(parsed, null, 2));
      setError("");
    } catch (err) {
      setError("请求 JSON 格式不正确: " + (err instanceof Error ? err.message : String(err)));
    }
  }

  async function handleParseCurl() {
    if (!curlInput.trim()) return;
    setCurlParsing(true);
    setCurlError("");
    try {
      const parsed = await studioApi.parseCurl(curlInput);
      setUpstreamEndpointId("__custom__");
      setUpstreamTouched(true);
      setProtocol(parsed.protocol);
      setApiBaseUrl(parsed.api_base_url);
      setReqPath(parsed.path);
      setReqQuery(parsed.query ?? "");
      if (parsed.api_key) setApiKey(parsed.api_key);
      if (parsed.model) setModel(parsed.model);
      if (parsed.request_body) setRequestBody(parsed.request_body);
      if (parsed.provider) setProvider(parsed.provider);
      setHasSSEFault(parsed.has_sse_fault);
      setSseFaultType(parsed.sse_fault_type ?? "");
      setHasTools(parsed.has_tools);
      setHasThinking(parsed.has_thinking);
      setHasMultimodal(parsed.has_multimodal);
      setCurlModalOpen(false);
    } catch (err) {
      setCurlError(err instanceof Error ? err.message : String(err));
    } finally {
      setCurlParsing(false);
    }
  }

  async function handleExecuteRecord(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    let parsedBody: unknown;
    try {
      parsedBody = JSON.parse(requestBody);
    } catch (err) {
      setError("请求体必须是合法 JSON: " + (err instanceof Error ? err.message : String(err)));
      return;
    }

    const useCustomUpstream = upstreamEndpointId === "__custom__" || !selectedUpstreamEp;
    if (useCustomUpstream && !apiBaseUrl.trim()) {
      setError("请先配置或输入模型推理端点地址");
      return;
    }

    setSubmitting(true);
    try {
      const res = await studioApi.executeRecord({
        name: name.trim() || undefined,
        suite: suite.trim() || "recorded-studio",
        protocol,
        category: category || undefined,
        vendor_only: vendorOnly || undefined,
        upstream_endpoint_id: useCustomUpstream ? undefined : selectedUpstreamEp.id,
        api_base_url: useCustomUpstream ? apiBaseUrl.trim() : undefined,
        api_key: useCustomUpstream ? apiKey.trim() || undefined : undefined,
        model: model.trim() || undefined,
        path: reqPath.trim() || undefined,
        query: reqQuery.trim() || undefined,
        request_body: parsedBody,
        provider: provider.trim() || "sglang",
        has_sse_fault: hasSSEFault,
        sse_fault_type: hasSSEFault ? sseFaultType.trim() : "",
        has_tools: hasTools,
        has_thinking: hasThinking,
        has_multimodal: hasMultimodal,
      });
      setActiveResult(res);
      setSessionHistory((prev) => [res, ...prev.slice(0, 9)]);
      onRecorded(res.scenario, res.curl);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  }

  const upstreamSelectOptions: SelectOption[] = [
    ...upstreamEndpoints.map((ep) => ({
      value: ep.id,
      label: ep.name,
      hint: ep.base_url,
    })),
    { value: "__custom__", label: "自定义临时地址" },
  ];

  const activeFrames = activeResult?.scenario.response.sse_frames ?? [];
  const usageFrameCount = activeFrames.filter((f) => f.IsUsage).length;

  return (
    <>
      <header className="page-header">
        <h2 className="page-title">录制中心</h2>
        <div className="page-header-actions">
          <button
            type="button"
            className="btn btn-dashed"
            onClick={() => {
              setCurlError("");
              setCurlModalOpen(true);
            }}
          >
            <Terminal size={14} strokeWidth={1.6} />
            从 cURL 导入
          </button>
        </div>
      </header>

      <div className="record-page-grid">
        {/* Left Column: Request Composer */}
        <section aria-label="录制请求配置" className="panel-card workbench-card">
          <div className="workbench-header">
            <h3 className="workbench-title">
              <Radio size={15} strokeWidth={1.6} />
              请求参数与特征标注
            </h3>
            <button type="button" className="facet-clear-btn" onClick={onManageEndpoints}>
              <Settings2 size={12} strokeWidth={1.6} />
              管理端点
            </button>
          </div>

          <form onSubmit={(e) => void handleExecuteRecord(e)} className="form-stack">
            <div className="form-field">
              <span className="form-label">模型推理端点</span>
              {upstreamEndpoints.length > 0 ? (
                <ModernSelect
                  ariaLabel="选择模型推理端点"
                  value={upstreamEndpointId}
                  options={upstreamSelectOptions}
                  onValueChange={handleSelectUpstream}
                />
              ) : (
                <button
                  type="button"
                  className="btn btn-dashed"
                  style={{ width: "100%" }}
                  onClick={onManageEndpoints}
                >
                  <Plus size={13} strokeWidth={1.7} />
                  前往添加模型推理端点
                </button>
              )}
              {selectedUpstreamEp && (
                <div className="endpoint-inline-meta">
                  <code className="mono">{selectedUpstreamEp.base_url}</code>
                  {selectedUpstreamEp.provider && (
                    <span className="pill pill-category">
                      {formatProviderLabel(selectedUpstreamEp.provider)}
                    </span>
                  )}
                  {selectedUpstreamEp.has_api_key && (
                    <span className="pill mono">
                      <KeyRound size={10} strokeWidth={1.7} />
                      {selectedUpstreamEp.api_key_masked}
                    </span>
                  )}
                </div>
              )}
            </div>

            {(upstreamEndpointId === "__custom__" || upstreamEndpoints.length === 0) && (
              <>
                <label className="form-field">
                  <span className="form-label mono">API_BASE_URL</span>
                  <input
                    type="text"
                    aria-label="录制 API_BASE_URL"
                    className="text-input mono"
                    placeholder={PROVIDER_UPSTREAM_PLACEHOLDERS[provider] ?? "https://..."}
                    value={apiBaseUrl}
                    onChange={(e) => {
                      setApiBaseUrl(e.target.value);
                      setUpstreamTouched(true);
                    }}
                    required
                  />
                </label>

                <label className="form-field">
                  <span className="form-label mono">API_KEY</span>
                  <div className="password-wrap">
                    <input
                      type={showKey ? "text" : "password"}
                      aria-label="录制 API_KEY"
                      className="text-input mono"
                      placeholder="sk-..."
                      value={apiKey}
                      onChange={(e) => setApiKey(e.target.value)}
                    />
                    <button
                      type="button"
                      className="password-toggle"
                      onClick={() => setShowKey((v) => !v)}
                      aria-label={showKey ? "隐藏 API_KEY" : "显示 API_KEY"}
                    >
                      {showKey ? <EyeOff size={14} strokeWidth={1.5} /> : <Eye size={14} strokeWidth={1.5} />}
                    </button>
                  </div>
                </label>
              </>
            )}

            <div className="form-row-2">
              <div className="form-field">
                <span className="form-label">协议</span>
                <ModernSelect
                  ariaLabel="录制协议"
                  value={protocol}
                  options={PROTOCOL_OPTIONS}
                  onValueChange={(v) => handleProtocolChange(v as ProtocolKey)}
                />
              </div>

              <div className="form-field">
                <span className="form-label">Provider</span>
                <ModernSelect
                  ariaLabel="录制 Provider"
                  value={provider}
                  options={PROVIDER_OPTIONS}
                  onValueChange={setProvider}
                />
              </div>
            </div>

            <div className="form-row-2">
              <div className="form-field">
                <span className="form-label">功能模块</span>
                <ModernSelect
                  ariaLabel="录制功能模块"
                  value={category}
                  options={[{ value: "", label: "自动识别" }, ...CATEGORY_OPTIONS]}
                  onValueChange={setCategory}
                />
              </div>

              <div className="form-field">
                <span className="form-label">厂商特性</span>
                <ModernSelect
                  ariaLabel="录制厂商特性"
                  value={vendorOnly}
                  options={VENDOR_ONLY_OPTIONS}
                  onValueChange={setVendorOnly}
                />
              </div>
            </div>

            <div className="form-row-2">
              <label className="form-field">
                <span className="form-label">场景名称</span>
                <input
                  type="text"
                  aria-label="录制场景名称"
                  className="text-input"
                  placeholder="自动生成"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>

              <label className="form-field">
                <span className="form-label">归属测试集</span>
                <input
                  type="text"
                  list="studio-suite-options"
                  aria-label="归属测试集"
                  className="text-input mono"
                  value={suite}
                  onChange={(e) => setSuite(e.target.value)}
                />
                <datalist id="studio-suite-options">
                  <option value="recorded-studio" />
                  {suites.map((s) => (
                    <option key={s.id} value={s.id} />
                  ))}
                </datalist>
              </label>
            </div>

            <div className="form-row-2">
              <label className="form-field">
                <span className="form-label">Model</span>
                <input
                  type="text"
                  aria-label="录制 Model"
                  className="text-input mono"
                  value={model}
                  onChange={(e) => setModel(e.target.value)}
                />
              </label>

              <div className="form-field">
                <span className="form-label">请求路径</span>
                <input
                  type="text"
                  aria-label="自定义路径"
                  className="text-input mono"
                  placeholder={
                    PROTOCOL_OPTIONS.find((p) => p.value === protocol)?.hint ?? "/v1/chat/completions"
                  }
                  value={reqPath}
                  onChange={(e) => setReqPath(e.target.value)}
                />
              </div>
            </div>

            <div className="form-field">
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                <span className="form-label">请求体 JSON</span>
                <button type="button" className="facet-clear-btn" onClick={handleFormatBody}>
                  <Wand2 size={12} strokeWidth={1.5} />
                  格式化
                </button>
              </div>
              <textarea
                aria-label="录制请求 JSON"
                className="code-textarea"
                rows={10}
                value={requestBody}
                onChange={(e) => setRequestBody(e.target.value)}
              />
            </div>

            <div className="form-field">
              <span className="form-label">特征标签</span>
              <div className="trait-grid-inline">
                <div className="trait-checkbox-inline" onClick={() => setHasSSEFault((v) => !v)}>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="标注 SSE 异常"
                      checked={hasSSEFault}
                      onCheckedChange={setHasSSEFault}
                    />
                  </span>
                  <span>SSE 异常</span>
                </div>
                <div className="trait-checkbox-inline" onClick={() => setHasTools((v) => !v)}>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="标注工具调用"
                      checked={hasTools}
                      onCheckedChange={setHasTools}
                    />
                  </span>
                  <span>工具调用</span>
                </div>
                <div className="trait-checkbox-inline" onClick={() => setHasThinking((v) => !v)}>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="标注思考推理"
                      checked={hasThinking}
                      onCheckedChange={setHasThinking}
                    />
                  </span>
                  <span>思考推理</span>
                </div>
                <div className="trait-checkbox-inline" onClick={() => setHasMultimodal((v) => !v)}>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="标注多模态"
                      checked={hasMultimodal}
                      onCheckedChange={setHasMultimodal}
                    />
                  </span>
                  <span>多模态</span>
                </div>
              </div>
              {hasSSEFault && (
                <div style={{ marginTop: 6 }}>
                  <ModernSelect
                    ariaLabel="录制 SSE 异常细分类型"
                    value={sseFaultType}
                    options={[
                      { value: "", label: "自动识别" },
                      ...sseFaultTypes.map((ft) => ({ value: ft.key, label: ft.label })),
                      ...(sseFaultType && !sseFaultTypes.some((ft) => ft.key === sseFaultType)
                        ? [{ value: sseFaultType, label: sseFaultType }]
                        : []),
                    ]}
                    onValueChange={setSseFaultType}
                  />
                </div>
              )}
            </div>

            {error && <div className="banner-result err">{error}</div>}

            <div style={{ display: "flex", alignItems: "center", justifyContent: "flex-end", gap: 8 }}>
              <button type="submit" className="btn btn-primary" disabled={submitting}>
                <Radio size={14} strokeWidth={1.6} />
                {submitting ? "录制请求中..." : "执行录制并保存"}
              </button>
            </div>
          </form>
        </section>

        {/* Right Column: Live Response Preview + SSE Timeline + Session History */}
        <section aria-label="实时录制响应" className="panel-card workbench-card">
          <div className="workbench-header">
            <h3 className="workbench-title">
              <Sparkles size={15} strokeWidth={1.6} />
              实时响应与 SSE 帧检视
            </h3>
            {activeResult && (
              <div style={{ display: "flex", gap: 6 }}>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => onInspectScenario(activeResult.scenario, activeResult.curl)}
                >
                  <FileSearch size={13} strokeWidth={1.5} />
                  详情 / 编辑
                </button>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => onReplayScenario(activeResult.scenario)}
                >
                  <Play size={13} strokeWidth={1.5} />
                  前往回放
                </button>
              </div>
            )}
          </div>

          {!activeResult ? (
            <div className="empty-state" style={{ padding: "48px 20px" }}>
              <div style={{ marginBottom: 14, color: "var(--text-secondary)", fontWeight: 500 }}>
                等待录制响应
              </div>
              <button
                type="button"
                className="btn btn-dashed"
                onClick={() => {
                  setCurlInput(buildSampleCurl(provider));
                  setCurlError("");
                  setCurlModalOpen(true);
                }}
              >
                <Terminal size={13} strokeWidth={1.5} />
                载入示例 cURL
              </button>
            </div>
          ) : (
            <div className="form-stack">
              <div className="banner-result ok">
                <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, flexWrap: "wrap" }}>
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 6, fontWeight: 600, color: "var(--ok-text)" }}>
                    <CheckCircle2 size={15} strokeWidth={1.8} />
                    录制成功 · #{activeResult.scenario.seq_no} {activeResult.scenario.name}
                  </span>
                  <div style={{ display: "flex", gap: 6 }}>
                    <span className={`pill ${activeResult.scenario.response.status >= 400 ? "pill-fault" : "pill-ok"} tabular`}>
                      HTTP {activeResult.scenario.response.status}
                    </span>
                    <span className={`pill ${activeResult.scenario.wire_format === "SSE" ? "pill-sse" : "pill-json"}`}>
                      {activeResult.scenario.wire_format}
                    </span>
                    {activeResult.scenario.response.duration_ms ? (
                      <span className="pill tabular">
                        {activeResult.scenario.response.duration_ms.toFixed(1)} ms
                      </span>
                    ) : null}
                  </div>
                </div>
                {activeResult.scenario.response.thinking_preview && (
                  <div style={{ fontSize: 12, color: "var(--text-secondary)" }}>
                    <strong>思考:</strong> {activeResult.scenario.response.thinking_preview}
                  </div>
                )}
                {activeResult.scenario.response.text_preview && (
                  <div style={{ fontSize: 12, color: "var(--text-primary)" }}>
                    <strong>正文:</strong> {activeResult.scenario.response.text_preview}
                  </div>
                )}
              </div>

              {activeFrames.length > 0 ? (
                <div className="form-field">
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
                    <span className="form-label">
                      SSE 事件帧 ({activeFrames.length} 帧
                      {usageFrameCount > 0 ? ` · ${usageFrameCount} 个 Token计费帧` : ""})
                    </span>
                  </div>
                  <div className="sse-timeline" style={{ maxHeight: 380, overflowY: "auto" }}>
                    {activeFrames.map((f, i) => (
                      <div key={i} className="sse-frame-card">
                        <div className="sse-frame-head">
                          <span className="mono tabular">
                            #{i + 1} {f.Event ? `event: ${f.Event}` : "data"}
                          </span>
                          <div style={{ display: "flex", gap: 4 }}>
                            {f.IsUsage && (
                              <span
                                className="pill pill-usage"
                                title="该帧包含非空的真实 Token 用量统计"
                              >
                                Token计费帧
                              </span>
                            )}
                            {f.IsDone && (
                              <span className="pill pill-ok" title="SSE 流终止标记">
                                流结束
                              </span>
                            )}
                          </div>
                        </div>
                        <pre className="sse-frame-data">
                          {f.RawLine || (f.Comment ? `: ${f.Comment}` : f.Data)}
                        </pre>
                      </div>
                    ))}
                  </div>
                </div>
              ) : activeResult.scenario.response.json_body !== undefined ? (
                <div className="form-field">
                  <span className="form-label">JSON 响应体</span>
                  <pre className="code-block">{prettyJSON(activeResult.scenario.response.json_body)}</pre>
                </div>
              ) : (
                <div className="form-field">
                  <span className="form-label">原始响应体</span>
                  <pre className="code-block">{activeResult.scenario.response.raw_body || "(空响应体)"}</pre>
                </div>
              )}

              {sessionHistory.length > 1 && (
                <div className="form-field">
                  <span className="form-label">本次会话录制记录 ({sessionHistory.length})</span>
                  <div className="history-list" style={{ maxHeight: 160 }}>
                    {sessionHistory.map((entry) => (
                      <button
                        key={entry.scenario.id}
                        type="button"
                        className={`history-item ${activeResult.scenario.id === entry.scenario.id ? "active" : ""}`}
                        onClick={() => setActiveResult(entry)}
                      >
                        <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                          #{entry.scenario.seq_no} {entry.scenario.name}
                        </span>
                        <span className="pill mono tabular">
                          {entry.scenario.response.status} {entry.scenario.wire_format}
                        </span>
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </section>
      </div>

      {/* Import from cURL Modal */}
      {curlModalOpen && (
        <div
          className="modal-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="从 cURL 导入"
          onClick={() => setCurlModalOpen(false)}
        >
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
              <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>从 cURL 导入请求</h3>
              <button
                type="button"
                className="facet-clear-btn"
                onClick={() => setCurlInput(buildSampleCurl(provider))}
              >
                填入示例 cURL
              </button>
            </div>
            <textarea
              aria-label="粘贴 cURL 命令"
              className="code-textarea"
              rows={7}
              placeholder="curl -X POST 'https://.../v1/chat/completions' -H 'Authorization: Bearer ...' -d '{...}'"
              value={curlInput}
              onChange={(e) => setCurlInput(e.target.value)}
            />
            {curlError && <div className="banner-result err">{curlError}</div>}
            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
              <button type="button" className="btn" onClick={() => setCurlModalOpen(false)}>
                取消
              </button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={curlParsing || !curlInput.trim()}
                onClick={() => void handleParseCurl()}
              >
                {curlParsing ? "解析中..." : "解析并填充表单"}
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
