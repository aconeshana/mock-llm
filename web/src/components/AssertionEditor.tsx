import { useEffect, useMemo, useState } from "react";
import { Check, Pencil, Plus, Save, Trash2, X } from "lucide-react";
import { ModernSelect } from "./ui/Select";
import type { AssertionSeverity, AssertionType, ScenarioAssertion } from "../types/studio";

interface AssertionEditorProps {
  assertions: ScenarioAssertion[];
  onSave: (nextAssertions: ScenarioAssertion[]) => Promise<void>;
}

interface AssertionTypeMeta {
  value: AssertionType;
  label: string;
  usesTarget: boolean;
  usesExpected: boolean;
  targetLabel?: string;
  targetPlaceholder?: string;
  expectedLabel?: string;
  expectedPlaceholder?: string;
}

const ASSERTION_TYPE_META: Record<AssertionType, AssertionTypeMeta> = {
  status_eq: {
    value: "status_eq",
    label: "HTTP 状态码等于",
    usesTarget: false,
    usesExpected: true,
    expectedLabel: "预期状态码",
    expectedPlaceholder: "200",
  },
  wire_format_eq: {
    value: "wire_format_eq",
    label: "响应格式等于",
    usesTarget: false,
    usesExpected: true,
    expectedLabel: "预期格式",
    expectedPlaceholder: "SSE / JSON / EMPTY",
  },
  json_path_exists: {
    value: "json_path_exists",
    label: "JSON 路径存在",
    usesTarget: true,
    usesExpected: false,
    targetLabel: "JSON 路径",
    targetPlaceholder: "choices[0].message.tool_calls",
  },
  json_path_eq: {
    value: "json_path_eq",
    label: "JSON 路径等于",
    usesTarget: true,
    usesExpected: true,
    targetLabel: "JSON 路径",
    targetPlaceholder: "output[].type",
    expectedLabel: "预期值",
    expectedPlaceholder: "reasoning",
  },
  json_path_nonempty: {
    value: "json_path_nonempty",
    label: "JSON 路径非空",
    usesTarget: true,
    usesExpected: false,
    targetLabel: "JSON 路径",
    targetPlaceholder: "choices[0].message.content",
  },
  sse_event_exists: {
    value: "sse_event_exists",
    label: "SSE 事件存在",
    usesTarget: true,
    usesExpected: false,
    targetLabel: "事件名称",
    targetPlaceholder: "message_start / response.created",
  },
  sse_has_terminator: {
    value: "sse_has_terminator",
    label: "SSE 流有终止标记",
    usesTarget: false,
    usesExpected: false,
  },
  sse_has_usage: {
    value: "sse_has_usage",
    label: "SSE 流含用量统计",
    usesTarget: false,
    usesExpected: false,
  },
  text_contains: {
    value: "text_contains",
    label: "响应文本包含",
    usesTarget: false,
    usesExpected: true,
    expectedLabel: "包含文本",
    expectedPlaceholder: "预期关键字或片段",
  },
};

const ASSERTION_TYPE_OPTIONS = Object.values(ASSERTION_TYPE_META).map((m) => ({
  value: m.value,
  label: m.label,
  hint: m.value,
}));

const SEVERITY_OPTIONS = [
  { value: "error", label: "错误 (阻断)" },
  { value: "warn", label: "警告 (提示)" },
];

interface DraftState {
  type: AssertionType;
  target: string;
  expected: string;
  label: string;
  severity: AssertionSeverity;
}

function emptyDraft(): DraftState {
  return {
    type: "json_path_exists",
    target: "",
    expected: "",
    label: "",
    severity: "error",
  };
}

function assertionToDraft(a: ScenarioAssertion): DraftState {
  const meta = ASSERTION_TYPE_META[a.type];
  const targetVal =
    meta?.value === "sse_event_exists"
      ? a.target || a.expected || ""
      : a.target ?? "";
  const expectedVal =
    meta?.value === "sse_event_exists" ? "" : a.expected ?? "";
  return {
    type: a.type,
    target: targetVal,
    expected: expectedVal,
    label: a.label ?? "",
    severity: a.severity === "warn" ? "warn" : "error",
  };
}

function draftToAssertion(id: string, draft: DraftState): ScenarioAssertion {
  const meta = ASSERTION_TYPE_META[draft.type];
  const out: ScenarioAssertion = {
    id,
    type: draft.type,
    severity: draft.severity,
  };
  if (meta.usesTarget && draft.target.trim()) {
    out.target = draft.target.trim();
  }
  if (meta.usesExpected && draft.expected.trim()) {
    out.expected = draft.expected.trim();
  }
  if (draft.label.trim()) {
    out.label = draft.label.trim();
  }
  return out;
}

function validateDraft(draft: DraftState): string | null {
  const meta = ASSERTION_TYPE_META[draft.type];
  if (meta.usesTarget && !draft.target.trim()) {
    return `请填写${meta.targetLabel ?? "目标"}`;
  }
  if (meta.usesExpected && !draft.expected.trim()) {
    return `请填写${meta.expectedLabel ?? "预期值"}`;
  }
  return null;
}

function nextAssertionId(existing: ScenarioAssertion[]): string {
  const used = new Set(existing.map((a) => a.id));
  let idx = existing.length + 1;
  while (used.has(`a${idx}`)) idx += 1;
  return `a${idx}`;
}

export function AssertionEditor({ assertions, onSave }: AssertionEditorProps) {
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editDraft, setEditDraft] = useState<DraftState>(emptyDraft);
  const [showAdd, setShowAdd] = useState(false);
  const [addDraft, setAddDraft] = useState<DraftState>(emptyDraft);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [savedFlag, setSavedFlag] = useState(false);

  useEffect(() => {
    setEditingId(null);
    setShowAdd(false);
    setError("");
    setSavedFlag(false);
  }, [assertions.length]);

  const counts = useMemo(() => {
    let errCount = 0;
    let warnCount = 0;
    for (const a of assertions) {
      if (a.severity === "warn") warnCount += 1;
      else errCount += 1;
    }
    return { errCount, warnCount };
  }, [assertions]);

  function flashSaved() {
    setSavedFlag(true);
    setTimeout(() => setSavedFlag(false), 1800);
  }

  async function persist(next: ScenarioAssertion[]): Promise<boolean> {
    setSaving(true);
    setError("");
    try {
      await onSave(next);
      flashSaved();
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setSaving(false);
    }
  }

  async function handleAddSubmit(e: React.FormEvent) {
    e.preventDefault();
    const validationErr = validateDraft(addDraft);
    if (validationErr) {
      setError(validationErr);
      return;
    }
    const created = draftToAssertion(nextAssertionId(assertions), addDraft);
    const ok = await persist([...assertions, created]);
    if (ok) {
      setAddDraft(emptyDraft());
      setShowAdd(false);
    }
  }

  async function handleEditSave(id: string) {
    const validationErr = validateDraft(editDraft);
    if (validationErr) {
      setError(validationErr);
      return;
    }
    const next = assertions.map((a) =>
      a.id === id ? draftToAssertion(id, editDraft) : a
    );
    const ok = await persist(next);
    if (ok) {
      setEditingId(null);
    }
  }

  async function handleDelete(id: string) {
    const next = assertions.filter((a) => a.id !== id);
    const ok = await persist(next);
    if (ok && editingId === id) {
      setEditingId(null);
    }
  }

  function startEdit(a: ScenarioAssertion) {
    setError("");
    setShowAdd(false);
    setEditingId(a.id);
    setEditDraft(assertionToDraft(a));
  }

  function renderFields(
    draft: DraftState,
    onChange: (patch: Partial<DraftState>) => void,
    prefix: string
  ) {
    const meta = ASSERTION_TYPE_META[draft.type];
    return (
      <div className="assertion-form-grid">
        <div className="form-row-2">
          <div className="form-field">
            <span className="form-label">断言类型</span>
            <ModernSelect
              ariaLabel={`${prefix}断言类型`}
              value={draft.type}
              options={ASSERTION_TYPE_OPTIONS}
              size="sm"
              onValueChange={(v) =>
                onChange({
                  type: v as AssertionType,
                  target: "",
                  expected: "",
                })
              }
            />
          </div>
          <div className="form-field">
            <span className="form-label">级别</span>
            <ModernSelect
              ariaLabel={`${prefix}断言级别`}
              value={draft.severity}
              options={SEVERITY_OPTIONS}
              size="sm"
              onValueChange={(v) => onChange({ severity: v as AssertionSeverity })}
            />
          </div>
        </div>

        {(meta.usesTarget || meta.usesExpected) && (
          <div className={meta.usesTarget && meta.usesExpected ? "form-row-2" : "form-field"}>
            {meta.usesTarget && (
              <label className="form-field">
                <span className="form-label">{meta.targetLabel ?? "目标"}</span>
                <input
                  type="text"
                  className="text-input mono assertion-input-sm"
                  aria-label={`${prefix}${meta.targetLabel ?? "目标"}`}
                  placeholder={meta.targetPlaceholder}
                  value={draft.target}
                  onChange={(e) => onChange({ target: e.target.value })}
                />
              </label>
            )}
            {meta.usesExpected && (
              <label className="form-field">
                <span className="form-label">{meta.expectedLabel ?? "预期值"}</span>
                <input
                  type="text"
                  className="text-input mono assertion-input-sm"
                  aria-label={`${prefix}${meta.expectedLabel ?? "预期值"}`}
                  placeholder={meta.expectedPlaceholder}
                  value={draft.expected}
                  onChange={(e) => onChange({ expected: e.target.value })}
                />
              </label>
            )}
          </div>
        )}

        <label className="form-field">
          <span className="form-label">说明标签 (可选)</span>
          <input
            type="text"
            className="text-input assertion-input-sm"
            aria-label={`${prefix}说明标签`}
            placeholder="例如：包含推理内容块"
            value={draft.label}
            onChange={(e) => onChange({ label: e.target.value })}
          />
        </label>
      </div>
    );
  }

  return (
    <div className="assertion-editor">
      <div className="assertion-toolbar">
        <div className="assertion-summary tabular">
          <span>
            共 <strong>{assertions.length}</strong> 条断言
          </span>
          {assertions.length > 0 && (
            <>
              <span className="assertion-sep">·</span>
              <span className="assertion-count-err">{counts.errCount} 错误</span>
              {counts.warnCount > 0 && (
                <>
                  <span className="assertion-sep">·</span>
                  <span className="assertion-count-warn">{counts.warnCount} 警告</span>
                </>
              )}
            </>
          )}
          {savedFlag && (
            <span className="assertion-saved-note">
              <Check size={12} strokeWidth={2.2} />
              已保存
            </span>
          )}
        </div>
        <button
          type="button"
          className="btn btn-primary btn-xs"
          disabled={saving}
          onClick={() => {
            setError("");
            setEditingId(null);
            setShowAdd((v) => !v);
          }}
        >
          <Plus size={13} strokeWidth={1.75} />
          新增断言
        </button>
      </div>

      {error && <div className="banner-result err">{error}</div>}

      {showAdd && (
        <form className="assertion-form-card" onSubmit={(e) => void handleAddSubmit(e)}>
          <div className="assertion-form-head">
            <span>新增断言</span>
            <button
              type="button"
              className="btn btn-icon-only assertion-icon-btn"
              aria-label="取消新增断言"
              onClick={() => {
                setShowAdd(false);
                setError("");
              }}
            >
              <X size={13} strokeWidth={1.75} />
            </button>
          </div>
          {renderFields(
            addDraft,
            (patch) => setAddDraft((prev) => ({ ...prev, ...patch })),
            "新增"
          )}
          <div className="assertion-form-actions">
            <button
              type="button"
              className="btn btn-xs"
              disabled={saving}
              onClick={() => {
                setShowAdd(false);
                setError("");
              }}
            >
              取消
            </button>
            <button type="submit" className="btn btn-primary btn-xs" disabled={saving}>
              <Save size={12} strokeWidth={1.75} />
              {saving ? "保存中..." : "添加并保存"}
            </button>
          </div>
        </form>
      )}

      {assertions.length === 0 ? (
        <div className="assertion-empty">
          <div className="assertion-empty-title">暂无自定义断言</div>
          <div className="assertion-empty-desc">
            回放时将沿用默认的 HTTP 状态码与响应格式校验。点击右上角「新增断言」可添加字段级或 SSE 帧级断言。
          </div>
        </div>
      ) : (
        <div className="assertion-list">
          {assertions.map((a, idx) => {
            const meta = ASSERTION_TYPE_META[a.type];
            const isWarn = a.severity === "warn";
            const isEditing = editingId === a.id;
            const displayTarget =
              a.type === "sse_event_exists" ? a.target || a.expected : a.target;
            const displayExpected =
              a.type === "sse_event_exists" ? undefined : a.expected;

            return (
              <div
                key={a.id || idx}
                className={`assertion-row ${isEditing ? "editing" : ""}`}
              >
                {isEditing ? (
                  <div className="assertion-inline-edit">
                    {renderFields(
                      editDraft,
                      (patch) => setEditDraft((prev) => ({ ...prev, ...patch })),
                      "编辑"
                    )}
                    <div className="assertion-form-actions">
                      <button
                        type="button"
                        className="btn btn-xs"
                        disabled={saving}
                        onClick={() => {
                          setEditingId(null);
                          setError("");
                        }}
                      >
                        取消
                      </button>
                      <button
                        type="button"
                        className="btn btn-primary btn-xs"
                        disabled={saving}
                        onClick={() => void handleEditSave(a.id)}
                      >
                        <Save size={12} strokeWidth={1.75} />
                        {saving ? "保存中..." : "保存"}
                      </button>
                    </div>
                  </div>
                ) : (
                  <>
                    <div className="assertion-row-main">
                      <div className="assertion-row-top">
                        <span className="assertion-index mono tabular">
                          {String(idx + 1).padStart(2, "0")}
                        </span>
                        <span className="assertion-type-label">
                          {meta ? meta.label : a.type}
                        </span>
                        <span className={`assertion-severity ${isWarn ? "warn" : "error"}`}>
                          {isWarn ? "警告" : "错误"}
                        </span>
                      </div>

                      {(displayTarget || displayExpected) && (
                        <div className="assertion-expr mono">
                          {displayTarget && <span>{displayTarget}</span>}
                          {displayTarget && displayExpected && (
                            <span className="assertion-op">==</span>
                          )}
                          {displayExpected && (
                            <span className="assertion-expected">{displayExpected}</span>
                          )}
                        </div>
                      )}

                      {a.label && <div className="assertion-label">{a.label}</div>}
                    </div>

                    <div className="assertion-row-actions">
                      <button
                        type="button"
                        className="btn btn-icon-only assertion-icon-btn"
                        aria-label={`编辑断言 ${a.label || a.id}`}
                        disabled={saving}
                        onClick={() => startEdit(a)}
                      >
                        <Pencil size={13} strokeWidth={1.6} />
                      </button>
                      <button
                        type="button"
                        className="btn btn-icon-only assertion-icon-btn danger"
                        aria-label={`删除断言 ${a.label || a.id}`}
                        disabled={saving}
                        onClick={() => void handleDelete(a.id)}
                      >
                        <Trash2 size={13} strokeWidth={1.6} />
                      </button>
                    </div>
                  </>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
