import { useEffect, useState } from "react";
import { ArrowDownToLine, Braces, Check, Copy, Info, Play, Save, X } from "lucide-react";
import { AssertionEditor } from "./AssertionEditor";
import { ModernCheckbox } from "./ui/Checkbox";
import { ModernSelect } from "./ui/Select";
import {
  CATEGORY_OPTIONS,
  VENDOR_ONLY_OPTIONS,
  formatCategoryLabel,
  formatProviderLabel,
  formatSuiteLabel,
  formatThinkingEffectLabel,
  formatThinkingIntentLabel,
  formatThinkingLevelLabel,
  formatThinkingMechanismLabel,
  formatVendorOnlyLabel,
} from "../utils/labels";
import type { FacetCount, NegativeAction, ProtocolKey, Scenario, ScenarioAssertion, TestSuite } from "../types/studio";

export type DrawerTab = "request" | "response" | "assertions" | "edit";

interface PayloadDrawerProps {
  open: boolean;
  loading: boolean;
  tab: DrawerTab;
  scenario: Scenario | null;
  curl: string;
  suites: TestSuite[];
  sseFaultTypes: FacetCount[];
  onClose: () => void;
  onTabChange: (tab: DrawerTab) => void;
  onLoadIntoRecorder: (sc: Scenario) => void;
  onQuickReplay: (sc: Scenario) => void;
  onSaveEdit: (id: string, patch: Record<string, unknown>) => Promise<void>;
}

const PROTOCOL_OPTIONS = [
  { value: "chat", label: "chat" },
  { value: "responses", label: "Responses" },
  { value: "message", label: "message" },
  { value: "gemini", label: "gemini" },
];

const NEGATIVE_ACTION_OPTIONS = [
  { value: "", label: "无 (非专门负例)" },
  { value: "invalid", label: "错传 (非法/越界值)" },
  { value: "missing", label: "漏传 (缺失必填项)" },
  { value: "extra", label: "多传 (未知/跨协议字段)" },
];

const NEGATIVE_ACTION_META: Record<string, { label: string; cls: string }> = {
  extra: { label: "多传", cls: "pill-neg-extra" },
  missing: { label: "漏传", cls: "pill-neg-missing" },
  invalid: { label: "错传", cls: "pill-neg-invalid" },
};

const THINKING_EFFECT_CLASS: Record<string, string> = {
  thought: "pill-effect-thought",
  suppressed: "pill-effect-suppressed",
  silent_noop: "pill-effect-noop",
  rejected: "pill-effect-rejected",
};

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

function tryFormatFrameJSON(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed || (trimmed[0] !== "{" && trimmed[0] !== "[")) {
    return null;
  }
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return null;
  }
}

export function PayloadDrawer({
  open,
  loading,
  tab,
  scenario,
  curl,
  suites,
  sseFaultTypes,
  onClose,
  onTabChange,
  onLoadIntoRecorder,
  onQuickReplay,
  onSaveEdit,
}: PayloadDrawerProps) {
  const [copied, setCopied] = useState(false);
  const [turnIdx, setTurnIdx] = useState(0);
  const [prettyFrames, setPrettyFrames] = useState<Record<number, boolean>>({});
  const [prettyAllFrames, setPrettyAllFrames] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState("");

  // Edit form state
  const [editName, setEditName] = useState("");
  const [editDesc, setEditDesc] = useState("");
  const [editNote, setEditNote] = useState("");
  const [editNegAction, setEditNegAction] = useState<"" | NegativeAction>("");
  const [editNegField, setEditNegField] = useState("");
  const [editNegValue, setEditNegValue] = useState("");
  const [editNegViolation, setEditNegViolation] = useState("");
  const [editSuite, setEditSuite] = useState("");
  const [editProvider, setEditProvider] = useState("");
  const [editProtocol, setEditProtocol] = useState<ProtocolKey>("chat");
  const [editCategory, setEditCategory] = useState("");
  const [editVendorOnly, setEditVendorOnly] = useState("");
  const [editModel, setEditModel] = useState("");
  const [editSSEFault, setEditSSEFault] = useState(false);
  const [editSSEFaultType, setEditSSEFaultType] = useState("");
  const [editTools, setEditTools] = useState(false);
  const [editThinking, setEditThinking] = useState(false);
  const [editMultimodal, setEditMultimodal] = useState(false);

  useEffect(() => {
    setTurnIdx(0);
    setPrettyFrames({});
    setPrettyAllFrames(false);
    setSaveError("");
    if (!scenario) return;
    setEditName(scenario.name);
    setEditDesc(scenario.description ?? "");
    setEditNote(scenario.note ?? "");
    setEditNegAction(scenario.negative_spec?.action ?? "");
    setEditNegField(scenario.negative_spec?.field ?? "");
    setEditNegValue(scenario.negative_spec?.value ?? "");
    setEditNegViolation(scenario.negative_spec?.violation ?? "");
    setEditSuite(scenario.suite);
    setEditProvider(scenario.provider);
    setEditProtocol(scenario.protocol);
    setEditCategory(scenario.category ?? "s1_basic");
    setEditVendorOnly(scenario.vendor_only ?? "");
    setEditModel(scenario.model ?? "");
    setEditSSEFault(scenario.has_sse_fault);
    setEditSSEFaultType(scenario.sse_fault_type ?? "");
    setEditTools(scenario.has_tools);
    setEditThinking(scenario.has_thinking);
    setEditMultimodal(scenario.has_multimodal);
  }, [scenario]);

  if (!open) return null;

  async function handleCopyCurl() {
    if (!curl) return;
    try {
      await navigator.clipboard.writeText(curl);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      // ignore clipboard errors in headless environments
    }
  }

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    if (!scenario) return;
    setSaving(true);
    setSaveError("");
    try {
      await onSaveEdit(scenario.id, {
        name: editName,
        description: editDesc,
        note: editNote,
        ...(editNegAction
          ? {
              negative_spec: {
                action: editNegAction,
                field: editNegField.trim(),
                value: editNegValue.trim(),
                violation: editNegViolation.trim(),
              },
            }
          : { clear_negative_spec: true }),
        suite: editSuite,
        provider: editProvider,
        protocol: editProtocol,
        category: editCategory,
        vendor_only: editVendorOnly,
        model: editModel,
        has_sse_fault: editSSEFault,
        sse_fault_type: editSSEFaultType,
        has_tools: editTools,
        has_thinking: editThinking,
        has_multimodal: editMultimodal,
      });
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  async function handleSaveAssertions(nextAssertions: ScenarioAssertion[]) {
    if (!scenario) return;
    await onSaveEdit(scenario.id, {
      ...scenario,
      assertions: nextAssertions,
    });
  }

  const activeTurn = scenario?.turns && scenario.turns.length > 0 ? scenario.turns[turnIdx] : null;
  const activeStatus = activeTurn ? activeTurn.response.status : scenario?.response.status ?? 200;
  const activeFrames = activeTurn
    ? activeTurn.response.sse_frames ?? []
    : scenario?.response.sse_frames ?? [];
  const activeJSONResp = activeTurn ? activeTurn.response.json_body : scenario?.response.json_body;
  const usageFrameCount = activeFrames.filter((f) => f.IsUsage).length;
  const hasAnyJSONFrame = activeFrames.some(
    (f) => tryFormatFrameJSON(f.RawLine || (f.Comment ? "" : f.Data)) !== null
  );

  function toggleFramePretty(idx: number) {
    setPrettyFrames((prev) => ({
      ...prev,
      [idx]: !(prev[idx] ?? prettyAllFrames),
    }));
  }

  function toggleAllFramesPretty() {
    const next = !prettyAllFrames;
    setPrettyAllFrames(next);
    setPrettyFrames({});
  }

  const suiteOptions = suites.some((s) => s.id === editSuite)
    ? suites.map((s) => ({ value: s.id, label: formatSuiteLabel(s.id), count: s.scenario_count }))
    : editSuite
      ? [{ value: editSuite, label: formatSuiteLabel(editSuite) }, ...suites.map((s) => ({ value: s.id, label: formatSuiteLabel(s.id), count: s.scenario_count }))]
      : suites.map((s) => ({ value: s.id, label: formatSuiteLabel(s.id), count: s.scenario_count }));

  const sseFaultOptions = [
    { value: "", label: "未指定细分类型" },
    ...sseFaultTypes.map((ft) => ({ value: ft.key, label: ft.label })),
    ...(editSSEFaultType && !sseFaultTypes.some((ft) => ft.key === editSSEFaultType)
      ? [{ value: editSSEFaultType, label: editSSEFaultType }]
      : []),
  ];

  return (
    <div
      className="overlay-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="场景详情抽屉"
      onClick={onClose}
    >
      <div className="drawer-panel" onClick={(e) => e.stopPropagation()}>
        <div className="drawer-header">
          <div style={{ minWidth: 0, flex: 1 }}>
            <div style={{ display: "flex", alignItems: "center", gap: 6, marginBottom: 6, flexWrap: "wrap" }}>
              <span className="pill mono">#{scenario?.seq_no ?? "-"}</span>
              {scenario?.case_id && <span className="pill mono">{scenario.case_id}</span>}
              {scenario && <span className="pill">{formatProviderLabel(scenario.provider)}</span>}
              {scenario && <span className="pill">{scenario.protocol}</span>}
              {scenario && (
                <span className={`pill ${scenario.wire_format === "SSE" ? "pill-sse" : "pill-json"}`}>
                  {scenario.wire_format}
                </span>
              )}
              {scenario?.category && (
                <span className="pill pill-category">{formatCategoryLabel(scenario.category)}</span>
              )}
              {scenario?.vendor_only && (
                <span className={`pill ${scenario.vendor_only === "doubao" ? "pill-doubao" : "pill-vendor"}`}>
                  {formatVendorOnlyLabel(scenario.vendor_only)}
                </span>
              )}
            </div>
            <h3 style={{ margin: 0, fontSize: 15, fontWeight: 600, overflowWrap: "anywhere" }}>
              {loading ? "加载场景详情..." : scenario?.name ?? "未选择场景"}
            </h3>
            {scenario?.description && scenario.description !== scenario.name && (
              <div style={{ fontSize: 12, color: "var(--text-secondary)", marginTop: 4 }}>
                {scenario.description}
              </div>
            )}
            {scenario?.negative_spec && (
              <div className="cell-neg-spec" style={{ marginTop: 6 }}>
                <span
                  className={`pill ${(NEGATIVE_ACTION_META[scenario.negative_spec.action] ?? NEGATIVE_ACTION_META.invalid).cls}`}
                >
                  {(NEGATIVE_ACTION_META[scenario.negative_spec.action] ?? NEGATIVE_ACTION_META.invalid).label}
                </span>
                <code className="neg-spec-code mono">
                  {scenario.negative_spec.field}
                  {scenario.negative_spec.value ? ` = ${scenario.negative_spec.value}` : ""}
                </code>
                {scenario.negative_spec.violation && (
                  <span className="pill pill-neg-violation">{scenario.negative_spec.violation}</span>
                )}
              </div>
            )}
            {scenario?.thinking_spec && (
              <div className="cell-think-spec" style={{ marginTop: 6 }}>
                <span className="pill pill-think-intent">
                  {formatThinkingIntentLabel(scenario.thinking_spec.intent)}
                </span>
                <span className="pill pill-think-mech">
                  {formatThinkingMechanismLabel(scenario.thinking_spec.mechanism)}
                </span>
                <span className="pill pill-think-level">
                  {formatThinkingLevelLabel(scenario.thinking_spec.level)}
                </span>
                {scenario.thinking_spec.effect && (
                  <span
                    className={`pill ${THINKING_EFFECT_CLASS[scenario.thinking_spec.effect] ?? ""}`}
                  >
                    {formatThinkingEffectLabel(scenario.thinking_spec.effect)}
                  </span>
                )}
              </div>
            )}
            {scenario?.note && (
              <div className="drawer-note-box">
                <Info size={13} strokeWidth={1.75} className="drawer-note-icon" />
                <span>{scenario.note}</span>
              </div>
            )}
          </div>
          <div style={{ display: "flex", gap: 6, flexShrink: 0 }}>
            {scenario && (
              <>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => onLoadIntoRecorder(scenario)}
                  title="载入到「录制中心」编辑并重新录制"
                >
                  <ArrowDownToLine size={13} strokeWidth={1.5} />
                  载入录制
                </button>
                <button
                  type="button"
                  className="btn btn-primary btn-xs"
                  onClick={() => onQuickReplay(scenario)}
                >
                  <Play size={13} strokeWidth={1.5} />
                  回放
                </button>
              </>
            )}
            <button type="button" className="btn btn-icon-only" onClick={onClose} aria-label="关闭抽屉">
              <X size={15} strokeWidth={1.5} />
            </button>
          </div>
        </div>

        <div className="drawer-tabs">
          <button
            type="button"
            className={`drawer-tab ${tab === "request" ? "active" : ""}`}
            onClick={() => onTabChange("request")}
          >
            请求详情
          </button>
          <button
            type="button"
            className={`drawer-tab ${tab === "response" ? "active" : ""}`}
            onClick={() => onTabChange("response")}
          >
            响应详情{" "}
            {scenario && scenario.response.frame_count > 0
              ? `(${scenario.response.frame_count} SSE 帧)`
              : ""}
          </button>
          <button
            type="button"
            className={`drawer-tab ${tab === "assertions" ? "active" : ""}`}
            onClick={() => onTabChange("assertions")}
          >
            <span className="tabular">
              断言 ({scenario?.assertions?.length ?? 0})
            </span>
          </button>
          <button
            type="button"
            className={`drawer-tab ${tab === "edit" ? "active" : ""}`}
            onClick={() => onTabChange("edit")}
          >
            场景管理与标签
          </button>
        </div>

        <div className="drawer-body">
          {loading || !scenario ? (
            <div className="empty-state">正在读取完整请求与响应负载...</div>
          ) : tab === "request" ? (
            <>
              <div className="form-field">
                <span className="form-label">Endpoint</span>
                <div className="code-block" style={{ maxHeight: 60 }}>
                  {scenario.request.method || "POST"} {scenario.request.path}
                  {scenario.request.query ? `?${scenario.request.query}` : ""}
                </div>
              </div>

              {scenario.request.headers && Object.keys(scenario.request.headers).length > 0 && (
                <div className="form-field">
                  <span className="form-label">请求头</span>
                  <table className="kv-table">
                    <tbody>
                      {Object.entries(scenario.request.headers).map(([k, v]) => (
                        <tr key={k}>
                          <td>{k}</td>
                          <td className="mono">{v}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}

              <div className="form-field">
                <span className="form-label">请求体</span>
                <pre className="code-block">
                  {scenario.request.body_json !== undefined
                    ? prettyJSON(scenario.request.body_json)
                    : scenario.request.raw_body || "(无请求体)"}
                </pre>
              </div>

              <div className="form-field">
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                  <span className="form-label">cURL</span>
                  <button type="button" className="btn btn-xs" onClick={() => void handleCopyCurl()}>
                    {copied ? <Check size={13} strokeWidth={1.5} /> : <Copy size={13} strokeWidth={1.5} />}
                    {copied ? "已复制" : "复制 cURL"}
                  </button>
                </div>
                <pre className="code-block">{curl}</pre>
              </div>
            </>
          ) : tab === "response" ? (
            <>
              {scenario.turns && scenario.turns.length > 1 && (
                <div className="form-field">
                  <span className="form-label">多轮会话轨道 ({scenario.turns.length} 轮交互)</span>
                  <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
                    {scenario.turns.map((turn, idx) => (
                      <button
                        key={turn.seq}
                        type="button"
                        className={`page-btn ${idx === turnIdx ? "active" : ""}`}
                        onClick={() => {
                          setTurnIdx(idx);
                          setPrettyFrames({});
                          setPrettyAllFrames(false);
                        }}
                      >
                        #{turn.seq} {turn.track}
                      </button>
                    ))}
                  </div>
                </div>
              )}

              <div style={{ display: "flex", flexWrap: "wrap", gap: 8 }}>
                <span
                  className={`pill ${
                    activeStatus === 0 || (!activeTurn && scenario.sse_fault_type === "sse_tcp_reset")
                      ? "pill-rst"
                      : activeStatus >= 400
                        ? "pill-fault"
                        : "pill-ok"
                  }`}
                >
                  {activeStatus === 0 || (!activeTurn && scenario.sse_fault_type === "sse_tcp_reset")
                    ? "TCP RST"
                    : `HTTP ${activeStatus}`}
                </span>
                {scenario.negative_spec ? (
                  <span
                    className={`pill ${(NEGATIVE_ACTION_META[scenario.negative_spec.action] ?? NEGATIVE_ACTION_META.invalid).cls}`}
                  >
                    {(NEGATIVE_ACTION_META[scenario.negative_spec.action] ?? NEGATIVE_ACTION_META.invalid).label}
                    {scenario.negative_spec.violation ? ` · ${scenario.negative_spec.violation}` : ""}
                  </span>
                ) : activeStatus >= 400 && scenario.note ? (
                  <span className="pill pill-warn">引擎能力边界</span>
                ) : null}
                <span className="pill">{activeTurn ? activeTurn.wire_format : scenario.wire_format}</span>
                {scenario.response.duration_ms ? (
                  <span className="pill tabular">{scenario.response.duration_ms.toFixed(1)} ms</span>
                ) : null}
                {scenario.response.stream_trace && (
                  <span className="pill mono">
                    slice={scenario.response.stream_trace.slice_mode} · eol=
                    {scenario.response.stream_trace.eol_mode} · chunks=
                    {scenario.response.stream_trace.chunk_count}
                  </span>
                )}
              </div>

              {!activeTurn &&
                (scenario.response.thinking_preview ||
                  scenario.response.text_preview ||
                  (scenario.response.tool_calls_preview?.length ?? 0) > 0) && (
                  <div className="banner-result">
                    {scenario.response.thinking_preview && (
                      <div>
                        <div className="form-label">思考推理摘要</div>
                        <div style={{ fontSize: 12, color: "var(--text-secondary)", marginTop: 2 }}>
                          {scenario.response.thinking_preview}
                        </div>
                      </div>
                    )}
                    {scenario.response.text_preview && (
                      <div>
                        <div className="form-label">正文输出摘要</div>
                        <div style={{ fontSize: 12, color: "var(--text-primary)", marginTop: 2 }}>
                          {scenario.response.text_preview}
                        </div>
                      </div>
                    )}
                    {scenario.response.tool_calls_preview &&
                      scenario.response.tool_calls_preview.length > 0 && (
                        <div>
                          <div className="form-label">工具调用</div>
                          <div className="trait-pills" style={{ marginTop: 4 }}>
                            {scenario.response.tool_calls_preview.map((tc) => (
                              <span key={tc} className="pill mono">
                                {tc}
                              </span>
                            ))}
                          </div>
                        </div>
                      )}
                  </div>
                )}

              {activeFrames.length > 0 ? (
                <div className="form-field">
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                    <span className="form-label">
                      SSE 事件帧时间线 ({activeFrames.length} 帧
                      {usageFrameCount > 0 ? ` · ${usageFrameCount} 个 Token计费帧` : ""})
                    </span>
                    {hasAnyJSONFrame && (
                      <button
                        type="button"
                        className={`btn btn-xs sse-pretty-all-btn ${prettyAllFrames ? "active" : ""}`}
                        onClick={toggleAllFramesPretty}
                      >
                        <Braces size={12} strokeWidth={1.6} />
                        {prettyAllFrames ? "全部原始" : "全部美化"}
                      </button>
                    )}
                  </div>
                  <div className="sse-timeline">
                    {activeFrames.map((f, i) => {
                      const rawContent = f.RawLine || (f.Comment ? `: ${f.Comment}` : f.Data);
                      const formattedJSON =
                        !f.RawLine && !f.Comment ? tryFormatFrameJSON(f.Data) : null;
                      const isPretty = Boolean(formattedJSON) && (prettyFrames[i] ?? prettyAllFrames);
                      return (
                        <div key={i} className="sse-frame-card">
                          <div className="sse-frame-head">
                            <span className="mono tabular">
                              #{i + 1} {f.Event ? `event: ${f.Event}` : "data"}
                            </span>
                            <div style={{ display: "flex", alignItems: "center", gap: 4 }}>
                              {f.IsUsage && (
                                <span
                                  className="pill pill-usage"
                                  title="该帧包含非空的真实 Token 用量统计 (usage / usageMetadata)"
                                >
                                  Token计费帧
                                </span>
                              )}
                              {f.IsDone && (
                                <span className="pill pill-ok" title="SSE 流终止标记 [DONE]">
                                  流结束
                                </span>
                              )}
                              {formattedJSON && (
                                <button
                                  type="button"
                                  className={`sse-pretty-btn ${isPretty ? "active" : ""}`}
                                  aria-label={`${isPretty ? "还原原始" : "美化"}帧 #${i + 1} JSON`}
                                  onClick={() => toggleFramePretty(i)}
                                >
                                  <Braces size={11} strokeWidth={1.7} />
                                  {isPretty ? "原始" : "美化"}
                                </button>
                              )}
                            </div>
                          </div>
                          <pre className={`sse-frame-data ${isPretty ? "formatted" : ""}`}>
                            {isPretty ? formattedJSON : rawContent}
                          </pre>
                        </div>
                      );
                    })}
                  </div>
                </div>
              ) : activeJSONResp !== undefined ? (
                <div className="form-field">
                  <span className="form-label">JSON 响应体</span>
                  <pre className="code-block">{prettyJSON(activeJSONResp)}</pre>
                </div>
              ) : (
                <div className="form-field">
                  <span className="form-label">原始响应体</span>
                  <pre className="code-block">{scenario.response.raw_body || "(空响应体)"}</pre>
                </div>
              )}
            </>
          ) : tab === "assertions" ? (
            <AssertionEditor
              assertions={scenario.assertions ?? []}
              onSave={handleSaveAssertions}
            />
          ) : (
            <form onSubmit={(e) => void handleSave(e)} className="form-stack">
              {saveError && <div className="banner-result err">{saveError}</div>}
              <label className="form-field">
                <span className="form-label">场景名称</span>
                <input
                  type="text"
                  className="text-input"
                  value={editName}
                  onChange={(e) => setEditName(e.target.value)}
                  required
                />
              </label>
              <label className="form-field">
                <span className="form-label">说明</span>
                <input
                  type="text"
                  className="text-input"
                  value={editDesc}
                  onChange={(e) => setEditDesc(e.target.value)}
                />
              </label>
              <label className="form-field">
                <span className="form-label">备注</span>
                <textarea
                  aria-label="场景备注"
                  className="code-textarea"
                  rows={2}
                  placeholder="记录引擎能力边界或排查原因"
                  value={editNote}
                  onChange={(e) => setEditNote(e.target.value)}
                />
              </label>
              <div className="form-row-2">
                <div className="form-field">
                  <span className="form-label">负例构造方式</span>
                  <ModernSelect
                    ariaLabel="负例构造方式"
                    value={editNegAction}
                    options={NEGATIVE_ACTION_OPTIONS}
                    onValueChange={(v) => setEditNegAction(v as "" | NegativeAction)}
                  />
                </div>
                {editNegAction && (
                  <label className="form-field">
                    <span className="form-label">目标字段</span>
                    <input
                      type="text"
                      aria-label="负例目标字段"
                      className="text-input mono"
                      placeholder="max_tokens / thinking.type"
                      value={editNegField}
                      onChange={(e) => setEditNegField(e.target.value)}
                    />
                  </label>
                )}
              </div>
              {editNegAction && (
                <div className="form-row-2">
                  <label className="form-field">
                    <span className="form-label">传入值</span>
                    <input
                      type="text"
                      aria-label="负例传入值"
                      className="text-input mono"
                      placeholder={editNegAction === "missing" ? "漏传可留空" : '300000 / "invalid_type"'}
                      value={editNegValue}
                      onChange={(e) => setEditNegValue(e.target.value)}
                    />
                  </label>
                  <label className="form-field">
                    <span className="form-label">错误性质</span>
                    <input
                      type="text"
                      aria-label="负例错误性质"
                      className="text-input"
                      placeholder="超上限 / 非法枚举 / 必填字段缺失"
                      value={editNegViolation}
                      onChange={(e) => setEditNegViolation(e.target.value)}
                    />
                  </label>
                </div>
              )}
              <div className="form-row-2">
                <label className="form-field">
                  <span className="form-label">Provider</span>
                  <input
                    type="text"
                    className="text-input"
                    value={editProvider}
                    onChange={(e) => setEditProvider(e.target.value)}
                  />
                </label>
                <div className="form-field">
                  <span className="form-label">协议</span>
                  <ModernSelect
                    ariaLabel="编辑场景协议"
                    value={editProtocol}
                    options={PROTOCOL_OPTIONS}
                    onValueChange={(v) => setEditProtocol(v as ProtocolKey)}
                  />
                </div>
              </div>
              <div className="form-row-2">
                <div className="form-field">
                  <span className="form-label">功能模块</span>
                  <ModernSelect
                    ariaLabel="编辑场景功能模块"
                    value={editCategory}
                    options={CATEGORY_OPTIONS}
                    onValueChange={setEditCategory}
                  />
                </div>
                <div className="form-field">
                  <span className="form-label">厂商特性</span>
                  <ModernSelect
                    ariaLabel="编辑场景厂商特性"
                    value={editVendorOnly}
                    options={VENDOR_ONLY_OPTIONS}
                    onValueChange={setEditVendorOnly}
                  />
                </div>
              </div>
              <div className="form-row-2">
                <div className="form-field">
                  <span className="form-label">测试集</span>
                  <ModernSelect
                    ariaLabel="编辑场景测试集"
                    value={editSuite}
                    options={suiteOptions}
                    onValueChange={setEditSuite}
                  />
                </div>
                <label className="form-field">
                  <span className="form-label">Model</span>
                  <input
                    type="text"
                    className="text-input mono"
                    value={editModel}
                    onChange={(e) => setEditModel(e.target.value)}
                  />
                </label>
              </div>

              <div className="trait-column">
                <div className="trait-checkbox-row" onClick={() => setEditSSEFault((v) => !v)}>
                  <span>SSE 异常</span>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="SSE 异常标签"
                      checked={editSSEFault}
                      onCheckedChange={setEditSSEFault}
                    />
                  </span>
                </div>
                {editSSEFault && (
                  <ModernSelect
                    ariaLabel="SSE 异常细分类型"
                    value={editSSEFaultType}
                    options={sseFaultOptions}
                    onValueChange={setEditSSEFaultType}
                  />
                )}
                <div className="trait-checkbox-row" onClick={() => setEditTools((v) => !v)}>
                  <span>工具调用</span>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="工具调用标签"
                      checked={editTools}
                      onCheckedChange={setEditTools}
                    />
                  </span>
                </div>
                <div className="trait-checkbox-row" onClick={() => setEditThinking((v) => !v)}>
                  <span>思考推理</span>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="思考推理标签"
                      checked={editThinking}
                      onCheckedChange={setEditThinking}
                    />
                  </span>
                </div>
                <div className="trait-checkbox-row" onClick={() => setEditMultimodal((v) => !v)}>
                  <span>多模态</span>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="多模态标签"
                      checked={editMultimodal}
                      onCheckedChange={setEditMultimodal}
                    />
                  </span>
                </div>
              </div>

              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
                <button type="submit" className="btn btn-primary" disabled={saving}>
                  <Save size={14} strokeWidth={1.5} />
                  {saving ? "保存中..." : "保存场景更改"}
                </button>
              </div>
            </form>
          )}
        </div>
      </div>
    </div>
  );
}
