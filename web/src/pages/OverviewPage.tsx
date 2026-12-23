import { useCallback, useEffect, useState } from "react";
import { ArrowRight, Plus, RotateCcw, X } from "lucide-react";
import { studioApi } from "../api/client";
import { formatCategoryLabel, formatProviderLabel } from "../utils/labels";
import type {
  CoverageLayerSummary,
  CoverageMatrixResponse,
  CoverageMatrixRow,
} from "../types/studio";

interface OverviewPageProps {
  onJumpToRow: (row: CoverageMatrixRow, activeDims: string[]) => void;
  onInspectScenarioById: (id: string) => void;
}

// Default shows all 11 pure input dimensions (including multimodal, thinking, tool_choice, format, etc.)
// so users can freely remove any column via "×" — including "protocol" — to drill into any subset.
const DEFAULT_ALL_DIMS = [
  "protocol",
  "provider",
  "stream",
  "max_tokens",
  "effort",
  "thinking",
  "functions",
  "tool_choice",
  "format",
  "multimodal",
  "temperature",
];

const DIM_LABELS_FALLBACK: Record<string, string> = {
  protocol: "协议",
  provider: "Provider",
  stream: "流式",
  max_tokens: "max_tokens",
  effort: "effort",
  thinking: "thinking",
  functions: "functions",
  tool_choice: "tool_choice",
  format: "format",
  multimodal: "multimodal",
  temperature: "temperature",
};

function formatCellValue(dim: string, val: string): string {
  if (!val || val === "-") return "—";
  if (dim === "provider") return formatProviderLabel(val);
  if (dim === "category") return formatCategoryLabel(val);
  if (dim === "protocol" && val === "responses") return "Responses";
  return val;
}

function sameDims(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((v, i) => v === b[i]);
}

export function OverviewPage({ onJumpToRow, onInspectScenarioById }: OverviewPageProps) {
  const [activeDims, setActiveDims] = useState<string[]>(DEFAULT_ALL_DIMS);
  const [page, setPage] = useState(1);
  const [data, setData] = useState<CoverageMatrixResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [addMenuOpen, setAddMenuOpen] = useState(false);

  const loadMatrix = useCallback(async (dims: string[], nextPage: number) => {
    setLoading(true);
    setError("");
    try {
      const resp = await studioApi.getCoverageMatrix({
        dims,
        page: nextPage,
        page_size: 30,
      });
      setData(resp);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadMatrix(activeDims, page);
  }, [activeDims, page, loadMatrix]);

  const availableDims = data?.available_dimensions ?? [];
  const layers: CoverageLayerSummary[] = data?.layered_summaries ?? [];
  const dimMetaMap = new Map(availableDims.map((d) => [d.key, d]));
  const removedDims = availableDims.filter((d) => !activeDims.includes(d.key));

  const isLowDimRatio = activeDims.length <= 3 && !data?.cartesian_overflow;
  const isDefaultSubset = sameDims(activeDims, DEFAULT_ALL_DIMS);

  function handleRemoveDim(key: string) {
    if (activeDims.length <= 1) return;
    setActiveDims(activeDims.filter((d) => d !== key));
    setPage(1);
  }

  function handleAddDim(key: string) {
    if (activeDims.includes(key)) return;
    const ordered = availableDims
      .map((d) => d.key)
      .filter((k) => k === key || activeDims.includes(k));
    setActiveDims(ordered.length > 0 ? ordered : [...activeDims, key]);
    setAddMenuOpen(false);
    setPage(1);
  }

  function handleSelectLayer(dims: string[]) {
    if (sameDims(activeDims, dims)) {
      setActiveDims(DEFAULT_ALL_DIMS);
    } else {
      setActiveDims(dims);
    }
    setAddMenuOpen(false);
    setPage(1);
  }

  function handleReset() {
    setActiveDims(DEFAULT_ALL_DIMS);
    setAddMenuOpen(false);
    setPage(1);
  }

  return (
    <div className="overview-page">
      <header className="page-header">
        <h2 className="page-title">覆盖总览</h2>
        <div className="page-header-actions">
          <div className="add-dim-wrap">
            <button
              type="button"
              className="btn"
              disabled={removedDims.length === 0}
              onClick={() => setAddMenuOpen((v) => !v)}
              aria-expanded={addMenuOpen}
            >
              <Plus size={14} strokeWidth={1.6} />
              维度
              {removedDims.length > 0 ? ` (${removedDims.length})` : ""}
            </button>
            {addMenuOpen && removedDims.length > 0 && (
              <div className="add-dim-popover" role="menu" aria-label="可添加维度">
                {removedDims.map((d) => (
                  <button
                    key={d.key}
                    type="button"
                    role="menuitem"
                    className="add-dim-item"
                    onClick={() => handleAddDim(d.key)}
                  >
                    <span>{d.label}</span>
                    <span className="muted-count tabular">{d.distinct_count}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
          {!isDefaultSubset && (
            <button type="button" className="btn" onClick={handleReset}>
              <RotateCcw size={13} strokeWidth={1.5} />
              重置
            </button>
          )}
        </div>
      </header>

      {error && (
        <div className="banner-result err" role="alert">
          {error}
        </div>
      )}

      {/* Cross-feature orthogonal coupling strip (L1 high-risk couplings, L2 dialect, L3 constraint) */}
      {layers.length > 0 && (
        <section className="layer-strip" aria-label="正交高危耦合覆盖视图">
          {layers.map((layer) => {
            const active = sameDims(activeDims, layer.dims);
            return (
              <button
                key={layer.key}
                type="button"
                className={`layer-card ${active ? "active" : ""}`}
                aria-pressed={active}
                onClick={() => handleSelectLayer(layer.dims)}
              >
                <div className="layer-card-top">
                  <span className="layer-card-label">
                    <span className="layer-card-tier">{layer.layer}</span>
                    {layer.label}
                  </span>
                  <span className="layer-card-ratio tabular">
                    {layer.covered_combinations}/{layer.space_size}
                  </span>
                </div>
                <div className="layer-bar-track">
                  <div
                    className="layer-bar-fill"
                    style={{ width: `${Math.min(100, layer.coverage_ratio)}%` }}
                  />
                </div>
              </button>
            );
          })}
        </section>
      )}

      {/* Clean Matrix Card */}
      <section className="panel-card catalog-card" aria-label="覆盖矩阵明细">
        <div className="matrix-meta-bar">
          <div className="matrix-meta-left tabular">
            <span>
              <strong>{data?.covered_combinations ?? 0}</strong> 组
            </span>
            {isLowDimRatio && (
              <>
                <span className="matrix-meta-sep">·</span>
                <span>
                  空间 <strong>{data?.cartesian_product}</strong>
                </span>
                <span className="matrix-meta-sep">·</span>
                <span className="matrix-meta-accent">
                  {(data?.coverage_ratio ?? 0).toFixed(1)}%
                </span>
              </>
            )}
            <span className="matrix-meta-sep">·</span>
            <span>{data?.total_scenarios ?? 0} 条场景</span>
          </div>
          <span className="matrix-meta-dimcount tabular">
            {activeDims.length} / {data?.total_dimensions ?? 11} 维度
          </span>
        </div>

        <div className="table-wrap">
          <table className="coverage-matrix-table">
            <thead>
              <tr>
                {activeDims.map((dk) => {
                  const meta = dimMetaMap.get(dk);
                  const label = meta?.label ?? DIM_LABELS_FALLBACK[dk] ?? dk;
                  const canRemove = activeDims.length > 1;
                  return (
                    <th key={dk} className="th-dim">
                      <div className="th-dim-inner">
                        <span className="th-dim-label">{label}</span>
                        <span className="th-dim-count tabular">{meta?.distinct_count ?? 0}</span>
                        {canRemove && (
                          <button
                            type="button"
                            className="th-dim-remove"
                            aria-label={`移除维度 ${label}`}
                            title={`移除 ${label}`}
                            onClick={() => handleRemoveDim(dk)}
                          >
                            <X size={11} strokeWidth={1.8} />
                          </button>
                        )}
                      </div>
                    </th>
                  );
                })}
                <th className="th-sticky-right">场景</th>
              </tr>
            </thead>
            <tbody>
              {loading && !data ? (
                <tr>
                  <td colSpan={activeDims.length + 1} className="empty-state">
                    加载中...
                  </td>
                </tr>
              ) : (data?.rows.length ?? 0) === 0 ? (
                <tr>
                  <td colSpan={activeDims.length + 1} className="empty-state">
                    无覆盖记录
                  </td>
                </tr>
              ) : (
                data!.rows.map((row) => {
                  const statusText = (row.status_buckets ?? [])
                    .map((b) =>
                      b.is_rst
                        ? row.scenario_count > 1
                          ? `RST:${b.count}`
                          : "RST"
                        : row.scenario_count > 1
                          ? `${b.status}:${b.count}`
                          : String(b.status)
                    )
                    .join(" · ");
                  const hasErr = (row.status_buckets ?? []).some(
                    (b) => b.is_rst || b.status >= 400
                  );
                  return (
                    <tr key={row.tuple_key}>
                      {activeDims.map((dk) => {
                        const rawVal = row.values[dk] ?? "-";
                        const isEmpty = rawVal === "-";
                        const isKeyDim = dk === "protocol" || dk === "provider";
                        return (
                          <td
                            key={dk}
                            className={`td-dim ${isEmpty ? "td-dim-empty" : ""} ${isKeyDim ? "td-dim-key" : "mono"}`}
                            title={isEmpty ? undefined : rawVal}
                          >
                            {formatCellValue(dk, rawVal)}
                          </td>
                        );
                      })}
                      <td className="td-sticky-right">
                        <div className="matrix-jump-cell">
                          <span className="matrix-count tabular">{row.scenario_count}</span>
                          {statusText && (
                            <span
                              className={`matrix-status-text tabular ${hasErr ? "has-err" : ""}`}
                            >
                              {statusText}
                            </span>
                          )}
                          {row.group_ids.length === 1 && (
                            <span className="matrix-gids mono">{row.group_ids[0]}</span>
                          )}
                          <button
                            type="button"
                            className="matrix-jump-link"
                            onClick={() => {
                              if (row.scenario_count === 1 && row.sample_scenarios[0]) {
                                onInspectScenarioById(row.sample_scenarios[0].id);
                              } else {
                                onJumpToRow(row, activeDims);
                              }
                            }}
                          >
                            {row.scenario_count === 1 ? "查看" : "跳转"}
                            <ArrowRight size={12} strokeWidth={1.6} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>

        <footer className="pagination-bar">
          <div className="tabular">
            第 <strong>{data?.page ?? 1}</strong> / <strong>{data?.total_pages ?? 1}</strong> 页
          </div>
          <div className="pagination-controls">
            <button
              type="button"
              className="page-btn"
              disabled={(data?.page ?? 1) <= 1}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
            >
              上一页
            </button>
            <button
              type="button"
              className="page-btn"
              disabled={(data?.page ?? 1) >= (data?.total_pages ?? 1)}
              onClick={() => setPage((p) => Math.min(data?.total_pages ?? 1, p + 1))}
            >
              下一页
            </button>
          </div>
        </footer>
      </section>
    </div>
  );
}
