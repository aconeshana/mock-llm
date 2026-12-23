import { Fragment, useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  ChevronRight,
  ChevronsUpDown,
  FileJson,
  Info,
  MessageSquareCode,
  Pencil,
  Play,
  Trash2,
} from "lucide-react";
import { ModernCheckbox } from "./ui/Checkbox";
import { ModernSelect } from "./ui/Select";
import {
  formatCategoryLabel,
  formatProviderLabel,
  formatProviderShortLabel,
  formatSuiteLabel,
  formatThinkingEffectLabel,
  formatThinkingIntentLabel,
  formatThinkingLevelLabel,
  formatThinkingMechanismLabel,
  formatVendorOnlyLabel,
} from "../utils/labels";
import type {
  ScenarioGroup,
  ScenarioGroupPage,
  ScenarioPage,
  ScenarioSummary,
  ScenarioViewMode,
} from "../types/studio";

interface ScenarioTableProps {
  viewMode: ScenarioViewMode;
  pageData: ScenarioPage | null;
  groupPageData: ScenarioGroupPage | null;
  loading: boolean;
  selectedIds: string[];
  sseFaultLabels: Record<string, string>;
  onToggleSelect: (id: string) => void;
  onToggleSelectAllVisible: (ids: string[]) => void;
  onOpenRequest: (item: ScenarioSummary) => void;
  onOpenResponse: (item: ScenarioSummary) => void;
  onOpenEdit: (item: ScenarioSummary) => void;
  onQuickReplay: (item: ScenarioSummary) => void;
  onQuickReplayGroup: (ids: string[]) => void;
  onDelete: (item: ScenarioSummary) => void;
  onPageChange: (page: number) => void;
  onPageSizeChange: (pageSize: number) => void;
}

const PROTOCOL_DISPLAY: Record<string, string> = {
  chat: "chat",
  responses: "Responses",
  message: "message",
  gemini: "gemini",
};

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

interface NoteHoverTriggerProps {
  note: string;
  className: string;
  ariaLabel?: string;
  onClick: () => void;
  children: ReactNode;
}

function NoteHoverTrigger({
  note,
  className,
  ariaLabel = "查看场景备注",
  onClick,
  children,
}: NoteHoverTriggerProps) {
  const [pos, setPos] = useState<{ left: number; top: number; above: boolean } | null>(null);

  useEffect(() => {
    if (!pos) return;
    const close = () => setPos(null);
    window.addEventListener("scroll", close, true);
    window.addEventListener("resize", close);
    return () => {
      window.removeEventListener("scroll", close, true);
      window.removeEventListener("resize", close);
    };
  }, [pos]);

  function openAt(el: HTMLElement) {
    const rect = el.getBoundingClientRect();
    const above = window.innerHeight - rect.bottom < 120 && rect.top > 120;
    const left = Math.min(Math.max(12, rect.left), Math.max(12, window.innerWidth - 356));
    const top = above ? rect.top - 8 : rect.bottom + 8;
    setPos({ left, top, above });
  }

  return (
    <>
      <button
        type="button"
        className={className}
        aria-label={ariaLabel}
        onMouseEnter={(e) => openAt(e.currentTarget)}
        onMouseLeave={() => setPos(null)}
        onFocus={(e) => openAt(e.currentTarget)}
        onBlur={() => setPos(null)}
        onClick={(e) => {
          e.stopPropagation();
          setPos(null);
          onClick();
        }}
      >
        {children}
      </button>
      {pos &&
        createPortal(
          <div
            role="tooltip"
            className={`note-hover-popover ${pos.above ? "note-hover-above" : ""}`}
            style={{ left: pos.left, top: pos.top }}
          >
            {note}
          </div>,
          document.body
        )}
    </>
  );
}

const PAGE_SIZE_OPTIONS = [
  { value: "15", label: "15 / 页" },
  { value: "30", label: "30 / 页" },
  { value: "50", label: "50 / 页" },
];

function buildPageNumbers(current: number, total: number): (number | "...")[] {
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1);
  }
  const pages: (number | "...")[] = [1];
  const start = Math.max(2, current - 1);
  const end = Math.min(total - 1, current + 1);
  if (start > 2) pages.push("...");
  for (let p = start; p <= end; p++) pages.push(p);
  if (end < total - 1) pages.push("...");
  pages.push(total);
  return pages;
}

export function ScenarioTable({
  viewMode,
  pageData,
  groupPageData,
  loading,
  selectedIds,
  sseFaultLabels,
  onToggleSelect,
  onToggleSelectAllVisible,
  onOpenRequest,
  onOpenResponse,
  onOpenEdit,
  onQuickReplay,
  onQuickReplayGroup,
  onDelete,
  onPageChange,
  onPageSizeChange,
}: ScenarioTableProps) {
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({});

  const isGrouped = viewMode === "grouped";
  const flatItems = pageData?.items ?? [];
  const groups: ScenarioGroup[] = groupPageData?.items ?? [];

  const visibleIds = isGrouped
    ? groups.flatMap((g) => g.children.map((c) => c.id))
    : flatItems.map((i) => i.id);
  const allVisibleSelected =
    visibleIds.length > 0 && visibleIds.every((id) => selectedIds.includes(id));

  const currentPage = isGrouped ? (groupPageData?.page ?? 1) : (pageData?.page ?? 1);
  const totalPages = isGrouped ? (groupPageData?.total_pages ?? 1) : (pageData?.total_pages ?? 1);
  const totalFlat = pageData?.total ?? 0;
  const totalGroups = groupPageData?.total_groups ?? 0;
  const totalGroupScenarios = groupPageData?.total_scenarios ?? 0;
  const pageSize = isGrouped ? (groupPageData?.page_size ?? 15) : (pageData?.page_size ?? 15);

  const allGroupsOnPageExpanded =
    groups.length > 0 && groups.every((g) => Boolean(expandedGroups[g.group_key]));

  function toggleGroup(groupKey: string) {
    setExpandedGroups((prev) => ({ ...prev, [groupKey]: !prev[groupKey] }));
  }

  function toggleAllGroupsOnPage() {
    if (groups.length === 0) return;
    const nextVal = !allGroupsOnPageExpanded;
    setExpandedGroups((prev) => {
      const next = { ...prev };
      for (const g of groups) {
        next[g.group_key] = nextVal;
      }
      return next;
    });
  }

  const rowCount = isGrouped ? groups.length : flatItems.length;
  const showNegColumn = isGrouped
    ? groups.some((g) => Boolean(g.negative_spec))
    : flatItems.some((i) => Boolean(i.negative_spec));
  const tableColSpan = showNegColumn ? 9 : 8;

  function renderNegCell(
    spec?: { action: string; field: string; value?: string; violation?: string } | null
  ) {
    if (!spec) {
      return <span className="muted-dash">—</span>;
    }
    const meta = NEGATIVE_ACTION_META[spec.action] ?? NEGATIVE_ACTION_META.invalid;
    return (
      <div
        className="neg-param-cell"
        title={`${meta.label} · ${spec.field}${spec.value ? ` = ${spec.value}` : ""}${spec.violation ? ` · ${spec.violation}` : ""}`}
      >
        <div className="neg-param-kv">
          <span className={`neg-action-text neg-action-${spec.action}`}>{meta.label}</span>
          <code className="neg-param-code mono">
            {spec.field}
            {spec.value ? ` = ${spec.value}` : ""}
          </code>
        </div>
        {spec.violation && <div className="neg-param-reason">{spec.violation}</div>}
      </div>
    );
  }

  return (
    <>
      <div className="table-wrap">
        <table className="scenario-table">
          <thead>
            <tr>
              <th style={{ width: 38 }}>
                <ModernCheckbox
                  ariaLabel="全选当前页"
                  checked={allVisibleSelected}
                  onCheckedChange={() => onToggleSelectAllVisible(visibleIds)}
                />
              </th>
              <th style={{ width: isGrouped ? 88 : 56 }}>
                {isGrouped ? (
                  <button
                    type="button"
                    className="th-expand-all-btn"
                    title={allGroupsOnPageExpanded ? "收起本页全部场景组" : "展开本页全部场景组"}
                    aria-label="展开或收起本页全部场景组"
                    onClick={toggleAllGroupsOnPage}
                  >
                    <ChevronsUpDown size={13} strokeWidth={1.8} />
                    <span>组 ID</span>
                  </button>
                ) : (
                  "ID"
                )}
              </th>
              <th>{isGrouped ? "场景组 / 具体 Case" : "场景"}</th>
              {showNegColumn && <th className="th-neg-param">异常参数</th>}
              <th>请求</th>
              <th>响应</th>
              <th>Provider</th>
              <th>协议</th>
              <th>模块与标签</th>
            </tr>
          </thead>
          <tbody>
            {loading && rowCount === 0 ? (
              <tr>
                <td colSpan={tableColSpan} className="empty-state">
                  正在加载场景列表...
                </td>
              </tr>
            ) : rowCount === 0 ? (
              <tr>
                <td colSpan={tableColSpan} className="empty-state">
                  无匹配场景
                </td>
              </tr>
            ) : isGrouped ? (
              groups.map((group, gIdx) => {
                const isExpanded = Boolean(expandedGroups[group.group_key]);
                const childIds = group.children.map((c) => c.id);
                const allGroupSelected =
                  childIds.length > 0 && childIds.every((id) => selectedIds.includes(id));
                const negSpec = group.negative_spec;
                const singleChild = group.children.length === 1 ? group.children[0] : null;
                const fallbackSeq = (currentPage - 1) * pageSize + gIdx + 1;
                const groupDisplayId =
                  group.group_id ||
                  `G${String(group.group_seq_no > 0 ? group.group_seq_no : fallbackSeq).padStart(3, "0")}`;

                return (
                  <Fragment key={group.group_key}>
                    <tr
                      className={`scenario-group-row ${isExpanded ? "expanded" : ""} ${allGroupSelected ? "selected" : ""}`}
                      onClick={() => toggleGroup(group.group_key)}
                    >
                      <td onClick={(e) => e.stopPropagation()}>
                        <ModernCheckbox
                          ariaLabel={`选择场景组 ${group.group_title}`}
                          checked={allGroupSelected}
                          onCheckedChange={() => onToggleSelectAllVisible(childIds)}
                        />
                      </td>
                      <td className="cell-id">
                        <button
                          type="button"
                          className="group-expand-btn"
                          aria-expanded={isExpanded}
                          aria-label={`${isExpanded ? "收起" : "展开"}场景组 ${group.group_title}`}
                          onClick={(e) => {
                            e.stopPropagation();
                            toggleGroup(group.group_key);
                          }}
                        >
                          <ChevronRight
                            size={14}
                            strokeWidth={2}
                            className={`group-chevron ${isExpanded ? "open" : ""}`}
                          />
                          <span className="tabular group-id-text">{groupDisplayId}</span>
                        </button>
                      </td>
                      <td>
                        <div className="cell-name-wrap">
                          <div className="group-title-row">
                            <span className="cell-name-main" title={group.group_title}>
                              {group.group_title}
                            </span>
                            <span className="pill pill-case-count tabular">
                              {group.count_total} Case
                            </span>
                          </div>
                          <span className="cell-name-sub">
                            {group.wire_formats.map((wf) => (
                              <span
                                key={wf}
                                className={`pill ${wf === "SSE" ? "pill-sse" : "pill-json"}`}
                              >
                                {wf}
                              </span>
                            ))}
                            {group.status_buckets.map((bucket) => {
                              const cls = bucket.is_rst
                                ? "pill-rst"
                                : bucket.status >= 400
                                  ? "pill-fault"
                                  : "pill-ok";
                              const label = bucket.is_rst
                                ? group.count_total > 1
                                  ? `RST ×${bucket.count}`
                                  : "RST"
                                : group.count_total > 1
                                  ? `${bucket.status} ×${bucket.count}`
                                  : String(bucket.status);
                              return (
                                <span
                                  key={`${bucket.is_rst ? "rst" : bucket.status}`}
                                  className={`pill ${cls} tabular`}
                                >
                                  {label}
                                </span>
                              );
                            })}
                            {!negSpec && group.has_boundary_note && group.summary_note ? (
                              <NoteHoverTrigger
                                note={group.summary_note}
                                className="pill pill-warn pill-note-trigger"
                                onClick={() => toggleGroup(group.group_key)}
                              >
                                <Info size={11} strokeWidth={2} />
                                引擎能力边界
                              </NoteHoverTrigger>
                            ) : group.summary_note ? (
                              <NoteHoverTrigger
                                note={group.summary_note}
                                className="pill pill-note-icon pill-note-trigger"
                                onClick={() => toggleGroup(group.group_key)}
                              >
                                <Info size={11} strokeWidth={1.8} />
                              </NoteHoverTrigger>
                            ) : null}
                          </span>
                          {group.thinking_spec && (
                            <div className="cell-think-spec">
                              <span className="pill pill-think-intent">
                                {formatThinkingIntentLabel(group.thinking_spec.intent)}
                              </span>
                              <span className="pill pill-think-mech">
                                {formatThinkingMechanismLabel(group.thinking_spec.mechanism)}
                              </span>
                              <span className="pill pill-think-level">
                                {formatThinkingLevelLabel(group.thinking_spec.level)}
                              </span>
                              {(group.thinking_effects ?? []).map((eb) => (
                                <span
                                  key={eb.effect}
                                  className={`pill ${THINKING_EFFECT_CLASS[eb.effect] ?? ""} tabular`}
                                >
                                  {eb.label || formatThinkingEffectLabel(eb.effect)}
                                  {group.count_total > 1 ? ` ×${eb.count}` : ""}
                                </span>
                              ))}
                            </div>
                          )}
                        </div>
                      </td>
                      {showNegColumn && <td className="td-neg-param">{renderNegCell(negSpec)}</td>}
                      <td onClick={(e) => e.stopPropagation()}>
                        {singleChild ? (
                          <button
                            type="button"
                            className="btn btn-xs"
                            onClick={() => onOpenRequest(singleChild)}
                          >
                            <FileJson size={13} strokeWidth={1.5} />
                            请求
                          </button>
                        ) : (
                          <button
                            type="button"
                            className="btn btn-xs group-toggle-pill-btn"
                            onClick={() => toggleGroup(group.group_key)}
                          >
                            {isExpanded ? "收起" : `展开 (${group.count_total})`}
                          </button>
                        )}
                      </td>
                      <td onClick={(e) => e.stopPropagation()}>
                        {singleChild ? (
                          <button
                            type="button"
                            className="btn btn-xs"
                            onClick={() => onOpenResponse(singleChild)}
                          >
                            <MessageSquareCode size={13} strokeWidth={1.5} />
                            响应
                          </button>
                        ) : (
                          <span className="muted-dash">—</span>
                        )}
                      </td>
                      <td>
                        <div
                          className="group-providers-cell"
                          title={group.providers.map((p) => formatProviderLabel(p)).join("、")}
                        >
                          {group.providers.slice(0, 2).map((p) => (
                            <span
                              key={p}
                              className="pill pill-provider-compact"
                              title={formatProviderLabel(p)}
                            >
                              {formatProviderShortLabel(p)}
                            </span>
                          ))}
                          {group.providers.length > 2 && (
                            <button
                              type="button"
                              className="pill pill-overflow-count tabular"
                              title={`查看全部 ${group.providers.length} 个 Provider：${group.providers.map((p) => formatProviderLabel(p)).join("、")}`}
                              aria-label={`还有 ${group.providers.length - 2} 个 Provider`}
                              onClick={(e) => {
                                e.stopPropagation();
                                toggleGroup(group.group_key);
                              }}
                            >
                              +{group.providers.length - 2}
                            </button>
                          )}
                        </div>
                      </td>
                      <td>
                        <div
                          className="group-protocols-cell"
                          title={group.protocols.map((pr) => PROTOCOL_DISPLAY[pr] ?? pr).join(" · ")}
                        >
                          {group.protocols.slice(0, 2).map((pr) => (
                            <span key={pr} className="pill pill-proto-compact mono">
                              {PROTOCOL_DISPLAY[pr] ?? pr}
                            </span>
                          ))}
                          {group.protocols.length > 2 && (
                            <button
                              type="button"
                              className="pill pill-overflow-count tabular"
                              title={`查看全部 ${group.protocols.length} 个协议：${group.protocols.map((pr) => PROTOCOL_DISPLAY[pr] ?? pr).join(" · ")}`}
                              aria-label={`还有 ${group.protocols.length - 2} 个协议`}
                              onClick={(e) => {
                                e.stopPropagation();
                                toggleGroup(group.group_key);
                              }}
                            >
                              +{group.protocols.length - 2}
                            </button>
                          )}
                        </div>
                      </td>
                      <td onClick={(e) => e.stopPropagation()}>
                        <div
                          style={{
                            display: "flex",
                            alignItems: "center",
                            justifyContent: "space-between",
                            gap: 8,
                          }}
                        >
                          <div className="trait-pills">
                            {group.category && (
                              <span className="pill pill-category">
                                {formatCategoryLabel(group.category)}
                              </span>
                            )}
                            {group.vendor_only && (
                              <span
                                className={`pill ${group.vendor_only === "doubao" ? "pill-doubao" : "pill-vendor"}`}
                              >
                                {formatVendorOnlyLabel(group.vendor_only)}
                              </span>
                            )}
                            {singleChild?.has_sse_fault && (
                              <span className="pill pill-fault">
                                {sseFaultLabels[singleChild.sse_fault_type ?? ""] ?? "SSE 异常"}
                              </span>
                            )}
                          </div>
                          <div className="row-actions">
                            <button
                              type="button"
                              className="btn btn-icon-only"
                              title={`回放本组全部 ${group.count_total} 条 Case`}
                              aria-label={`回放场景组 ${group.group_title}`}
                              onClick={() => onQuickReplayGroup(childIds)}
                            >
                              <Play size={13} strokeWidth={1.5} />
                            </button>
                            {singleChild && (
                              <>
                                <button
                                  type="button"
                                  className="btn btn-icon-only"
                                  title="编辑场景元数据"
                                  aria-label={`编辑 ${singleChild.name}`}
                                  onClick={() => onOpenEdit(singleChild)}
                                >
                                  <Pencil size={13} strokeWidth={1.5} />
                                </button>
                                <button
                                  type="button"
                                  className="btn btn-icon-only btn-danger-ghost"
                                  title="删除场景"
                                  aria-label={`删除 ${singleChild.name}`}
                                  onClick={() => onDelete(singleChild)}
                                >
                                  <Trash2 size={13} strokeWidth={1.5} />
                                </button>
                              </>
                            )}
                          </div>
                        </div>
                      </td>
                    </tr>

                    {isExpanded &&
                      group.children.map((child) => {
                        const isChildSelected = selectedIds.includes(child.id);
                        const isReset =
                          child.status === 0 || child.sse_fault_type === "sse_tcp_reset";
                        const isNegative = !isReset && child.status >= 400;
                        const statusClass = isReset
                          ? "pill-rst"
                          : isNegative
                            ? "pill-fault"
                            : "pill-ok";
                        const cNeg = child.negative_spec;
                        const showChildNegDiff =
                          Boolean(cNeg) &&
                          (cNeg?.field !== negSpec?.field ||
                            (cNeg?.value && cNeg.value !== negSpec?.value));

                        return (
                          <tr
                            key={child.id}
                            className={`scenario-child-row ${isChildSelected ? "selected" : ""}`}
                          >
                            <td className="child-indent-cell">
                              <ModernCheckbox
                                ariaLabel={`选择场景 ${child.name} ${child.suite} ${child.protocol}`}
                                checked={isChildSelected}
                                onCheckedChange={() => onToggleSelect(child.id)}
                              />
                            </td>
                            <td className="cell-id child-seq-cell">
                              <span className="tree-branch" aria-hidden="true">
                                └
                              </span>
                              <span>#{child.seq_no}</span>
                            </td>
                            <td>
                              <div className="child-case-wrap">
                                <span className="child-case-sub">
                                  <span className="pill pill-suite-child mono">
                                    {formatSuiteLabel(child.suite)}
                                  </span>
                                  <span
                                    className={`pill ${child.wire_format === "SSE" ? "pill-sse" : "pill-json"}`}
                                  >
                                    {child.wire_format}
                                    {child.wire_format === "SSE" && child.frame_count > 0
                                      ? ` · ${child.frame_count}帧`
                                      : ""}
                                  </span>
                                  <span className={`pill ${statusClass} tabular`}>
                                    {isReset ? "RST" : child.status}
                                  </span>
                                  {child.thinking_spec?.effect && (
                                    <span
                                      className={`pill ${THINKING_EFFECT_CLASS[child.thinking_spec.effect] ?? ""}`}
                                    >
                                      {formatThinkingEffectLabel(child.thinking_spec.effect)}
                                    </span>
                                  )}
                                  {!cNeg && isNegative && child.note ? (
                                    <NoteHoverTrigger
                                      note={child.note}
                                      className="pill pill-warn pill-note-trigger"
                                      onClick={() => onOpenResponse(child)}
                                    >
                                      <Info size={11} strokeWidth={2} />
                                      引擎能力边界
                                    </NoteHoverTrigger>
                                  ) : child.note ? (
                                    <NoteHoverTrigger
                                      note={child.note}
                                      className="pill pill-note-icon pill-note-trigger"
                                      onClick={() => onOpenResponse(child)}
                                    >
                                      <Info size={11} strokeWidth={1.8} />
                                    </NoteHoverTrigger>
                                  ) : null}
                                  {child.case_id && (
                                    <span className="child-case-id mono" title={child.name}>
                                      {child.case_id}
                                    </span>
                                  )}
                                </span>
                              </div>
                            </td>
                            {showNegColumn && (
                              <td className="td-neg-param">
                                {showChildNegDiff ? renderNegCell(cNeg) : <span className="muted-dash">—</span>}
                              </td>
                            )}
                            <td>
                              <button
                                type="button"
                                className="btn btn-xs"
                                onClick={() => onOpenRequest(child)}
                              >
                                <FileJson size={13} strokeWidth={1.5} />
                                请求
                              </button>
                            </td>
                            <td>
                              <button
                                type="button"
                                className="btn btn-xs"
                                onClick={() => onOpenResponse(child)}
                              >
                                <MessageSquareCode size={13} strokeWidth={1.5} />
                                响应
                              </button>
                            </td>
                            <td>
                              <span className="pill">{formatProviderLabel(child.provider)}</span>
                            </td>
                            <td>
                              <span
                                className="mono"
                                style={{ fontSize: 12, color: "var(--text-secondary)" }}
                              >
                                {PROTOCOL_DISPLAY[child.protocol] ?? child.protocol}
                              </span>
                            </td>
                            <td>
                              <div
                                style={{
                                  display: "flex",
                                  alignItems: "center",
                                  justifyContent: "space-between",
                                  gap: 8,
                                }}
                              >
                                <div className="trait-pills">
                                  {child.vendor_only && !group.vendor_only && (
                                    <span
                                      className={`pill ${child.vendor_only === "doubao" ? "pill-doubao" : "pill-vendor"}`}
                                    >
                                      {formatVendorOnlyLabel(child.vendor_only)}
                                    </span>
                                  )}
                                  {child.has_sse_fault && (
                                    <span className="pill pill-fault">
                                      {sseFaultLabels[child.sse_fault_type ?? ""] ?? "SSE 异常"}
                                    </span>
                                  )}
                                </div>
                                <div className="row-actions">
                                  <button
                                    type="button"
                                    className="btn btn-icon-only"
                                    title="回放此 Case"
                                    aria-label={`回放 ${child.name}`}
                                    onClick={() => onQuickReplay(child)}
                                  >
                                    <Play size={13} strokeWidth={1.5} />
                                  </button>
                                  <button
                                    type="button"
                                    className="btn btn-icon-only"
                                    title="编辑此 Case 元数据"
                                    aria-label={`编辑 ${child.name}`}
                                    onClick={() => onOpenEdit(child)}
                                  >
                                    <Pencil size={13} strokeWidth={1.5} />
                                  </button>
                                  <button
                                    type="button"
                                    className="btn btn-icon-only btn-danger-ghost"
                                    title="删除此 Case"
                                    aria-label={`删除 ${child.name}`}
                                    onClick={() => onDelete(child)}
                                  >
                                    <Trash2 size={13} strokeWidth={1.5} />
                                  </button>
                                </div>
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                  </Fragment>
                );
              })
            ) : (
              flatItems.map((item) => {
                const isSelected = selectedIds.includes(item.id);
                const isReset = item.status === 0 || item.sse_fault_type === "sse_tcp_reset";
                const isNegative = !isReset && item.status >= 400;
                const statusClass = isReset ? "pill-rst" : isNegative ? "pill-fault" : "pill-ok";
                const negSpec = item.negative_spec;
                return (
                  <tr key={item.id} className={isSelected ? "selected" : ""}>
                    <td>
                      <ModernCheckbox
                        ariaLabel={`选择场景 ${item.name}`}
                        checked={isSelected}
                        onCheckedChange={() => onToggleSelect(item.id)}
                      />
                    </td>
                    <td className="cell-id">{item.seq_no}</td>
                    <td>
                      <div className="cell-name-wrap">
                        <span
                          className="cell-name-main"
                          title={item.description ? `${item.name} — ${item.description}` : item.name}
                        >
                          {item.name}
                        </span>
                        <span className="cell-name-sub">
                          <span className={`pill ${item.wire_format === "SSE" ? "pill-sse" : "pill-json"}`}>
                            {item.wire_format}
                            {item.wire_format === "SSE" && item.frame_count > 0
                              ? ` · ${item.frame_count}帧`
                              : ""}
                          </span>
                          <span
                            className={`pill ${statusClass} tabular`}
                            title={
                              isReset
                                ? "TCP 连接中断故障场景"
                                : isNegative
                                  ? `HTTP ${item.status}`
                                  : `HTTP ${item.status}`
                            }
                          >
                            {isReset ? "RST" : item.status}
                          </span>
                          {!negSpec && isNegative && item.note ? (
                            <NoteHoverTrigger
                              note={item.note}
                              className="pill pill-warn pill-note-trigger"
                              onClick={() => onOpenResponse(item)}
                            >
                              <Info size={11} strokeWidth={2} />
                              引擎能力边界
                            </NoteHoverTrigger>
                          ) : item.note ? (
                            <NoteHoverTrigger
                              note={item.note}
                              className="pill pill-note-icon pill-note-trigger"
                              onClick={() => onOpenResponse(item)}
                            >
                              <Info size={11} strokeWidth={1.8} />
                            </NoteHoverTrigger>
                          ) : null}
                          {item.turn_count > 1 && <span className="pill">{item.turn_count} 轮</span>}
                          <span className="mono" style={{ overflow: "hidden", textOverflow: "ellipsis" }}>
                            {formatSuiteLabel(item.suite)}
                          </span>
                        </span>
                        {item.thinking_spec && (
                          <div className="cell-think-spec">
                            <span className="pill pill-think-intent">
                              {formatThinkingIntentLabel(item.thinking_spec.intent)}
                            </span>
                            <span className="pill pill-think-mech">
                              {formatThinkingMechanismLabel(item.thinking_spec.mechanism)}
                            </span>
                            <span className="pill pill-think-level">
                              {formatThinkingLevelLabel(item.thinking_spec.level)}
                            </span>
                            {item.thinking_spec.effect && (
                              <span
                                className={`pill ${THINKING_EFFECT_CLASS[item.thinking_spec.effect] ?? ""}`}
                              >
                                {formatThinkingEffectLabel(item.thinking_spec.effect)}
                              </span>
                            )}
                          </div>
                        )}
                      </div>
                    </td>
                    {showNegColumn && <td className="td-neg-param">{renderNegCell(negSpec)}</td>}
                    <td>
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => onOpenRequest(item)}
                      >
                        <FileJson size={13} strokeWidth={1.5} />
                        请求
                      </button>
                    </td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => onOpenResponse(item)}
                      >
                        <MessageSquareCode size={13} strokeWidth={1.5} />
                        响应
                      </button>
                    </td>
                    <td>
                      <span className="pill">{formatProviderLabel(item.provider)}</span>
                    </td>
                    <td>
                      <span className="mono" style={{ fontSize: 12, color: "var(--text-secondary)" }}>
                        {PROTOCOL_DISPLAY[item.protocol] ?? item.protocol}
                      </span>
                    </td>
                    <td>
                      <div
                        style={{
                          display: "flex",
                          alignItems: "center",
                          justifyContent: "space-between",
                          gap: 8,
                        }}
                      >
                        <div className="trait-pills">
                          {item.category && (
                            <span className="pill pill-category">
                              {formatCategoryLabel(item.category)}
                            </span>
                          )}
                          {item.vendor_only && (
                            <span
                              className={`pill ${item.vendor_only === "doubao" ? "pill-doubao" : "pill-vendor"}`}
                              title={
                                item.vendor_only === "doubao"
                                  ? "火山引擎豆包独有协议扩展"
                                  : `${formatVendorOnlyLabel(item.vendor_only)}专属能力`
                              }
                            >
                              {formatVendorOnlyLabel(item.vendor_only)}
                            </span>
                          )}
                          {item.has_sse_fault && (
                            <span
                              className="pill pill-fault"
                              title={
                                item.sse_fault_type
                                  ? `${sseFaultLabels[item.sse_fault_type] ?? item.sse_fault_type} (${item.sse_fault_type})`
                                  : "SSE 流传输异常"
                              }
                            >
                              {sseFaultLabels[item.sse_fault_type ?? ""] ?? "SSE 异常"}
                            </span>
                          )}
                        </div>
                        <div className="row-actions">
                          <button
                            type="button"
                            className="btn btn-icon-only"
                            title="前往回放页运行此场景"
                            aria-label={`回放 ${item.name}`}
                            onClick={() => onQuickReplay(item)}
                          >
                            <Play size={13} strokeWidth={1.5} />
                          </button>
                          <button
                            type="button"
                            className="btn btn-icon-only"
                            title="编辑场景元数据"
                            aria-label={`编辑 ${item.name}`}
                            onClick={() => onOpenEdit(item)}
                          >
                            <Pencil size={13} strokeWidth={1.5} />
                          </button>
                          <button
                            type="button"
                            className="btn btn-icon-only btn-danger-ghost"
                            title="删除场景"
                            aria-label={`删除 ${item.name}`}
                            onClick={() => onDelete(item)}
                          >
                            <Trash2 size={13} strokeWidth={1.5} />
                          </button>
                        </div>
                      </div>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>

      {/* Pagination Bar */}
      <div className="pagination-bar">
        <div className="pagination-meta">
          {isGrouped ? (
            <>
              共 <strong>{totalGroups}</strong> 个场景组（覆盖 <strong>{totalGroupScenarios}</strong> 条
              Case） · 第 {currentPage} / {totalPages} 页
            </>
          ) : (
            <>
              共 <strong>{totalFlat}</strong> 条场景 · 第 {currentPage} / {totalPages} 页
            </>
          )}
        </div>
        <div className="pagination-controls" aria-label="分页导航">
          <div style={{ width: 96, marginRight: 8 }}>
            <ModernSelect
              ariaLabel="每页条数"
              size="sm"
              value={String(pageSize)}
              options={PAGE_SIZE_OPTIONS}
              onValueChange={(v) => onPageSizeChange(Number(v))}
            />
          </div>
          <button
            type="button"
            className="page-btn"
            disabled={currentPage <= 1}
            onClick={() => onPageChange(currentPage - 1)}
          >
            上一页
          </button>
          {buildPageNumbers(currentPage, totalPages).map((entry, idx) =>
            entry === "..." ? (
              <span key={`el-${idx}`} className="page-ellipsis">
                ...
              </span>
            ) : (
              <button
                key={entry}
                type="button"
                className={`page-btn ${entry === currentPage ? "active" : ""}`}
                onClick={() => onPageChange(entry)}
              >
                {entry}
              </button>
            )
          )}
          <button
            type="button"
            className="page-btn"
            disabled={currentPage >= totalPages}
            onClick={() => onPageChange(currentPage + 1)}
          >
            下一页
          </button>
        </div>
      </div>
    </>
  );
}
