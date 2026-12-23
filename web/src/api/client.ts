import type {
  CoverageMatrixResponse,
  EndpointKind,
  MountReplayStatus,
  ParseCurlResponse,
  RecordExecutePayload,
  ReplayRun,
  ReplayRunPayload,
  ScenarioDetailResponse,
  ScenarioGroupPage,
  ScenarioPage,
  ScenarioQueryParams,
  StudioEndpoint,
  StudioMeta,
  TestSuite,
  UpsertEndpointPayload,
} from "../types/studio";

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(url, {
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...(init?.headers ?? {}),
    },
  });
  const text = await resp.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      throw new Error(`HTTP ${resp.status}: ${text.slice(0, 200)}`);
    }
  }
  if (!resp.ok) {
    const errMsg =
      parsed && typeof parsed === "object" && "error" in parsed
        ? String((parsed as { error: unknown }).error)
        : `HTTP ${resp.status}`;
    throw new Error(errMsg);
  }
  return parsed as T;
}

function buildScenarioQueryString(params: ScenarioQueryParams): string {
  const qs = new URLSearchParams();
  if (params.providers.length > 0) qs.set("provider", params.providers.join(","));
  if (params.protocols.length > 0) qs.set("protocol", params.protocols.join(","));
  if (params.category) qs.set("category", params.category);
  if (params.wire_format) qs.set("wire_format", params.wire_format);
  if (params.status_group) qs.set("status_group", params.status_group);
  if (params.thinking_intent) qs.set("thinking_intent", params.thinking_intent);
  if (params.thinking_mechanism) qs.set("thinking_mechanism", params.thinking_mechanism);
  if (params.thinking_level) qs.set("thinking_level", params.thinking_level);
  if (params.thinking_effect) qs.set("thinking_effect", params.thinking_effect);
  if (params.vendor_only) qs.set("vendor_only", params.vendor_only);
  if (params.sse_fault) qs.set("sse_fault", params.sse_fault);
  if (params.suite) qs.set("suite", params.suite);
  if (params.group_key) qs.set("group_key", params.group_key);
  if (params.q.trim()) qs.set("q", params.q.trim());
  qs.set("page", String(params.page));
  qs.set("page_size", String(params.page_size));
  return qs.toString();
}

export const studioApi = {
  getMeta(): Promise<StudioMeta> {
    return requestJSON<StudioMeta>("/api/v1/meta");
  },

  listScenarios(params: ScenarioQueryParams): Promise<ScenarioPage> {
    return requestJSON<ScenarioPage>(`/api/v1/scenarios?${buildScenarioQueryString(params)}`);
  },

  listScenarioGroups(params: ScenarioQueryParams): Promise<ScenarioGroupPage> {
    return requestJSON<ScenarioGroupPage>(`/api/v1/scenario-groups?${buildScenarioQueryString(params)}`);
  },

  getCoverageMatrix(params: {
    dims?: string[];
    page?: number;
    page_size?: number;
    provider?: string[];
    protocol?: string[];
    category?: string;
    q?: string;
  }): Promise<CoverageMatrixResponse> {
    const qs = new URLSearchParams();
    if (params.dims && params.dims.length > 0) qs.set("dims", params.dims.join(","));
    if (params.provider && params.provider.length > 0) qs.set("provider", params.provider.join(","));
    if (params.protocol && params.protocol.length > 0) qs.set("protocol", params.protocol.join(","));
    if (params.category) qs.set("category", params.category);
    if (params.q && params.q.trim()) qs.set("q", params.q.trim());
    qs.set("page", String(params.page ?? 1));
    qs.set("page_size", String(params.page_size ?? 30));
    return requestJSON<CoverageMatrixResponse>(`/api/v1/coverage-matrix?${qs.toString()}`);
  },

  getScenario(id: string): Promise<ScenarioDetailResponse> {
    return requestJSON<ScenarioDetailResponse>(`/api/v1/scenarios/${encodeURIComponent(id)}`);
  },

  updateScenario(id: string, patch: Record<string, unknown>): Promise<ScenarioDetailResponse> {
    return requestJSON<ScenarioDetailResponse>(`/api/v1/scenarios/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(patch),
    });
  },

  deleteScenario(id: string): Promise<{ ok: boolean; deleted: string }> {
    return requestJSON(`/api/v1/scenarios/${encodeURIComponent(id)}`, {
      method: "DELETE",
    });
  },

  upsertSuite(payload: {
    id?: string;
    name: string;
    description?: string;
    provider?: string;
    assign_scenario_ids?: string[];
  }): Promise<{ suite: TestSuite; assigned: number }> {
    return requestJSON("/api/v1/suites", {
      method: "POST",
      body: JSON.stringify(payload),
    });
  },

  importLegacy(): Promise<{ total_imported: number; suites_created: number; duration_ms: number }> {
    return requestJSON("/api/v1/import/legacy", { method: "POST" });
  },

  parseCurl(curl: string): Promise<ParseCurlResponse> {
    return requestJSON<ParseCurlResponse>("/api/v1/record/parse-curl", {
      method: "POST",
      body: JSON.stringify({ curl }),
    });
  },

  executeRecord(payload: RecordExecutePayload): Promise<ScenarioDetailResponse> {
    return requestJSON<ScenarioDetailResponse>("/api/v1/record/execute", {
      method: "POST",
      body: JSON.stringify(payload),
    });
  },

  executeReplayRun(payload: ReplayRunPayload): Promise<ReplayRun> {
    return requestJSON<ReplayRun>("/api/v1/replay/runs", {
      method: "POST",
      body: JSON.stringify(payload),
    });
  },

  listReplayRuns(limit = 10): Promise<{ items: ReplayRun[]; total: number }> {
    return requestJSON(`/api/v1/replay/runs?limit=${limit}`);
  },

  mountReplay(payload: { suite?: string; scenario_id?: string }): Promise<MountReplayStatus> {
    return requestJSON<MountReplayStatus>("/api/v1/replay/mount", {
      method: "POST",
      body: JSON.stringify(payload),
    });
  },

  unmountReplay(): Promise<MountReplayStatus> {
    return requestJSON<MountReplayStatus>("/api/v1/replay/unmount", {
      method: "POST",
      body: JSON.stringify({}),
    });
  },

  listEndpoints(kind?: EndpointKind): Promise<{ items: StudioEndpoint[]; total: number }> {
    const qs = kind ? `?kind=${encodeURIComponent(kind)}` : "";
    return requestJSON<{ items: StudioEndpoint[]; total: number }>(`/api/v1/endpoints${qs}`);
  },

  upsertEndpoint(payload: UpsertEndpointPayload): Promise<StudioEndpoint> {
    return requestJSON<StudioEndpoint>("/api/v1/endpoints", {
      method: "POST",
      body: JSON.stringify(payload),
    });
  },

  updateEndpoint(id: string, patch: Partial<UpsertEndpointPayload>): Promise<StudioEndpoint> {
    return requestJSON<StudioEndpoint>(`/api/v1/endpoints/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(patch),
    });
  },

  deleteEndpoint(id: string): Promise<{ ok: boolean; deleted: string }> {
    return requestJSON(`/api/v1/endpoints/${encodeURIComponent(id)}`, {
      method: "DELETE",
    });
  },

  pingEndpoint(id: string): Promise<StudioEndpoint> {
    return requestJSON<StudioEndpoint>(`/api/v1/endpoints/${encodeURIComponent(id)}/ping`, {
      method: "POST",
      body: JSON.stringify({}),
    });
  },
};
