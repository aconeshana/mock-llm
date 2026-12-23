import { useCallback, useEffect, useState } from "react";
import { Layers, List, Play, Plus } from "lucide-react";
import { studioApi } from "./api/client";
import { FilterToolbar } from "./components/FilterToolbar";
import { PayloadDrawer, type DrawerTab } from "./components/PayloadDrawer";
import { ScenarioTable } from "./components/ScenarioTable";
import { SidebarNav, type StudioPage } from "./components/SidebarNav";
import { EndpointsPage } from "./pages/EndpointsPage";
import { OverviewPage } from "./pages/OverviewPage";
import { RecordPage, type RecordDraft } from "./pages/RecordPage";
import { ReplayPage } from "./pages/ReplayPage";
import type {
  CoverageMatrixRow,
  MountReplayStatus,
  ReplayRun,
  Scenario,
  ScenarioGroupPage,
  ScenarioPage,
  ScenarioQueryParams,
  ScenarioSummary,
  ScenarioViewMode,
  StudioEndpoint,
  StudioMeta,
} from "./types/studio";

const INITIAL_QUERY: ScenarioQueryParams = {
  providers: [],
  protocols: [],
  category: "",
  wire_format: "",
  status_group: "",
  thinking_intent: "",
  thinking_mechanism: "",
  thinking_level: "",
  thinking_effect: "",
  vendor_only: "",
  sse_fault: "",
  suite: "",
  q: "",
  page: 1,
  page_size: 15,
};

function readPageFromPathname(pathname: string): StudioPage {
  if (pathname === "/overview" || pathname.startsWith("/overview/")) return "overview";
  if (pathname === "/record" || pathname.startsWith("/record/")) return "record";
  if (pathname === "/replay" || pathname.startsWith("/replay/")) return "replay";
  if (pathname === "/endpoints" || pathname.startsWith("/endpoints/")) return "endpoints";
  return "scenarios";
}

function pageToPathname(page: StudioPage): string {
  if (page === "overview") return "/overview";
  if (page === "record") return "/record";
  if (page === "replay") return "/replay";
  if (page === "endpoints") return "/endpoints";
  return "/scenarios";
}

export default function App() {
  const [activePage, setActivePage] = useState<StudioPage>(() =>
    typeof window !== "undefined" ? readPageFromPathname(window.location.pathname) : "scenarios"
  );
  const [meta, setMeta] = useState<StudioMeta | null>(null);
  const [query, setQuery] = useState<ScenarioQueryParams>(INITIAL_QUERY);
  const [viewMode, setViewMode] = useState<ScenarioViewMode>("grouped");
  const [searchDraft, setSearchDraft] = useState("");
  const [pageData, setPageData] = useState<ScenarioPage | null>(null);
  const [groupPageData, setGroupPageData] = useState<ScenarioGroupPage | null>(null);
  const [loading, setLoading] = useState(true);
  const [globalError, setGlobalError] = useState("");
  const [notice, setNotice] = useState("");

  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  // Inspector drawer state (shared across all 3 pages)
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerLoading, setDrawerLoading] = useState(false);
  const [drawerTab, setDrawerTab] = useState<DrawerTab>("request");
  const [activeScenario, setActiveScenario] = useState<Scenario | null>(null);
  const [activeCurl, setActiveCurl] = useState("");

  // Cross-page state
  const [recordDraft, setRecordDraft] = useState<Partial<RecordDraft> | null>(null);
  const [externalRun, setExternalRun] = useState<ReplayRun | null>(null);
  const [preselectedUpstreamId, setPreselectedUpstreamId] = useState<string>("");
  const [preselectedTargetId, setPreselectedTargetId] = useState<string>("");

  const navigate = useCallback((page: StudioPage) => {
    setActivePage(page);
    if (typeof window !== "undefined" && window.history?.pushState) {
      const target = pageToPathname(page);
      if (window.location.pathname !== target) {
        window.history.pushState({ page }, "", target);
      }
    }
  }, []);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const onPop = () => setActivePage(readPageFromPathname(window.location.pathname));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const fetchMeta = useCallback(async () => {
    try {
      const m = await studioApi.getMeta();
      setMeta(m);
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  const fetchScenarios = useCallback(async (q: ScenarioQueryParams, mode: ScenarioViewMode) => {
    setLoading(true);
    setGlobalError("");
    try {
      if (mode === "grouped") {
        const data = await studioApi.listScenarioGroups(q);
        setGroupPageData(data);
      } else {
        const data = await studioApi.listScenarios(q);
        setPageData(data);
      }
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void fetchMeta();
  }, [fetchMeta]);

  useEffect(() => {
    void fetchScenarios(query, viewMode);
  }, [query, viewMode, fetchScenarios]);

  useEffect(() => {
    if (searchDraft === query.q) return;
    const timer = window.setTimeout(() => {
      setQuery((prev) => (prev.q === searchDraft ? prev : { ...prev, q: searchDraft, page: 1 }));
    }, 200);
    return () => window.clearTimeout(timer);
  }, [searchDraft, query.q]);

  function flashNotice(msg: string) {
    setNotice(msg);
    window.setTimeout(() => setNotice((cur) => (cur === msg ? "" : cur)), 4200);
  }

  function handleFilterChange(patch: Partial<ScenarioQueryParams>) {
    setQuery((prev) => {
      const next = { ...prev, ...patch };
      if ("category" in patch && patch.category !== "s2_thinking") {
        next.thinking_intent = "";
        next.thinking_mechanism = "";
        next.thinking_level = "";
        next.thinking_effect = "";
      }
      return next;
    });
  }

  function handleToggleProvider(provider: string) {
    setQuery((prev) => {
      const exists = prev.providers.includes(provider);
      const next = exists
        ? prev.providers.filter((p) => p !== provider)
        : [...prev.providers, provider];
      return { ...prev, providers: next, page: 1 };
    });
  }

  function handleToggleProtocol(protocol: string) {
    setQuery((prev) => {
      const exists = prev.protocols.includes(protocol);
      const next = exists
        ? prev.protocols.filter((p) => p !== protocol)
        : [...prev.protocols, protocol];
      return { ...prev, protocols: next, page: 1 };
    });
  }

  function handleJumpFromCoverage(row: CoverageMatrixRow) {
    const vals = row.values;
    const next: ScenarioQueryParams = { ...INITIAL_QUERY, page: 1 };
    if (vals.protocol && vals.protocol !== "-") next.protocols = [vals.protocol];
    if (vals.provider && vals.provider !== "-") next.providers = [vals.provider];
    if (vals.category && vals.category !== "-") next.category = vals.category;
    if (vals.suite && vals.suite !== "-") next.suite = vals.suite;
    if (vals.stream === "stream") next.wire_format = "SSE";
    if (vals.stream === "sync") next.wire_format = "JSON";
    if (vals.status === "RST") next.status_group = "rst";
    else if (vals.status && vals.status !== "-" && Number(vals.status) >= 400) next.status_group = "4xx";
    else if (vals.status && vals.status !== "-" && Number(vals.status) >= 200 && Number(vals.status) < 300) {
      next.status_group = "2xx";
    }
    if (vals.effort && vals.effort !== "-") {
      if (next.category === "" || next.category === "s2_thinking") {
        next.category = "s2_thinking";
        if (vals.effort === "none") next.thinking_level = "off";
        else next.thinking_level = vals.effort;
      }
    }
    // Fall back to exact group_id search if the row maps to a single logical group.
    if (row.group_ids.length === 1) {
      next.q = row.group_ids[0];
      setSearchDraft(row.group_ids[0]);
    } else {
      setSearchDraft("");
    }
    setQuery(next);
    setViewMode("grouped");
    navigate("scenarios");
  }

  function handleResetAll() {
    setSearchDraft("");
    setQuery(INITIAL_QUERY);
  }

  async function openDrawerById(id: string, tab: DrawerTab) {
    setDrawerTab(tab);
    setDrawerOpen(true);
    setDrawerLoading(true);
    setActiveScenario(null);
    setActiveCurl("");
    try {
      const detail = await studioApi.getScenario(id);
      setActiveScenario(detail.scenario);
      setActiveCurl(detail.curl);
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
      setDrawerOpen(false);
    } finally {
      setDrawerLoading(false);
    }
  }

  function handleLoadIntoRecorder(sc: Scenario) {
    setRecordDraft({
      name: sc.name + " (副本)",
      suite: sc.suite,
      protocol: sc.protocol,
      category: sc.category || "",
      vendorOnly: sc.vendor_only || "",
      apiBaseUrl: "",
      model: sc.model || "",
      path: sc.request.path,
      query: sc.request.query || "",
      requestBody:
        sc.request.body_json !== undefined
          ? JSON.stringify(sc.request.body_json, null, 2)
          : sc.request.raw_body || "{}",
      provider: sc.provider,
      hasSSEFault: sc.has_sse_fault,
      sseFaultType: sc.sse_fault_type || "",
      hasTools: sc.has_tools,
      hasThinking: sc.has_thinking,
      hasMultimodal: sc.has_multimodal,
    });
    setDrawerOpen(false);
    navigate("record");
  }

  async function handleQuickReplay(ids: string[]) {
    if (ids.length === 0) return;
    setGlobalError("");
    setDrawerOpen(false);
    const targetEps = endpoints.filter((ep) => ep.kind === "target");
    const defTarget = targetEps.find((ep) => ep.is_default) ?? targetEps[0];
    if (!defTarget) {
      setSelectedIds(ids);
      navigate("replay");
      flashNotice("请先选择或配置被测网关端点地址");
      return;
    }
    navigate("replay");
    try {
      const run = await studioApi.executeReplayRun({
        suite: "selected",
        scenario_ids: ids,
        target_endpoint_id: defTarget.id,
        use_mock_server: true,
        interval_ms: 0,
      });
      setExternalRun(run);
      flashNotice(`回放完成: ${run.passed}/${run.total} 通过 (${run.duration_ms.toFixed(0)}ms)`);
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleDeleteScenario(item: ScenarioSummary) {
    try {
      await studioApi.deleteScenario(item.id);
      setSelectedIds((prev) => prev.filter((id) => id !== item.id));
      await Promise.all([fetchMeta(), fetchScenarios(query, viewMode)]);
      flashNotice(`已删除场景 #${item.seq_no} ${item.name}`);
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleSaveScenarioEdit(id: string, patch: Record<string, unknown>) {
    const updated = await studioApi.updateScenario(id, patch);
    setActiveScenario(updated.scenario);
    setActiveCurl(updated.curl);
    await Promise.all([fetchMeta(), fetchScenarios(query, viewMode)]);
    flashNotice(`已更新场景 #${updated.scenario.seq_no}`);
  }

  async function handleCreateSuite(name: string, description: string) {
    const res = await studioApi.upsertSuite({
      name,
      description,
      assign_scenario_ids: selectedIds.length > 0 ? selectedIds : undefined,
    });
    await Promise.all([fetchMeta(), fetchScenarios(query, viewMode)]);
    flashNotice(
      `已创建测试集 ${res.suite.id}${res.assigned > 0 ? `，并归入 ${res.assigned} 条选中场景` : ""}`
    );
  }

  async function handleUnmountReplay() {
    const st = await studioApi.unmountReplay();
    setMeta((prev) => (prev ? { ...prev, mount_status: st } : prev));
    flashNotice("已卸载 Mock 服务端激活套件");
  }

  function handleMountChanged(status: MountReplayStatus) {
    setMeta((prev) => (prev ? { ...prev, mount_status: status } : prev));
    flashNotice(status.loaded ? `已挂载 ${status.active_cassette} 到 Mock 服务` : "已卸载 Mock 套件");
  }

  const mountStatus: MountReplayStatus = meta?.mount_status ?? { loaded: false };
  const suites = meta?.facets.suites ?? [];
  const endpoints: StudioEndpoint[] = meta?.endpoints ?? [];
  const sseFaultTypes = meta?.facets.sse_fault_types ?? [];
  const sseFaultLabels: Record<string, string> = {};
  for (const ft of sseFaultTypes) {
    sseFaultLabels[ft.key] = ft.label;
  }
  const fallbackOrigin =
    typeof window !== "undefined" &&
    window.location?.origin?.startsWith("http") &&
    !window.location.origin.includes(":5173")
      ? window.location.origin
      : "http://127.0.0.1:18081";
  const effectiveBaseUrl = meta?.self_base_url || fallbackOrigin;

  return (
    <div className="app-shell">
      <SidebarNav
        activePage={activePage}
        onNavigate={navigate}
        storageBackend={meta?.storage_backend ?? "file"}
        openapiUrl={meta?.openapi_url ?? "/api/v1/openapi.json"}
        mountStatus={mountStatus}
        facets={meta?.facets ?? null}
        endpointCount={endpoints.length}
        selectedProviders={query.providers}
        selectedProtocols={query.protocols}
        selectedSuite={query.suite}
        onToggleProvider={handleToggleProvider}
        onClearProviders={() => handleFilterChange({ providers: [], page: 1 })}
        onToggleProtocol={handleToggleProtocol}
        onClearProtocols={() => handleFilterChange({ protocols: [], page: 1 })}
        onSelectSuite={(suite) => handleFilterChange({ suite, page: 1 })}
        onCreateSuite={handleCreateSuite}
        onUnmountReplay={handleUnmountReplay}
      />

      <main className="main-content">
        {globalError && (
          <div className="banner-result err" role="alert">
            {globalError}
          </div>
        )}
        {notice && (
          <div className="banner-result ok" role="status">
            {notice}
          </div>
        )}

        {activePage === "overview" && (
          <OverviewPage
            onJumpToRow={handleJumpFromCoverage}
            onInspectScenarioById={(id) => void openDrawerById(id, "response")}
          />
        )}

        {activePage === "scenarios" && (
          <>
            <header className="page-header">
              <h2 className="page-title">场景管理</h2>
              <div className="page-header-actions">
                <div className="view-mode-switch" role="group" aria-label="场景视图模式">
                  <button
                    type="button"
                    className={`view-mode-btn ${viewMode === "grouped" ? "active" : ""}`}
                    aria-pressed={viewMode === "grouped"}
                    onClick={() => {
                      if (viewMode !== "grouped") {
                        setViewMode("grouped");
                        setQuery((prev) => ({ ...prev, page: 1 }));
                      }
                    }}
                  >
                    <Layers size={13} strokeWidth={1.7} />
                    分组
                  </button>
                  <button
                    type="button"
                    className={`view-mode-btn ${viewMode === "flat" ? "active" : ""}`}
                    aria-pressed={viewMode === "flat"}
                    onClick={() => {
                      if (viewMode !== "flat") {
                        setViewMode("flat");
                        setQuery((prev) => ({ ...prev, page: 1 }));
                      }
                    }}
                  >
                    <List size={13} strokeWidth={1.7} />
                    平铺
                  </button>
                </div>
                {selectedIds.length > 0 && (
                  <button type="button" className="btn" onClick={() => navigate("replay")}>
                    <Play size={13} strokeWidth={1.6} />
                    回放已选 ({selectedIds.length})
                  </button>
                )}
                <button type="button" className="btn btn-primary" onClick={() => navigate("record")}>
                  <Plus size={14} strokeWidth={1.7} />
                  录制新请求
                </button>
              </div>
            </header>

            <section className="panel-card catalog-card" aria-label="场景列表与筛选">
              <FilterToolbar
                query={query}
                viewMode={viewMode}
                searchDraft={searchDraft}
                facets={meta?.facets ?? null}
                onSearchDraftChange={setSearchDraft}
                onSearchSubmit={() => handleFilterChange({ q: searchDraft, page: 1 })}
                onFilterChange={handleFilterChange}
                onRemoveProvider={handleToggleProvider}
                onRemoveProtocol={handleToggleProtocol}
                onResetAll={handleResetAll}
              />

              <ScenarioTable
                viewMode={viewMode}
                pageData={pageData}
                groupPageData={groupPageData}
                loading={loading}
                selectedIds={selectedIds}
                sseFaultLabels={sseFaultLabels}
                onToggleSelect={(id) =>
                  setSelectedIds((prev) =>
                    prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id]
                  )
                }
                onToggleSelectAllVisible={(ids) =>
                  setSelectedIds((prev) => {
                    const allIn = ids.every((id) => prev.includes(id));
                    if (allIn) return prev.filter((id) => !ids.includes(id));
                    return Array.from(new Set([...prev, ...ids]));
                  })
                }
                onOpenRequest={(item) => void openDrawerById(item.id, "request")}
                onOpenResponse={(item) => void openDrawerById(item.id, "response")}
                onOpenEdit={(item) => void openDrawerById(item.id, "edit")}
                onQuickReplay={(item) => void handleQuickReplay([item.id])}
                onQuickReplayGroup={(ids) => void handleQuickReplay(ids)}
                onDelete={(item) => void handleDeleteScenario(item)}
                onPageChange={(page) => handleFilterChange({ page })}
                onPageSizeChange={(page_size) => handleFilterChange({ page_size, page: 1 })}
              />
            </section>
          </>
        )}

        {activePage === "record" && (
          <RecordPage
            suites={suites}
            sseFaultTypes={sseFaultTypes}
            endpoints={endpoints}
            initialUpstreamEndpointId={preselectedUpstreamId}
            externalDraft={recordDraft}
            onRecorded={() => {
              void fetchMeta();
              void fetchScenarios(query, viewMode);
              flashNotice("已保存新录制场景");
            }}
            onInspectScenario={(sc, curl) => {
              setActiveScenario(sc);
              setActiveCurl(curl);
              setDrawerTab("edit");
              setDrawerOpen(true);
            }}
            onReplayScenario={(sc) => void handleQuickReplay([sc.id])}
            onManageEndpoints={() => navigate("endpoints")}
          />
        )}

        {activePage === "replay" && (
          <ReplayPage
            mockServerBaseUrl={effectiveBaseUrl}
            suites={suites}
            totalScenarios={meta?.facets.total_scenarios ?? 0}
            endpoints={endpoints}
            initialTargetEndpointId={preselectedTargetId}
            selectedScenarioIds={selectedIds}
            mountStatus={mountStatus}
            externalRun={externalRun}
            onRunCompleted={(run) => {
              flashNotice(`回放测试完成: ${run.passed}/${run.total} 通过`);
            }}
            onMountChanged={handleMountChanged}
            onInspectScenarioById={(id) => void openDrawerById(id, "response")}
            onManageEndpoints={() => navigate("endpoints")}
          />
        )}

        {activePage === "endpoints" && (
          <EndpointsPage
            endpoints={endpoints}
            onEndpointsChanged={fetchMeta}
            onRecordWithUpstream={(upstreamId) => {
              setPreselectedUpstreamId(upstreamId);
              navigate("record");
            }}
            onRunReplayWithTarget={(targetId) => {
              setPreselectedTargetId(targetId);
              navigate("replay");
            }}
            onNotice={flashNotice}
          />
        )}
      </main>

      <PayloadDrawer
        open={drawerOpen}
        loading={drawerLoading}
        tab={drawerTab}
        scenario={activeScenario}
        curl={activeCurl}
        suites={suites}
        sseFaultTypes={sseFaultTypes}
        onClose={() => setDrawerOpen(false)}
        onTabChange={setDrawerTab}
        onLoadIntoRecorder={handleLoadIntoRecorder}
        onQuickReplay={(sc) => void handleQuickReplay([sc.id])}
        onSaveEdit={handleSaveScenarioEdit}
      />
    </div>
  );
}
