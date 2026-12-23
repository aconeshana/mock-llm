import { useCallback, useEffect, useState } from "react";
import {
  CheckCircle2,
  Clock,
  Eye,
  EyeOff,
  History,
  KeyRound,
  Play,
  Plus,
  Server,
  Settings2,
  XCircle,
} from "lucide-react";
import { studioApi } from "../api/client";
import { ModernCheckbox } from "../components/ui/Checkbox";
import { ModernSelect, type SelectOption } from "../components/ui/Select";
import { formatSuiteLabel } from "../utils/labels";
import type {
  MountReplayStatus,
  ReplayRun,
  StudioEndpoint,
  TestSuite,
} from "../types/studio";

const PROTOCOL_OPTIONS: SelectOption[] = [
  { value: "", label: "全部协议" },
  { value: "chat", label: "chat" },
  { value: "responses", label: "Responses" },
  { value: "message", label: "message" },
  { value: "gemini", label: "gemini" },
];

type ResultFilter = "all" | "passed" | "failed";

interface ReplayPageProps {
  mockServerBaseUrl: string;
  suites: TestSuite[];
  totalScenarios: number;
  endpoints: StudioEndpoint[];
  initialTargetEndpointId?: string;
  selectedScenarioIds: string[];
  mountStatus: MountReplayStatus;
  externalRun: ReplayRun | null;
  onRunCompleted: (run: ReplayRun) => void;
  onMountChanged: (status: MountReplayStatus) => void;
  onInspectScenarioById: (scenarioId: string) => void;
  onManageEndpoints: () => void;
}

export function ReplayPage({
  mockServerBaseUrl,
  suites,
  totalScenarios,
  endpoints,
  initialTargetEndpointId,
  selectedScenarioIds,
  mountStatus,
  externalRun,
  onRunCompleted,
  onMountChanged,
  onInspectScenarioById,
  onManageEndpoints,
}: ReplayPageProps) {
  const targetEndpoints = endpoints.filter((ep) => ep.kind === "target");
  const defaultTargetEp = targetEndpoints.find((ep) => ep.is_default) ?? targetEndpoints[0];

  const [targetEndpointId, setTargetEndpointId] = useState(
    initialTargetEndpointId || defaultTargetEp?.id || "__custom__"
  );
  const [targetTouched, setTargetTouched] = useState(false);
  const [useMockServer, setUseMockServer] = useState(true);
  const [suite, setSuite] = useState(selectedScenarioIds.length > 0 ? "__selected__" : "all");
  const [mountSuite, setMountSuite] = useState("all");
  const [apiBaseUrl, setApiBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [showKey, setShowKey] = useState(false);
  const [model, setModel] = useState("");
  const [protocol, setProtocol] = useState("");
  const [intervalMs, setIntervalMs] = useState("0");
  const [limit, setLimit] = useState("0");

  const [running, setRunning] = useState(false);
  const [mounting, setMounting] = useState(false);
  const [error, setError] = useState("");
  const [activeRun, setActiveRun] = useState<ReplayRun | null>(externalRun);
  const [historyRuns, setHistoryRuns] = useState<ReplayRun[]>([]);
  const [resultFilter, setResultFilter] = useState<ResultFilter>("all");

  useEffect(() => {
    if (initialTargetEndpointId && targetEndpoints.some((ep) => ep.id === initialTargetEndpointId)) {
      setTargetEndpointId(initialTargetEndpointId);
      setTargetTouched(true);
    }
  }, [initialTargetEndpointId, targetEndpoints]);

  useEffect(() => {
    if (targetEndpoints.length > 0 && targetEndpointId !== "__custom__") {
      if (!targetEndpoints.some((ep) => ep.id === targetEndpointId)) {
        setTargetEndpointId(defaultTargetEp?.id ?? "__custom__");
      }
    } else if (targetEndpoints.length > 0 && targetEndpointId === "__custom__" && !targetTouched) {
      setTargetEndpointId(defaultTargetEp?.id ?? "__custom__");
    } else if (targetEndpoints.length === 0 && targetEndpointId !== "__custom__") {
      setTargetEndpointId("__custom__");
    }
  }, [targetEndpoints, targetEndpointId, defaultTargetEp, targetTouched]);

  useEffect(() => {
    if (selectedScenarioIds.length > 0) {
      setSuite("__selected__");
    }
  }, [selectedScenarioIds]);

  useEffect(() => {
    if (externalRun) {
      setActiveRun(externalRun);
      setResultFilter("all");
      setHistoryRuns((prev) => {
        const without = prev.filter((r) => r.id !== externalRun.id);
        return [externalRun, ...without].slice(0, 12);
      });
    }
  }, [externalRun]);

  useEffect(() => {
    if (suites.length > 0) {
      if (suite !== "__selected__" && suite !== "all" && !suites.some((s) => s.id === suite)) {
        setSuite("all");
      }
      if (mountSuite !== "all" && !suites.some((s) => s.id === mountSuite)) {
        setMountSuite("all");
      }
    }
  }, [suites, suite, mountSuite]);

  const loadHistory = useCallback(async () => {
    try {
      const res = await studioApi.listReplayRuns(12);
      const items = res.items ?? [];
      setHistoryRuns(items);
      setActiveRun((cur) => cur ?? (items.length > 0 ? items[0] : null));
    } catch {
      // non-fatal
    }
  }, []);

  useEffect(() => {
    void loadHistory();
  }, [loadHistory]);

  const selectedTargetEp = targetEndpoints.find((ep) => ep.id === targetEndpointId) ?? null;

  async function handleRunReplay(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    const useCustomTarget = targetEndpointId === "__custom__" || !selectedTargetEp;
    if (useCustomTarget && !apiBaseUrl.trim()) {
      setError("请先配置或输入被测试端点地址");
      return;
    }
    setRunning(true);
    try {
      const useSelected = suite === "__selected__" && selectedScenarioIds.length > 0;
      const run = await studioApi.executeReplayRun({
        suite: useSelected ? "selected" : suite,
        scenario_ids: useSelected ? selectedScenarioIds : undefined,
        target_endpoint_id: useCustomTarget ? undefined : selectedTargetEp.id,
        use_mock_server: useMockServer,
        api_base_url: useCustomTarget ? apiBaseUrl.trim() || undefined : undefined,
        api_key: useCustomTarget ? apiKey.trim() || undefined : undefined,
        model: model.trim() || undefined,
        protocol: protocol || undefined,
        interval_ms: Math.max(0, Number(intervalMs) || 0),
        limit: Math.max(0, Number(limit) || 0),
      });
      setActiveRun(run);
      setResultFilter("all");
      setHistoryRuns((prev) => [run, ...prev.filter((r) => r.id !== run.id)].slice(0, 12));
      onRunCompleted(run);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setRunning(false);
    }
  }

  async function handleMountToggle() {
    setError("");
    setMounting(true);
    try {
      if (mountStatus.loaded) {
        const st = await studioApi.unmountReplay();
        onMountChanged(st);
      } else {
        const st = await studioApi.mountReplay({
          suite: mountSuite,
        });
        onMountChanged(st);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setMounting(false);
    }
  }

  const targetSelectOptions: SelectOption[] = [
    ...targetEndpoints.map((ep) => ({
      value: ep.id,
      label: ep.name,
      hint: ep.base_url,
    })),
    { value: "__custom__", label: "自定义临时地址" },
  ];

  const suiteSelectOptions: SelectOption[] = [
    ...(selectedScenarioIds.length > 0
      ? [{ value: "__selected__", label: "已勾选场景", count: selectedScenarioIds.length }]
      : []),
    { value: "all", label: "全部场景", count: totalScenarios },
    ...suites.map((st) => ({
      value: st.id,
      label: formatSuiteLabel(st.id),
      count: st.scenario_count,
    })),
  ];

  const mountSuiteOptions: SelectOption[] = [
    { value: "all", label: "全部场景", count: totalScenarios },
    ...suites.map((st) => ({
      value: st.id,
      label: formatSuiteLabel(st.id),
      count: st.scenario_count,
    })),
  ];

  const passPct = activeRun && activeRun.total > 0 ? (activeRun.passed / activeRun.total) * 100 : 0;
  const filteredItems = (activeRun?.items ?? []).filter((item) => {
    if (resultFilter === "passed") return item.passed;
    if (resultFilter === "failed") return !item.passed;
    return true;
  });

  return (
    <>
      <header className="page-header">
        <h2 className="page-title">回放测试</h2>
      </header>

      {/* Top Mock Server Mount Control Banner */}
      <section className="panel-card mount-banner" aria-label="Mock 服务端挂载状态">
        <div className="mount-banner-info">
          <span className={`status-dot ${mountStatus.loaded ? "" : "muted"}`} />
          <span style={{ fontWeight: 600, fontSize: 13 }}>Mock 服务挂载</span>
          {mountStatus.loaded ? (
            <>
              <span className="pill pill-ok mono">{mountStatus.active_cassette}</span>
              {mountStatus.interactions ? (
                <span className="pill tabular">{mountStatus.interactions} 条</span>
              ) : null}
            </>
          ) : (
            <span className="pill">未挂载</span>
          )}
          <span className="pill mono">{mountStatus.mock_base_url || mockServerBaseUrl}</span>
        </div>
        <div className="mount-banner-controls">
          {!mountStatus.loaded && mountSuiteOptions.length > 0 && (
            <div style={{ width: 200 }}>
              <ModernSelect
                ariaLabel="选择待挂载测试集"
                size="sm"
                value={mountSuite}
                options={mountSuiteOptions}
                onValueChange={setMountSuite}
              />
            </div>
          )}
          <button
            type="button"
            className={`btn btn-xs ${mountStatus.loaded ? "" : "btn-primary"}`}
            disabled={mounting}
            onClick={() => void handleMountToggle()}
          >
            <Server size={13} strokeWidth={1.6} />
            {mountStatus.loaded ? "卸载 Mock 套件" : "挂载到 Mock 服务"}
          </button>
        </div>
      </section>

      <div className="replay-page-grid">
        {/* Left Column: Config + Run History */}
        <div className="form-stack" style={{ gap: 16 }}>
          <section aria-label="回放参数配置" className="panel-card workbench-card">
            <div className="workbench-header">
              <h3 className="workbench-title">
                <Play size={15} strokeWidth={1.6} />
                批量回放配置
              </h3>
              <button type="button" className="facet-clear-btn" onClick={onManageEndpoints}>
                <Settings2 size={12} strokeWidth={1.6} />
                管理端点
              </button>
            </div>

            <form onSubmit={(e) => void handleRunReplay(e)} className="form-stack">
              <div className="form-field">
                <span className="form-label">被测试端点</span>
                {targetEndpoints.length > 0 ? (
                  <ModernSelect
                    ariaLabel="选择被测试端点"
                    value={targetEndpointId}
                    options={targetSelectOptions}
                    onValueChange={(v) => {
                      setTargetEndpointId(v);
                      setTargetTouched(true);
                    }}
                  />
                ) : (
                  <button
                    type="button"
                    className="btn btn-dashed"
                    style={{ width: "100%" }}
                    onClick={onManageEndpoints}
                  >
                    <Plus size={13} strokeWidth={1.7} />
                    前往添加被测网关端点
                  </button>
                )}
                {selectedTargetEp && (
                  <div className="endpoint-inline-meta">
                    <code className="mono">{selectedTargetEp.base_url}</code>
                    {selectedTargetEp.has_api_key && (
                      <span className="pill mono">
                        <KeyRound size={10} strokeWidth={1.7} />
                        {selectedTargetEp.api_key_masked}
                      </span>
                    )}
                    {selectedTargetEp.path_mode === "standard_v1" && (
                      <span className="pill pill-category">标准 /v1</span>
                    )}
                  </div>
                )}
              </div>

              {(targetEndpointId === "__custom__" || targetEndpoints.length === 0) && (
                <>
                  <label className="form-field">
                    <span className="form-label mono">API_BASE_URL</span>
                    <input
                      type="text"
                      aria-label="回放 API_BASE_URL"
                      className="text-input mono"
                      placeholder="http://127.0.0.1:8080"
                      value={apiBaseUrl}
                      onChange={(e) => {
                        setApiBaseUrl(e.target.value);
                        setTargetTouched(true);
                      }}
                    />
                  </label>

                  <label className="form-field">
                    <span className="form-label mono">API_KEY</span>
                    <div className="password-wrap">
                      <input
                        type={showKey ? "text" : "password"}
                        aria-label="回放 API_KEY"
                        className="text-input mono"
                        placeholder="sk-..."
                        value={apiKey}
                        onChange={(e) => setApiKey(e.target.value)}
                      />
                      <button
                        type="button"
                        className="password-toggle"
                        onClick={() => setShowKey((v) => !v)}
                        aria-label={showKey ? "隐藏回放 API_KEY" : "显示回放 API_KEY"}
                      >
                        {showKey ? <EyeOff size={14} strokeWidth={1.5} /> : <Eye size={14} strokeWidth={1.5} />}
                      </button>
                    </div>
                  </label>
                </>
              )}

              <div className="form-field">
                <div className="trait-checkbox-inline" onClick={() => setUseMockServer((v) => !v)}>
                  <span onClick={(e) => e.stopPropagation()}>
                    <ModernCheckbox
                      ariaLabel="使用 Mock 服务协同回放"
                      checked={useMockServer}
                      onCheckedChange={setUseMockServer}
                    />
                  </span>
                  <span>使用 Mock 服务协同回放</span>
                  <code className="pill mono" style={{ marginLeft: "auto" }}>
                    {mockServerBaseUrl}
                  </code>
                </div>
              </div>

              <div className="form-field">
                <span className="form-label">测试集</span>
                <ModernSelect
                  ariaLabel="回放测试集"
                  value={suite}
                  options={suiteSelectOptions}
                  onValueChange={setSuite}
                />
              </div>

              <div className="form-row-2">
                <label className="form-field">
                  <span className="form-label">Model 覆盖</span>
                  <input
                    type="text"
                    aria-label="回放 Model"
                    className="text-input mono"
                    placeholder={selectedTargetEp?.default_model || "默认原模型"}
                    value={model}
                    onChange={(e) => setModel(e.target.value)}
                  />
                </label>

                <div className="form-field">
                  <span className="form-label">协议</span>
                  <ModernSelect
                    ariaLabel="回放协议"
                    value={protocol}
                    options={PROTOCOL_OPTIONS}
                    onValueChange={setProtocol}
                  />
                </div>
              </div>

              <div className="form-row-2">
                <label className="form-field">
                  <span className="form-label">请求间隔 (ms)</span>
                  <input
                    type="number"
                    aria-label="回放间隔"
                    className="text-input tabular"
                    min={0}
                    step={10}
                    value={intervalMs}
                    onChange={(e) => setIntervalMs(e.target.value)}
                  />
                </label>

                <label className="form-field">
                  <span className="form-label">最大条数</span>
                  <input
                    type="number"
                    aria-label="单次最大条数"
                    className="text-input tabular"
                    min={0}
                    placeholder="0 = 全量"
                    value={limit}
                    onChange={(e) => setLimit(e.target.value)}
                  />
                </label>
              </div>

              {error && <div className="banner-result err">{error}</div>}

              <button
                type="submit"
                className="btn btn-primary"
                disabled={running || ((targetEndpointId === "__custom__" || !selectedTargetEp) && !apiBaseUrl.trim())}
              >
                <Play size={14} strokeWidth={1.6} />
                {running ? "回放执行中..." : "开始回放测试"}
              </button>
            </form>
          </section>

          {/* Historical Replay Runs */}
          <section aria-label="最近回放记录" className="panel-card workbench-card">
            <div className="workbench-header">
              <h3 className="workbench-title">
                <History size={15} strokeWidth={1.6} />
                最近回放记录 ({historyRuns.length})
              </h3>
            </div>
            {historyRuns.length === 0 ? (
              <div className="form-hint">暂无历史回放记录</div>
            ) : (
              <div className="history-list">
                {historyRuns.map((run) => (
                  <button
                    key={run.id}
                    type="button"
                    className={`history-item ${activeRun?.id === run.id ? "active" : ""}`}
                    onClick={() => {
                      setActiveRun(run);
                      setResultFilter("all");
                    }}
                  >
                    <div style={{ minWidth: 0 }}>
                      <div
                        style={{
                          fontWeight: 500,
                          fontSize: 12,
                          overflow: "hidden",
                          textOverflow: "ellipsis",
                          whiteSpace: "nowrap",
                        }}
                      >
                        {run.suite === "all" ? "全部场景" : formatSuiteLabel(run.suite || "selected")}
                        {run.target_endpoint_name ? ` · ${run.target_endpoint_name}` : ""}
                      </div>
                      <div className="form-hint mono" style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                        <Clock size={10} />
                        {run.duration_ms.toFixed(0)}ms
                      </div>
                    </div>
                    <span className={`pill ${run.failed === 0 ? "pill-ok" : "pill-fault"} tabular`}>
                      {run.passed}/{run.total}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </section>
        </div>

        {/* Right Column: Rich Execution Report */}
        <section aria-label="回放测试报告" className="panel-card workbench-card">
          <div className="workbench-header">
            <h3 className="workbench-title">
              回放执行报告
              {activeRun && (
                <span className="pill mono" style={{ fontWeight: 400 }}>
                  {activeRun.suite === "all" ? "全部场景" : formatSuiteLabel(activeRun.suite)}
                </span>
              )}
            </h3>
            {activeRun && (
              <div className="seg-tabs" role="tablist" aria-label="按结果筛选">
                <button
                  type="button"
                  role="tab"
                  aria-selected={resultFilter === "all"}
                  className={`seg-tab ${resultFilter === "all" ? "active" : ""}`}
                  onClick={() => setResultFilter("all")}
                >
                  全部 ({activeRun.total})
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={resultFilter === "passed"}
                  className={`seg-tab ${resultFilter === "passed" ? "active" : ""}`}
                  onClick={() => setResultFilter("passed")}
                >
                  通过 ({activeRun.passed})
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={resultFilter === "failed"}
                  className={`seg-tab ${resultFilter === "failed" ? "active" : ""}`}
                  onClick={() => setResultFilter("failed")}
                >
                  失败 ({activeRun.failed})
                </button>
              </div>
            )}
          </div>

          {!activeRun ? (
            <div className="empty-state" style={{ padding: "56px 20px" }}>
              <div style={{ color: "var(--text-secondary)", fontWeight: 500 }}>暂无回放报告</div>
            </div>
          ) : (
            <div className="form-stack">
              {/* 4 KPI Stat Cards */}
              <div className="kpi-grid">
                <div className="kpi-card">
                  <span className="kpi-label">执行用例</span>
                  <span className="kpi-value">{activeRun.total}</span>
                </div>
                <div className="kpi-card">
                  <span className="kpi-label">通过率</span>
                  <span className={`kpi-value ${activeRun.failed === 0 ? "ok" : ""}`}>
                    {passPct.toFixed(0)}%
                  </span>
                </div>
                <div className="kpi-card">
                  <span className="kpi-label">失败数</span>
                  <span className={`kpi-value ${activeRun.failed > 0 ? "err" : "ok"}`}>
                    {activeRun.failed}
                  </span>
                </div>
                <div className="kpi-card">
                  <span className="kpi-label">总耗时</span>
                  <span className="kpi-value">{activeRun.duration_ms.toFixed(0)} ms</span>
                </div>
              </div>

              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  gap: 8,
                  flexWrap: "wrap",
                  fontSize: 12,
                  color: "var(--text-secondary)",
                }}
              >
                <strong className="tabular">
                  回放完成 · 通过 {activeRun.passed} / {activeRun.total}
                  {activeRun.failed > 0 ? ` · 失败 ${activeRun.failed}` : ""}
                </strong>
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  <span className="pill mono">
                    被测: {activeRun.target_endpoint_name || activeRun.target_base_url}
                  </span>
                  {activeRun.use_mock_server && (
                    <span className="pill pill-sse mono">
                      Mock 协同: {activeRun.mock_base_url || mockServerBaseUrl}
                    </span>
                  )}
                </div>
              </div>

              <div className="run-telemetry-bar" aria-hidden="true">
                <div className="run-telemetry-pass" style={{ width: `${passPct}%` }} />
                <div className="run-telemetry-fail" style={{ width: `${100 - passPct}%` }} />
              </div>

              {/* Detailed Assertion Table */}
              <div className="table-wrap" style={{ maxHeight: 540, overflowY: "auto" }}>
                <table className="scenario-table">
                  <thead>
                    <tr>
                      <th style={{ width: 52 }}>ID</th>
                      <th>场景</th>
                      <th>期望</th>
                      <th>实际</th>
                      <th>耗时</th>
                      <th style={{ width: 68 }}>结果</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredItems.length === 0 ? (
                      <tr>
                        <td colSpan={6} className="empty-state">
                          当前筛选分类下无条目
                        </td>
                      </tr>
                    ) : (
                      filteredItems.map((item, idx) => (
                        <tr
                          key={`${item.scenario_id}-${idx}`}
                          className="clickable"
                          title="查看场景详情"
                          onClick={() => onInspectScenarioById(item.scenario_id)}
                        >
                          <td className="cell-id">#{item.seq_no}</td>
                          <td>
                            <div style={{ fontWeight: 500, fontSize: 12 }}>{item.name}</div>
                            <div className="form-hint mono">
                              {item.method} {item.endpoint} · {item.protocol}
                            </div>
                            {item.error && (
                              <div style={{ fontSize: 11, color: "var(--err-text)", marginTop: 2 }}>
                                {item.error}
                              </div>
                            )}
                          </td>
                          <td>
                            <span className="pill tabular">
                              {item.expected_status || "RST"} {item.expected_format}
                            </span>
                          </td>
                          <td>
                            <span className={`pill ${item.passed ? "pill-ok" : "pill-fault"} tabular`}>
                              {item.actual_status || "RST"} {item.actual_format}
                              {item.actual_frames ? ` · ${item.actual_frames}帧` : ""}
                            </span>
                          </td>
                          <td className="mono tabular" style={{ fontSize: 12, color: "var(--text-muted)" }}>
                            {item.duration_ms.toFixed(0)}ms
                          </td>
                          <td style={{ whiteSpace: "nowrap" }}>
                            {item.passed ? (
                              <span
                                style={{
                                  display: "inline-flex",
                                  alignItems: "center",
                                  gap: 4,
                                  color: "var(--ok-text)",
                                  fontWeight: 500,
                                  fontSize: 12,
                                  whiteSpace: "nowrap",
                                }}
                              >
                                <CheckCircle2 size={14} strokeWidth={1.8} />
                                通过
                              </span>
                            ) : (
                              <span
                                style={{
                                  display: "inline-flex",
                                  alignItems: "center",
                                  gap: 4,
                                  color: "var(--err-text)",
                                  fontWeight: 500,
                                  fontSize: 12,
                                  whiteSpace: "nowrap",
                                }}
                              >
                                <XCircle size={14} strokeWidth={1.8} />
                                失败
                              </span>
                            )}
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </section>
      </div>
    </>
  );
}
