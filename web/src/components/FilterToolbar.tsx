import { RotateCcw, Search, X } from "lucide-react";
import { ModernSelect, type SelectOption } from "./ui/Select";
import {
  CATEGORY_OPTIONS,
  THINKING_EFFECT_LABELS,
  THINKING_INTENT_LABELS,
  THINKING_LEVEL_LABELS,
  THINKING_MECHANISM_LABELS,
  formatCategoryLabel,
  formatProviderLabel,
  formatSuiteLabel,
  formatThinkingEffectLabel,
  formatThinkingIntentLabel,
  formatThinkingLevelLabel,
  formatThinkingMechanismLabel,
  formatVendorOnlyLabel,
} from "../utils/labels";
import type { FacetCount, FacetSummary, ScenarioQueryParams, ScenarioViewMode } from "../types/studio";

interface FilterToolbarProps {
  query: ScenarioQueryParams;
  viewMode: ScenarioViewMode;
  searchDraft: string;
  facets: FacetSummary | null;
  onSearchDraftChange: (v: string) => void;
  onSearchSubmit: () => void;
  onFilterChange: (patch: Partial<ScenarioQueryParams>) => void;
  onRemoveProvider: (provider: string) => void;
  onRemoveProtocol: (protocol: string) => void;
  onResetAll: () => void;
}

const PROTOCOL_LABELS: Record<string, string> = {
  chat: "chat",
  responses: "Responses",
  message: "message",
  gemini: "gemini",
};

const WIRE_FORMAT_LABELS: Record<string, string> = {
  SSE: "流式 SSE",
  JSON: "同步 JSON",
  EMPTY: "空响应体",
};

const STATUS_GROUP_LABELS: Record<string, string> = {
  "2xx": "正常响应 (2xx)",
  "4xx": "协议异常 (4xx)",
  rst: "连接断链 (RST)",
  "5xx": "服务端错误 (5xx)",
};

export function FilterToolbar({
  query,
  viewMode,
  searchDraft,
  facets,
  onSearchDraftChange,
  onSearchSubmit,
  onFilterChange,
  onRemoveProvider,
  onRemoveProtocol,
  onResetAll,
}: FilterToolbarProps) {
  const categoryTabs: FacetCount[] =
    facets?.categories && facets.categories.length > 0
      ? facets.categories
      : CATEGORY_OPTIONS.map((opt) => ({ key: opt.value, label: opt.label, count: 0 }));

  const wireFormatOptions: SelectOption[] = [
    { value: "", label: "全部形态" },
    { value: "SSE", label: "流式 SSE" },
    { value: "JSON", label: "同步 JSON" },
    { value: "EMPTY", label: "空响应体" },
  ];

  const statusOptions: SelectOption[] = [
    { value: "", label: "全部状态" },
    ...(facets?.status_groups && facets.status_groups.length > 0
      ? facets.status_groups.map((sg) => ({
          value: sg.key,
          label: sg.label || STATUS_GROUP_LABELS[sg.key] || sg.key,
          count: sg.count,
        }))
      : [
          { value: "2xx", label: "正常响应 (2xx)" },
          { value: "4xx", label: "协议异常 (4xx)" },
          { value: "rst", label: "连接断链 (RST)" },
        ]),
  ];

  const vendorExclusives = facets?.vendor_exclusives ?? [];
  const totalVendorExclusive = vendorExclusives.reduce((acc, item) => acc + item.count, 0);

  const vendorOnlyOptions: SelectOption[] = [
    { value: "", label: "全部厂商特性" },
    { value: "common", label: "通用标准协议" },
    ...(totalVendorExclusive > 0
      ? [{ value: "any", label: "全部厂商独有", count: totalVendorExclusive }]
      : []),
    ...vendorExclusives.map((item) => ({
      value: item.key,
      label: item.label || formatVendorOnlyLabel(item.key),
      count: item.count,
    })),
  ];

  const sseOptions: SelectOption[] = [
    { value: "", label: "全部 SSE 状态" },
    { value: "any", label: "含 SSE 异常", count: facets?.sse_fault_count ?? 0 },
    { value: "none", label: "无异常" },
    ...(facets?.sse_fault_types ?? []).map((ft) => ({
      value: ft.key,
      label: ft.label,
      count: ft.count,
    })),
  ];

  const sseLabelMap = new Map(sseOptions.map((opt) => [opt.value, opt.label]));
  const activeSSEFaultLabel = query.sse_fault
    ? (sseLabelMap.get(query.sse_fault) ?? query.sse_fault)
    : "";

  const showThinkingFilters =
    query.category === "s2_thinking" ||
    query.thinking_intent !== "" ||
    query.thinking_mechanism !== "" ||
    query.thinking_level !== "" ||
    query.thinking_effect !== "";

  const thinkingIntentOptions: SelectOption[] = [
    { value: "", label: "全部意图" },
    ...(facets?.thinking_intents && facets.thinking_intents.length > 0
      ? facets.thinking_intents.map((it) => ({
          value: it.key,
          label: it.label || formatThinkingIntentLabel(it.key),
          count: it.count,
        }))
      : Object.entries(THINKING_INTENT_LABELS).map(([value, label]) => ({ value, label }))),
  ];

  const thinkingMechanismOptions: SelectOption[] = [
    { value: "", label: "全部机制" },
    ...(facets?.thinking_mechanisms && facets.thinking_mechanisms.length > 0
      ? facets.thinking_mechanisms.map((it) => ({
          value: it.key,
          label: it.label || formatThinkingMechanismLabel(it.key),
          count: it.count,
        }))
      : Object.entries(THINKING_MECHANISM_LABELS).map(([value, label]) => ({ value, label }))),
  ];

  const thinkingLevelOptions: SelectOption[] = [
    { value: "", label: "全部档位" },
    ...(facets?.thinking_levels && facets.thinking_levels.length > 0
      ? facets.thinking_levels.map((it) => ({
          value: it.key,
          label: it.label || formatThinkingLevelLabel(it.key),
          count: it.count,
        }))
      : Object.entries(THINKING_LEVEL_LABELS).map(([value, label]) => ({ value, label }))),
  ];

  const thinkingEffectOptions: SelectOption[] = [
    { value: "", label: "全部生效结果" },
    ...(facets?.thinking_effects && facets.thinking_effects.length > 0
      ? facets.thinking_effects.map((it) => ({
          value: it.key,
          label: it.label || formatThinkingEffectLabel(it.key),
          count: it.count,
        }))
      : Object.entries(THINKING_EFFECT_LABELS).map(([value, label]) => ({ value, label }))),
  ];

  const hasSidebarChips =
    query.providers.length > 0 || query.protocols.length > 0 || query.suite !== "";

  const hasVisibleChips =
    hasSidebarChips ||
    query.category !== "" ||
    query.wire_format !== "" ||
    query.status_group !== "" ||
    query.thinking_intent !== "" ||
    query.thinking_mechanism !== "" ||
    query.thinking_level !== "" ||
    query.thinking_effect !== "" ||
    query.vendor_only !== "" ||
    query.sse_fault !== "";

  const hasAnyFilter = hasVisibleChips || query.q !== "";

  return (
    <div className="filter-bar">
      {/* Row 1: 9 Capability Module Segmented Pill Bar */}
      <div className="category-tabs-bar" role="tablist" aria-label="按功能模块筛选">
        <button
          type="button"
          role="tab"
          aria-selected={query.category === ""}
          className={`category-pill ${query.category === "" ? "active" : ""}`}
          title={
            facets?.total_groups !== undefined
              ? `${facets.total_groups} 个逻辑场景 / ${facets.total_scenarios} 条具体 Case`
              : undefined
          }
          onClick={() => onFilterChange({ category: "", page: 1 })}
        >
          <span>全部</span>
          <span className="category-pill-count tabular">
            {viewMode === "grouped" && facets?.total_groups !== undefined
              ? facets.total_groups
              : (facets?.total_scenarios ?? 0)}
          </span>
        </button>
        {categoryTabs.map((cat) => {
          const active = query.category === cat.key;
          const displayCount =
            viewMode === "grouped" && cat.group_count !== undefined ? cat.group_count : cat.count;
          return (
            <button
              key={cat.key}
              type="button"
              role="tab"
              aria-selected={active}
              className={`category-pill ${active ? "active" : ""}`}
              title={
                cat.group_count !== undefined
                  ? `${cat.group_count} 个逻辑场景 / ${cat.count} 条具体 Case`
                  : undefined
              }
              onClick={() => onFilterChange({ category: active ? "" : cat.key, page: 1 })}
            >
              <span>{cat.label || formatCategoryLabel(cat.key)}</span>
              <span className="category-pill-count tabular">{displayCount}</span>
            </button>
          );
        })}
      </div>

      {/* Row 2: Unified Search + 4 Orthogonal Selects */}
      <div className="filter-controls-row">
        <form
          className="search-input-wrap"
          onSubmit={(e) => {
            e.preventDefault();
            onSearchSubmit();
          }}
        >
          <Search size={14} strokeWidth={1.5} className="search-icon" />
          <input
            type="text"
            aria-label="搜索场景"
            className="text-input search-input"
            placeholder="搜索场景、ID、模型或路径"
            value={searchDraft}
            onChange={(e) => onSearchDraftChange(e.target.value)}
          />
          {searchDraft && (
            <button
              type="button"
              className="search-clear-btn"
              aria-label="清空搜索词"
              onClick={() => {
                onSearchDraftChange("");
                onFilterChange({ q: "", page: 1 });
              }}
            >
              <X size={13} strokeWidth={1.8} />
            </button>
          )}
        </form>

        <ModernSelect
          ariaLabel="响应形态筛选"
          value={query.wire_format}
          options={wireFormatOptions}
          className={query.wire_format ? "ui-select-active" : ""}
          onValueChange={(v) => onFilterChange({ wire_format: v, page: 1 })}
        />

        <ModernSelect
          ariaLabel="响应状态筛选"
          value={query.status_group}
          options={statusOptions}
          className={query.status_group ? "ui-select-active" : ""}
          onValueChange={(v) => onFilterChange({ status_group: v, page: 1 })}
        />

        <ModernSelect
          ariaLabel="厂商特性筛选"
          value={query.vendor_only}
          options={vendorOnlyOptions}
          className={query.vendor_only ? "ui-select-active" : ""}
          onValueChange={(v) => onFilterChange({ vendor_only: v, page: 1 })}
        />

        <ModernSelect
          ariaLabel="SSE异常筛选"
          value={query.sse_fault}
          options={sseOptions}
          className={query.sse_fault ? "ui-select-active" : ""}
          onValueChange={(v) => onFilterChange({ sse_fault: v, page: 1 })}
        />
      </div>

      {/* Contextual Row: 4 Structured Closed-Enum Thinking Dimensions */}
      {showThinkingFilters && (
        <div className="thinking-filter-row" aria-label="深度思考标准维度筛选">
          <ModernSelect
            ariaLabel="思考意图筛选"
            value={query.thinking_intent}
            options={thinkingIntentOptions}
            className={query.thinking_intent ? "ui-select-active" : ""}
            onValueChange={(v) => onFilterChange({ thinking_intent: v, page: 1 })}
          />
          <ModernSelect
            ariaLabel="参数机制筛选"
            value={query.thinking_mechanism}
            options={thinkingMechanismOptions}
            className={query.thinking_mechanism ? "ui-select-active" : ""}
            onValueChange={(v) => onFilterChange({ thinking_mechanism: v, page: 1 })}
          />
          <ModernSelect
            ariaLabel="思考档位筛选"
            value={query.thinking_level}
            options={thinkingLevelOptions}
            className={query.thinking_level ? "ui-select-active" : ""}
            onValueChange={(v) => onFilterChange({ thinking_level: v, page: 1 })}
          />
          <ModernSelect
            ariaLabel="实测生效筛选"
            value={query.thinking_effect}
            options={thinkingEffectOptions}
            className={query.thinking_effect ? "ui-select-active" : ""}
            onValueChange={(v) => onFilterChange({ thinking_effect: v, page: 1 })}
          />
        </div>
      )}

      {/* Row 3: Active Filter Chips */}
      {hasAnyFilter && (
        <div className="active-chips-bar" aria-label="已生效条件">
          {query.providers.map((p) => (
            <span key={`prov-${p}`} className="filter-chip">
              Provider: {formatProviderLabel(p)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label={`移除 Provider ${formatProviderLabel(p)}`}
                onClick={() => onRemoveProvider(p)}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          ))}
          {query.protocols.map((pr) => (
            <span key={`proto-${pr}`} className="filter-chip">
              协议: {PROTOCOL_LABELS[pr] ?? pr}
              <button
                type="button"
                className="filter-chip-close"
                aria-label={`移除协议 ${pr}`}
                onClick={() => onRemoveProtocol(pr)}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          ))}
          {query.suite && (
            <span className="filter-chip">
              测试集: {formatSuiteLabel(query.suite)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除测试集筛选"
                onClick={() => onFilterChange({ suite: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.category && (
            <span className="filter-chip">
              模块: {formatCategoryLabel(query.category)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除模块筛选"
                onClick={() => onFilterChange({ category: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.wire_format && (
            <span className="filter-chip">
              形态: {WIRE_FORMAT_LABELS[query.wire_format] ?? query.wire_format}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除形态筛选"
                onClick={() => onFilterChange({ wire_format: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.status_group && (
            <span className="filter-chip">
              状态: {STATUS_GROUP_LABELS[query.status_group] ?? query.status_group}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除状态筛选"
                onClick={() => onFilterChange({ status_group: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.thinking_intent && (
            <span className="filter-chip">
              意图: {formatThinkingIntentLabel(query.thinking_intent)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除思考意图筛选"
                onClick={() => onFilterChange({ thinking_intent: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.thinking_mechanism && (
            <span className="filter-chip">
              机制: {formatThinkingMechanismLabel(query.thinking_mechanism)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除参数机制筛选"
                onClick={() => onFilterChange({ thinking_mechanism: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.thinking_level && (
            <span className="filter-chip">
              档位: {formatThinkingLevelLabel(query.thinking_level)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除思考档位筛选"
                onClick={() => onFilterChange({ thinking_level: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.thinking_effect && (
            <span className="filter-chip">
              生效: {formatThinkingEffectLabel(query.thinking_effect)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除实测生效筛选"
                onClick={() => onFilterChange({ thinking_effect: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.vendor_only && (
            <span className="filter-chip">
              厂商特性: {formatVendorOnlyLabel(query.vendor_only)}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除厂商特性筛选"
                onClick={() => onFilterChange({ vendor_only: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.sse_fault && (
            <span className="filter-chip">
              SSE 异常: {activeSSEFaultLabel}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除 SSE 异常筛选"
                onClick={() => onFilterChange({ sse_fault: "", page: 1 })}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          {query.q && (
            <span className="filter-chip">
              关键词: {query.q}
              <button
                type="button"
                className="filter-chip-close"
                aria-label="移除关键词筛选"
                onClick={() => {
                  onSearchDraftChange("");
                  onFilterChange({ q: "", page: 1 });
                }}
              >
                <X size={11} strokeWidth={2} />
              </button>
            </span>
          )}
          <button
            type="button"
            className="facet-clear-btn"
            style={{ marginLeft: "auto" }}
            onClick={onResetAll}
          >
            <RotateCcw size={12} strokeWidth={1.6} />
            清空
          </button>
        </div>
      )}
    </div>
  );
}
