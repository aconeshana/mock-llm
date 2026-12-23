import { useState } from "react";
import {
  ChevronDown,
  ChevronUp,
  Database,
  FileCode2,
  FolderPlus,
  Grid3x3,
  Layers,
  LayoutList,
  Network,
  PlayCircle,
  Radio,
  Server,
} from "lucide-react";
import { ModernCheckbox } from "./ui/Checkbox";
import { formatProviderLabel, formatSuiteLabel } from "../utils/labels";
import type { FacetSummary, MountReplayStatus } from "../types/studio";

export type StudioPage = "overview" | "scenarios" | "record" | "replay" | "endpoints";

interface SidebarNavProps {
  activePage: StudioPage;
  onNavigate: (page: StudioPage) => void;
  storageBackend: "file" | "mysql";
  openapiUrl: string;
  mountStatus: MountReplayStatus;
  facets: FacetSummary | null;
  endpointCount: number;
  selectedProviders: string[];
  selectedProtocols: string[];
  selectedSuite: string;
  onToggleProvider: (provider: string) => void;
  onClearProviders: () => void;
  onToggleProtocol: (protocol: string) => void;
  onClearProtocols: () => void;
  onSelectSuite: (suiteId: string) => void;
  onCreateSuite: (name: string, description: string) => Promise<void>;
  onUnmountReplay: () => Promise<void>;
}

export function SidebarNav({
  activePage,
  onNavigate,
  storageBackend,
  openapiUrl,
  mountStatus,
  facets,
  endpointCount,
  selectedProviders,
  selectedProtocols,
  selectedSuite,
  onToggleProvider,
  onClearProviders,
  onToggleProtocol,
  onClearProtocols,
  onSelectSuite,
  onCreateSuite,
  onUnmountReplay,
}: SidebarNavProps) {
  const [showMoreProviders, setShowMoreProviders] = useState(false);
  const [creatingSuite, setCreatingSuite] = useState(false);
  const [suiteName, setSuiteName] = useState("");
  const [suiteDesc, setSuiteDesc] = useState("");

  const allProviders = (facets?.providers ?? [])
    .filter((p) => p.count > 0 || selectedProviders.includes(p.key))
    .map((p) => ({
      ...p,
      label: formatProviderLabel(p.label || p.key),
    }));

  const featuredProviders = allProviders.filter((p) => p.featured);
  const extraProviders = allProviders.filter((p) => !p.featured);
  const shouldCollapseExtra = allProviders.length > 4 && extraProviders.length > 0;
  const visibleProviders = !shouldCollapseExtra || showMoreProviders ? allProviders : featuredProviders;

  const protocols = (facets?.protocols ?? []).filter(
    (p) => p.count > 0 || selectedProtocols.includes(p.key)
  );

  const suites = facets?.suites ?? [];

  async function handleSubmitSuite(e: React.FormEvent) {
    e.preventDefault();
    if (!suiteName.trim()) return;
    await onCreateSuite(suiteName.trim(), suiteDesc.trim());
    setSuiteName("");
    setSuiteDesc("");
    setCreatingSuite(false);
  }

  return (
    <aside className="sidebar" aria-label="主导航与分类">
      <div className="brand-header">
        <div className="brand-title-row">
          <h1 className="brand-title">Mock LLM Studio</h1>
          <span className="status-dot" title="后端服务在线" />
        </div>
        <div className="brand-meta">
          <span className="meta-pill" title="当前存储抽象后端 (支持 file / mysql)">
            <Database size={12} strokeWidth={1.5} />
            {storageBackend === "mysql" ? "MySQL Store" : "File Store"}
          </span>
          <a
            className="meta-pill"
            href={openapiUrl}
            target="_blank"
            rel="noreferrer"
            title="AI 无头调用 OpenAPI 3.1.0 契约"
          >
            <FileCode2 size={12} strokeWidth={1.5} />
            OpenAPI
          </a>
        </div>
        {mountStatus.loaded && (
          <div className="brand-meta">
            <span className="meta-pill mounted" title={`已挂载到 Mock 服务端 (${mountStatus.match_mode})`}>
              <Server size={11} strokeWidth={1.6} />
              Mock: {mountStatus.active_cassette}
            </span>
            <button type="button" className="facet-clear-btn" onClick={() => void onUnmountReplay()}>
              卸载
            </button>
          </div>
        )}
      </div>

      {/* Primary Page Menu */}
      <nav className="primary-nav" aria-label="工作台菜单">
        <button
          type="button"
          className={`nav-item ${activePage === "overview" ? "active" : ""}`}
          aria-current={activePage === "overview" ? "page" : undefined}
          onClick={() => onNavigate("overview")}
        >
          <span className="nav-item-left">
            <Grid3x3 size={15} strokeWidth={1.7} />
            <span>覆盖总览</span>
          </span>
        </button>

        <button
          type="button"
          className={`nav-item ${activePage === "scenarios" ? "active" : ""}`}
          aria-current={activePage === "scenarios" ? "page" : undefined}
          onClick={() => onNavigate("scenarios")}
        >
          <span className="nav-item-left">
            <LayoutList size={15} strokeWidth={1.7} />
            <span>场景管理</span>
          </span>
          <span className="nav-badge">{facets?.total_scenarios ?? 0}</span>
        </button>

        <button
          type="button"
          className={`nav-item ${activePage === "record" ? "active" : ""}`}
          aria-current={activePage === "record" ? "page" : undefined}
          onClick={() => onNavigate("record")}
        >
          <span className="nav-item-left">
            <Radio size={15} strokeWidth={1.7} />
            <span>录制中心</span>
          </span>
        </button>

        <button
          type="button"
          className={`nav-item ${activePage === "replay" ? "active" : ""}`}
          aria-current={activePage === "replay" ? "page" : undefined}
          onClick={() => onNavigate("replay")}
        >
          <span className="nav-item-left">
            <PlayCircle size={15} strokeWidth={1.7} />
            <span>回放测试</span>
          </span>
          {mountStatus.loaded && <span className="nav-badge mounted">Mock</span>}
        </button>

        <button
          type="button"
          className={`nav-item ${activePage === "endpoints" ? "active" : ""}`}
          aria-current={activePage === "endpoints" ? "page" : undefined}
          onClick={() => onNavigate("endpoints")}
        >
          <span className="nav-item-left">
            <Network size={15} strokeWidth={1.7} />
            <span>端点管理</span>
          </span>
          {endpointCount > 0 && <span className="nav-badge">{endpointCount}</span>}
        </button>
      </nav>

      <hr className="sidebar-divider" />

      {/* Contextual Facets on Scenario Management Page */}
      {activePage === "scenarios" ? (
        <>
          <section className="facet-card" aria-label="Provider 分类">
            <div className="facet-card-header">
              <h2 className="facet-card-title">Provider</h2>
              {selectedProviders.length > 0 && (
                <button type="button" className="facet-clear-btn" onClick={onClearProviders}>
                  重置
                </button>
              )}
            </div>
            <div className="facet-list">
              {visibleProviders.map((item) => {
                const checked = selectedProviders.includes(item.key);
                return (
                  <div
                    key={item.key}
                    className={`facet-row ${checked ? "active" : ""}`}
                    onClick={() => onToggleProvider(item.key)}
                  >
                    <span className="facet-row-left" onClick={(e) => e.stopPropagation()}>
                      <ModernCheckbox
                        checked={checked}
                        ariaLabel={`筛选 Provider ${item.label}`}
                        onCheckedChange={() => onToggleProvider(item.key)}
                      />
                      <span
                        className="facet-row-label"
                        onClick={() => onToggleProvider(item.key)}
                      >
                        {item.label}
                      </span>
                    </span>
                    <span className="facet-count">{item.count}</span>
                  </div>
                );
              })}
            </div>
            {shouldCollapseExtra && (
              <button
                type="button"
                className="facet-more-btn"
                onClick={() => setShowMoreProviders((v) => !v)}
              >
                {showMoreProviders ? (
                  <>
                    收起 <ChevronUp size={14} strokeWidth={1.5} />
                  </>
                ) : (
                  <>
                    更多 ({extraProviders.length}) <ChevronDown size={14} strokeWidth={1.5} />
                  </>
                )}
              </button>
            )}
          </section>

          <section className="facet-card" aria-label="协议分类">
            <div className="facet-card-header">
              <h2 className="facet-card-title">协议</h2>
              {selectedProtocols.length > 0 && (
                <button type="button" className="facet-clear-btn" onClick={onClearProtocols}>
                  重置
                </button>
              )}
            </div>
            <div className="facet-list">
              {protocols.map((item) => {
                const checked = selectedProtocols.includes(item.key);
                return (
                  <div
                    key={item.key}
                    className={`facet-row ${checked ? "active" : ""}`}
                    onClick={() => onToggleProtocol(item.key)}
                  >
                    <span className="facet-row-left" onClick={(e) => e.stopPropagation()}>
                      <ModernCheckbox
                        checked={checked}
                        ariaLabel={`筛选协议 ${item.label}`}
                        onCheckedChange={() => onToggleProtocol(item.key)}
                      />
                      <span
                        className="facet-row-label"
                        onClick={() => onToggleProtocol(item.key)}
                      >
                        {item.label}
                      </span>
                    </span>
                    <span className="facet-count">{item.count}</span>
                  </div>
                );
              })}
            </div>
          </section>

          <section className="facet-card" aria-label="测试集管理">
            <div className="facet-card-header">
              <h2 className="facet-card-title">
                <Layers size={14} strokeWidth={1.5} />
                测试集
              </h2>
              <button
                type="button"
                className="facet-clear-btn"
                title="新建测试集"
                onClick={() => setCreatingSuite((v) => !v)}
              >
                <FolderPlus size={14} strokeWidth={1.5} />
              </button>
            </div>

            {creatingSuite && (
              <form onSubmit={(e) => void handleSubmitSuite(e)} className="form-stack" style={{ gap: 6 }}>
                <input
                  type="text"
                  className="text-input"
                  placeholder="测试集名称"
                  value={suiteName}
                  onChange={(e) => setSuiteName(e.target.value)}
                />
                <input
                  type="text"
                  className="text-input"
                  placeholder="说明 (可选)"
                  value={suiteDesc}
                  onChange={(e) => setSuiteDesc(e.target.value)}
                />
                <div style={{ display: "flex", gap: 6 }}>
                  <button type="submit" className="btn btn-primary btn-xs" style={{ flex: 1 }}>
                    创建
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs"
                    onClick={() => setCreatingSuite(false)}
                  >
                    取消
                  </button>
                </div>
              </form>
            )}

            <div className="facet-list">
              <button
                type="button"
                className={`suite-item ${selectedSuite === "" ? "active" : ""}`}
                onClick={() => onSelectSuite("")}
              >
                <span className="suite-item-name">全部场景</span>
                <span className="facet-count">{facets?.total_scenarios ?? 0}</span>
              </button>
              {suites.map((st) => (
                <button
                  key={st.id}
                  type="button"
                  className={`suite-item ${selectedSuite === st.id ? "active" : ""}`}
                  onClick={() => onSelectSuite(st.id)}
                  title={st.description || st.name}
                >
                  <span className="suite-item-name">{formatSuiteLabel(st.id)}</span>
                  <span className="facet-count">{st.scenario_count}</span>
                </button>
              ))}
            </div>
          </section>
        </>
      ) : (
        /* Compact Studio Overview when on /record or /replay */
        <section className="facet-card" aria-label="资产概览">
          <div className="facet-card-header">
            <h2 className="facet-card-title">资产概览</h2>
          </div>
          <div className="sidebar-summary-grid">
            <div className="sidebar-stat-box">
              <span className="sidebar-stat-val">{facets?.total_scenarios ?? 0}</span>
              <span className="sidebar-stat-label">已录入场景</span>
            </div>
            <div className="sidebar-stat-box">
              <span className="sidebar-stat-val">{suites.length}</span>
              <span className="sidebar-stat-label">测试集</span>
            </div>
            <div className="sidebar-stat-box">
              <span className="sidebar-stat-val">{facets?.tools_count ?? 0}</span>
              <span className="sidebar-stat-label">工具调用</span>
            </div>
            <div className="sidebar-stat-box">
              <span className="sidebar-stat-val">{facets?.sse_fault_count ?? 0}</span>
              <span className="sidebar-stat-label">SSE 异常</span>
            </div>
          </div>
        </section>
      )}
    </aside>
  );
}
