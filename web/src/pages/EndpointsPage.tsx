import { useState } from "react";
import {
  Activity,
  Cpu,
  Eye,
  EyeOff,
  Globe,
  KeyRound,
  Pencil,
  Play,
  Plus,
  Radio,
  Star,
  Trash2,
} from "lucide-react";
import { studioApi } from "../api/client";
import { ModernCheckbox } from "../components/ui/Checkbox";
import { ModernSelect, type SelectOption } from "../components/ui/Select";
import { formatProviderLabel } from "../utils/labels";
import type {
  EndpointKind,
  EndpointPathMode,
  StudioEndpoint,
} from "../types/studio";

interface EndpointsPageProps {
  endpoints: StudioEndpoint[];
  onEndpointsChanged: () => Promise<void>;
  onRecordWithUpstream: (upstreamEndpointId: string) => void;
  onRunReplayWithTarget: (targetEndpointId: string) => void;
  onNotice: (msg: string) => void;
}

const KIND_OPTIONS: SelectOption[] = [
  { value: "upstream", label: "模型推理端点" },
  { value: "target", label: "被测试端点" },
];

const PROVIDER_OPTIONS: SelectOption[] = [
  { value: "sglang", label: "sglang" },
  { value: "volcengine-ark", label: "火山方舟", hint: "Volcengine Ark" },
  { value: "vllm", label: "vllm" },
  { value: "tensor-RT", label: "tensor-RT" },
  { value: "openai", label: "openai" },
  { value: "anthropic", label: "anthropic" },
  { value: "google", label: "google" },
  { value: "glm", label: "glm" },
];

const PROVIDER_PLACEHOLDERS: Record<string, string> = {
  sglang: "http://127.0.0.1:30000",
  "volcengine-ark": "https://ark.cn-beijing.volces.com",
  vllm: "http://127.0.0.1:8000",
  "tensor-RT": "http://127.0.0.1:8000",
  openai: "https://api.openai.com",
  anthropic: "https://api.anthropic.com",
  google: "https://generativelanguage.googleapis.com",
  glm: "https://open.bigmodel.cn/api/paas",
};

const PATH_MODE_OPTIONS: SelectOption[] = [
  { value: "recorded", label: "原录制路径" },
  { value: "standard_v1", label: "统一标准 /v1 路径" },
];

export function EndpointsPage({
  endpoints,
  onEndpointsChanged,
  onRecordWithUpstream,
  onRunReplayWithTarget,
  onNotice,
}: EndpointsPageProps) {
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<StudioEndpoint | null>(null);
  const [kind, setKind] = useState<EndpointKind>("upstream");
  const [provider, setProvider] = useState("volcengine-ark");
  const [name, setName] = useState("");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [clearApiKey, setClearApiKey] = useState(false);
  const [showKey, setShowKey] = useState(false);
  const [defaultModel, setDefaultModel] = useState("");
  const [pathMode, setPathMode] = useState<EndpointPathMode>("recorded");
  const [headersText, setHeadersText] = useState("");
  const [isDefault, setIsDefault] = useState(true);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");
  const [pingingId, setPingingId] = useState("");

  const upstreamEndpoints = endpoints.filter((ep) => ep.kind === "upstream");
  const targetEndpoints = endpoints.filter((ep) => ep.kind === "target");

  function openCreate(initialKind: EndpointKind) {
    setEditing(null);
    setKind(initialKind);
    setProvider("volcengine-ark");
    setName("");
    setBaseUrl("");
    setApiKey("");
    setClearApiKey(false);
    setShowKey(false);
    setDefaultModel("");
    setPathMode("recorded");
    setHeadersText("");
    setIsDefault(true);
    setFormError("");
    setModalOpen(true);
  }

  function openEdit(ep: StudioEndpoint) {
    setEditing(ep);
    setKind(ep.kind);
    setProvider(ep.provider || "sglang");
    setName(ep.name);
    setBaseUrl(ep.base_url);
    setApiKey("");
    setClearApiKey(false);
    setShowKey(false);
    setDefaultModel(ep.default_model ?? "");
    setPathMode(ep.path_mode ?? "recorded");
    setHeadersText(ep.headers && Object.keys(ep.headers).length > 0 ? JSON.stringify(ep.headers, null, 2) : "");
    setIsDefault(ep.is_default);
    setFormError("");
    setModalOpen(true);
  }

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setFormError("");
    let parsedHeaders: Record<string, string> | undefined;
    if (headersText.trim()) {
      try {
        const obj = JSON.parse(headersText);
        if (!obj || typeof obj !== "object" || Array.isArray(obj)) {
          setFormError("自定义请求头必须是 JSON 对象");
          return;
        }
        parsedHeaders = Object.fromEntries(
          Object.entries(obj as Record<string, unknown>).map(([k, v]) => [k, String(v)])
        );
      } catch (err) {
        setFormError("自定义请求头 JSON 格式不正确: " + (err instanceof Error ? err.message : String(err)));
        return;
      }
    } else if (editing) {
      parsedHeaders = {};
    }

    setSaving(true);
    try {
      if (editing) {
        await studioApi.updateEndpoint(editing.id, {
          name: name.trim(),
          kind,
          provider: kind === "upstream" ? provider : "",
          base_url: baseUrl.trim(),
          api_key: apiKey.trim() || undefined,
          clear_api_key: clearApiKey || undefined,
          default_model: defaultModel.trim(),
          path_mode: kind === "target" ? pathMode : "recorded",
          headers: parsedHeaders,
          is_default: isDefault,
        });
        onNotice(`已更新端点「${name.trim()}」`);
      } else {
        await studioApi.upsertEndpoint({
          name: name.trim(),
          kind,
          provider: kind === "upstream" ? provider : undefined,
          base_url: baseUrl.trim(),
          api_key: apiKey.trim() || undefined,
          default_model: defaultModel.trim() || undefined,
          path_mode: kind === "target" ? pathMode : "recorded",
          headers: parsedHeaders,
          is_default: isDefault,
        });
        onNotice(`已新增${kind === "upstream" ? "模型推理端点" : "被测试端点"}「${name.trim()}」`);
      }
      setModalOpen(false);
      await onEndpointsChanged();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  async function handlePing(ep: StudioEndpoint) {
    setPingingId(ep.id);
    try {
      const updated = await studioApi.pingEndpoint(ep.id);
      await onEndpointsChanged();
      onNotice(
        updated.last_check_status === "ok"
          ? `${updated.name} 连通正常 (${(updated.last_check_latency_ms ?? 0).toFixed(1)} ms)`
          : `${updated.name} 探测异常: ${updated.last_check_detail || "不可达"}`
      );
    } catch (err) {
      onNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setPingingId("");
    }
  }

  async function handleSetDefault(ep: StudioEndpoint) {
    try {
      await studioApi.updateEndpoint(ep.id, { is_default: true });
      await onEndpointsChanged();
      onNotice(`已将「${ep.name}」设为默认${ep.kind === "upstream" ? "模型推理端点" : "被测试端点"}`);
    } catch (err) {
      onNotice(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleDelete(ep: StudioEndpoint) {
    try {
      await studioApi.deleteEndpoint(ep.id);
      await onEndpointsChanged();
      onNotice(`已删除端点「${ep.name}」`);
    } catch (err) {
      onNotice(err instanceof Error ? err.message : String(err));
    }
  }

  function renderEndpointCard(ep: StudioEndpoint) {
    const dotClass =
      ep.last_check_status === "ok"
        ? "status-dot"
        : ep.last_check_status === "error"
          ? "status-dot err"
          : "status-dot muted";

    return (
      <article key={ep.id} className={`endpoint-card ${ep.is_default ? "is-default" : ""}`}>
        <div className="endpoint-card-head">
          <div className="endpoint-card-title-row">
            <span className={dotClass} title={ep.last_check_detail || "未检测"} />
            <span className="endpoint-card-name">{ep.name}</span>
            {ep.is_default && <span className="pill pill-sse">默认</span>}
            {ep.kind === "upstream" && ep.provider && (
              <span className="pill pill-category">{formatProviderLabel(ep.provider)}</span>
            )}
            {ep.kind === "target" && ep.path_mode === "standard_v1" && (
              <span className="pill pill-category">标准 /v1 路径</span>
            )}
            {ep.has_api_key && (
              <span className="pill mono" title="已配置鉴权密钥">
                <KeyRound size={10} strokeWidth={1.7} />
                {ep.api_key_masked || "已配置"}
              </span>
            )}
            {ep.default_model && <span className="pill mono">{ep.default_model}</span>}
          </div>
        </div>

        <div className="endpoint-card-url">
          <code className="mono">{ep.base_url}</code>
          {ep.last_check_status && (
            <span className={`pill tabular ${ep.last_check_status === "ok" ? "pill-ok" : "pill-fault"}`}>
              {ep.last_check_latency_ms !== undefined ? `${ep.last_check_latency_ms.toFixed(1)} ms · ` : ""}
              {ep.last_check_detail || (ep.last_check_status === "ok" ? "在线" : "不可达")}
            </span>
          )}
        </div>

        <div className="endpoint-card-actions">
          <button
            type="button"
            className="btn btn-xs"
            disabled={pingingId === ep.id}
            onClick={() => void handlePing(ep)}
          >
            <Activity size={12} strokeWidth={1.6} />
            {pingingId === ep.id ? "检测中..." : "连通检测"}
          </button>

          {ep.kind === "upstream" ? (
            <button
              type="button"
              className="btn btn-primary btn-xs"
              onClick={() => onRecordWithUpstream(ep.id)}
            >
              <Radio size={12} strokeWidth={1.6} />
              去录制
            </button>
          ) : (
            <button
              type="button"
              className="btn btn-primary btn-xs"
              onClick={() => onRunReplayWithTarget(ep.id)}
            >
              <Play size={12} strokeWidth={1.6} />
              去回放
            </button>
          )}

          {!ep.is_default && (
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => void handleSetDefault(ep)}
            >
              <Star size={12} strokeWidth={1.6} />
              设为默认
            </button>
          )}

          <button
            type="button"
            className="btn btn-icon-only"
            title="编辑端点"
            aria-label={`编辑端点 ${ep.name}`}
            onClick={() => openEdit(ep)}
          >
            <Pencil size={12} strokeWidth={1.6} />
          </button>

          <button
            type="button"
            className="btn btn-icon-only btn-danger-ghost"
            title="删除端点"
            aria-label={`删除端点 ${ep.name}`}
            onClick={() => void handleDelete(ep)}
          >
            <Trash2 size={12} strokeWidth={1.6} />
          </button>
        </div>
      </article>
    );
  }

  return (
    <>
      <header className="page-header">
        <h2 className="page-title">端点管理</h2>
        <div className="page-header-actions">
          <button type="button" className="btn" onClick={() => openCreate("upstream")}>
            <Plus size={14} strokeWidth={1.7} />
            新增推理端点
          </button>
          <button type="button" className="btn btn-primary" onClick={() => openCreate("target")}>
            <Plus size={14} strokeWidth={1.7} />
            新增被测端点
          </button>
        </div>
      </header>

      <div className="endpoints-page-grid">
        <section className="panel-card workbench-card" aria-label="模型推理端点列表">
          <div className="workbench-header">
            <h3 className="workbench-title">
              <Cpu size={15} strokeWidth={1.6} />
              模型推理端点
              <span className="pill tabular">{upstreamEndpoints.length}</span>
            </h3>
          </div>
          {upstreamEndpoints.length === 0 ? (
            <div className="empty-state">暂无模型推理端点</div>
          ) : (
            <div className="endpoint-list">{upstreamEndpoints.map(renderEndpointCard)}</div>
          )}
        </section>

        <section className="panel-card workbench-card" aria-label="被测试端点列表">
          <div className="workbench-header">
            <h3 className="workbench-title">
              <Globe size={15} strokeWidth={1.6} />
              被测试端点
              <span className="pill tabular">{targetEndpoints.length}</span>
            </h3>
          </div>
          {targetEndpoints.length === 0 ? (
            <div className="empty-state">暂无被测试端点</div>
          ) : (
            <div className="endpoint-list">{targetEndpoints.map(renderEndpointCard)}</div>
          )}
        </section>
      </div>

      {modalOpen && (
        <div
          className="modal-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="端点配置"
          onClick={() => setModalOpen(false)}
        >
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <h3 style={{ margin: 0, fontSize: 15, fontWeight: 600 }}>
              {editing ? "编辑端点" : kind === "upstream" ? "新增模型推理端点" : "新增被测端点"}
            </h3>

            <form onSubmit={(e) => void handleSubmit(e)} className="form-stack">
              <div className="form-row-2">
                <div className="form-field">
                  <span className="form-label">端点类型</span>
                  <ModernSelect
                    ariaLabel="端点类型"
                    value={kind}
                    options={KIND_OPTIONS}
                    onValueChange={(v) => setKind(v as EndpointKind)}
                  />
                </div>

                <label className="form-field">
                  <span className="form-label">名称</span>
                  <input
                    type="text"
                    aria-label="端点名称"
                    className="text-input"
                    placeholder={kind === "upstream" ? "火山方舟 (北京)" : "本地网关 (8080)"}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    required
                  />
                </label>
              </div>

              {kind === "upstream" && (
                <div className="form-row-2">
                  <div className="form-field">
                    <span className="form-label">Provider</span>
                    <ModernSelect
                      ariaLabel="端点 Provider"
                      value={provider}
                      options={PROVIDER_OPTIONS}
                      onValueChange={setProvider}
                    />
                  </div>

                  <label className="form-field">
                    <span className="form-label">默认 Model</span>
                    <input
                      type="text"
                      aria-label="默认 Model"
                      className="text-input mono"
                      placeholder={
                        provider === "volcengine-ark"
                          ? "doubao-seed-2-0-mini-260428"
                          : "DeepSeek-V4-Flash-Vision-Exp"
                      }
                      value={defaultModel}
                      onChange={(e) => setDefaultModel(e.target.value)}
                    />
                  </label>
                </div>
              )}

              <label className="form-field">
                <span className="form-label mono">Base URL</span>
                <input
                  type="text"
                  aria-label="端点 Base URL"
                  className="text-input mono"
                  placeholder={
                    kind === "upstream"
                      ? PROVIDER_PLACEHOLDERS[provider] ?? "https://..."
                      : "http://127.0.0.1:8080"
                  }
                  value={baseUrl}
                  onChange={(e) => setBaseUrl(e.target.value)}
                  required
                />
              </label>

              <div className="form-field">
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                  <span className="form-label mono">API_KEY</span>
                  {editing?.has_api_key && !clearApiKey && (
                    <button
                      type="button"
                      className="facet-clear-btn"
                      onClick={() => {
                        setClearApiKey(true);
                        setApiKey("");
                      }}
                    >
                      清除已存密钥
                    </button>
                  )}
                </div>
                <div className="password-wrap">
                  <input
                    type={showKey ? "text" : "password"}
                    aria-label="端点 API_KEY"
                    className="text-input mono"
                    placeholder={
                      editing?.has_api_key && !clearApiKey
                        ? `${editing.api_key_masked || "****"}`
                        : "sk-..."
                    }
                    value={apiKey}
                    onChange={(e) => {
                      setApiKey(e.target.value);
                      if (e.target.value) setClearApiKey(false);
                    }}
                  />
                  <button
                    type="button"
                    className="password-toggle"
                    onClick={() => setShowKey((v) => !v)}
                    aria-label={showKey ? "隐藏密钥" : "显示密钥"}
                  >
                    {showKey ? <EyeOff size={14} strokeWidth={1.5} /> : <Eye size={14} strokeWidth={1.5} />}
                  </button>
                </div>
              </div>

              {kind === "target" && (
                <div className="form-row-2">
                  <label className="form-field">
                    <span className="form-label">默认 Model</span>
                    <input
                      type="text"
                      aria-label="默认 Model"
                      className="text-input mono"
                      placeholder="默认原模型"
                      value={defaultModel}
                      onChange={(e) => setDefaultModel(e.target.value)}
                    />
                  </label>

                  <div className="form-field">
                    <span className="form-label">路径模式</span>
                    <ModernSelect
                      ariaLabel="路径模式"
                      value={pathMode}
                      options={PATH_MODE_OPTIONS}
                      onValueChange={(v) => setPathMode(v as EndpointPathMode)}
                    />
                  </div>
                </div>
              )}

              <label className="form-field">
                <span className="form-label">自定义请求头 JSON</span>
                <textarea
                  aria-label="自定义请求头 JSON"
                  className="code-textarea"
                  rows={2}
                  placeholder='{"X-Tenant-Id": "default"}'
                  value={headersText}
                  onChange={(e) => setHeadersText(e.target.value)}
                />
              </label>

              <div className="trait-checkbox-inline" onClick={() => setIsDefault((v) => !v)}>
                <span onClick={(e) => e.stopPropagation()}>
                  <ModernCheckbox
                    ariaLabel="设为默认端点"
                    checked={isDefault}
                    onCheckedChange={setIsDefault}
                  />
                </span>
                <span>设为默认{kind === "upstream" ? "模型推理端点" : "被测试端点"}</span>
              </div>

              {formError && <div className="banner-result err">{formError}</div>}

              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
                <button type="button" className="btn" onClick={() => setModalOpen(false)}>
                  取消
                </button>
                <button type="submit" className="btn btn-primary" disabled={saving}>
                  {saving ? "保存中..." : "保存端点"}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </>
  );
}
