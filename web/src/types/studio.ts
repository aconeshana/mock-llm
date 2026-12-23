export type ProtocolKey = "chat" | "responses" | "message" | "gemini";
export type EndpointKind = "upstream" | "target";
export type EndpointPathMode = "recorded" | "standard_v1";
export type NegativeAction = "extra" | "missing" | "invalid";
export type ScenarioViewMode = "grouped" | "flat";

export type AssertionType =
  | "status_eq"
  | "wire_format_eq"
  | "json_path_exists"
  | "json_path_eq"
  | "json_path_nonempty"
  | "sse_event_exists"
  | "sse_has_terminator"
  | "sse_has_usage"
  | "text_contains";

export type AssertionSeverity = "error" | "warn";

export interface ScenarioAssertion {
  id: string;
  type: AssertionType;
  target?: string;
  expected?: string;
  label?: string;
  severity?: AssertionSeverity;
}

export interface NegativeSpec {
  action: NegativeAction;
  field: string;
  value?: string;
  violation?: string;
}

export type ThinkingIntent = "default" | "disable" | "enable" | "effort" | "history";
export type ThinkingMechanism =
  | "none"
  | "effort_param"
  | "thinking_obj"
  | "ctk_deepseek"
  | "ctk_qwen_glm"
  | "history_turn";
export type ThinkingLevel =
  | "default"
  | "off"
  | "on"
  | "budget"
  | "adaptive"
  | "minimal"
  | "low"
  | "medium"
  | "high"
  | "xhigh"
  | "with_sig"
  | "no_sig"
  | "omitted";
export type ThinkingEffect = "thought" | "suppressed" | "silent_noop" | "rejected";

export interface ThinkingSpec {
  intent: ThinkingIntent;
  mechanism: ThinkingMechanism;
  level: ThinkingLevel;
  effect: ThinkingEffect | "";
}

export interface ThinkingEffectBucket {
  effect: ThinkingEffect;
  label: string;
  count: number;
}

export interface StudioEndpoint {
  id: string;
  name: string;
  kind: EndpointKind;
  provider?: string;
  base_url: string;
  has_api_key: boolean;
  api_key_masked?: string;
  default_model?: string;
  path_mode?: EndpointPathMode;
  headers?: Record<string, string>;
  is_default: boolean;
  last_check_status?: "ok" | "error" | "";
  last_check_latency_ms?: number;
  last_check_detail?: string;
  last_checked_at?: string;
  created_at: string;
  updated_at: string;
}

export interface UpsertEndpointPayload {
  id?: string;
  name: string;
  kind: EndpointKind;
  provider?: string;
  base_url: string;
  api_key?: string;
  clear_api_key?: boolean;
  default_model?: string;
  path_mode?: EndpointPathMode;
  headers?: Record<string, string>;
  is_default?: boolean;
}

export interface FacetCount {
  key: string;
  label: string;
  count: number;
  group_count?: number;
  featured?: boolean;
}

export interface TestSuite {
  id: string;
  name: string;
  description?: string;
  provider?: string;
  scenario_count: number;
  builtin: boolean;
  created_at: string;
  updated_at: string;
}

export interface FacetSummary {
  total_scenarios: number;
  total_groups?: number;
  providers: FacetCount[];
  protocols: FacetCount[];
  categories: FacetCount[];
  vendor_exclusives: FacetCount[];
  sse_fault_types: FacetCount[];
  status_groups?: FacetCount[];
  thinking_intents?: FacetCount[];
  thinking_mechanisms?: FacetCount[];
  thinking_levels?: FacetCount[];
  thinking_effects?: FacetCount[];
  suites: TestSuite[];
  tools_count: number;
  thinking_count: number;
  multimodal_count: number;
  sse_fault_count: number;
}

export interface MountReplayStatus {
  loaded: boolean;
  active_cassette?: string;
  match_mode?: string;
  interactions?: number;
  mock_base_url?: string;
}

export interface StudioMeta {
  storage_backend: "file" | "mysql";
  supported_backends: string[];
  self_base_url: string;
  mount_status: MountReplayStatus;
  facets: FacetSummary;
  endpoints?: StudioEndpoint[];
  openapi_url: string;
}

export interface SSEFrame {
  Event?: string;
  Data: string;
  Comment?: string;
  RawLine?: string;
  IsDone?: boolean;
  IsUsage?: boolean;
}

export interface StreamTrace {
  slice_mode: string;
  eol_mode: string;
  eof_unterminated: boolean;
  wire_bytes: number;
  chunk_count: number;
  chunk_sizes?: number[];
  chunk_sizes_truncated?: boolean;
}

export interface ScenarioRequest {
  method: string;
  path: string;
  query?: string;
  headers?: Record<string, string>;
  body_json?: unknown;
  raw_body?: string;
  mock_scenario?: string;
}

export interface ScenarioResponse {
  status: number;
  content_type?: string;
  headers?: Record<string, string>;
  json_body?: unknown;
  sse_frames?: SSEFrame[];
  raw_body?: string;
  frame_count: number;
  text_preview?: string;
  thinking_preview?: string;
  tool_calls_preview?: string[];
  stream_trace?: StreamTrace;
  duration_ms?: number;
}

export interface CassetteInteraction {
  seq: number;
  case_id?: string;
  description?: string;
  track: string;
  protocol: string;
  wire_format: string;
  request: {
    method: string;
    path: string;
    model: string;
    stream: boolean;
    headers?: Record<string, string>;
    body_json?: unknown;
    raw_body?: string;
    last_user_snippet?: string;
    system_snippet?: string;
  };
  response: {
    status: number;
    content_type?: string;
    headers?: Record<string, string>;
    sse_frames?: SSEFrame[];
    json_body?: unknown;
  };
  recorded_duration_ms?: number;
}

export interface Scenario {
  id: string;
  seq_no: number;
  case_id?: string;
  group_key?: string;
  group_title?: string;
  name: string;
  description?: string;
  note?: string;
  negative_spec?: NegativeSpec;
  thinking_spec?: ThinkingSpec;
  source_type: string;
  source_file?: string;
  suite: string;
  provider: string;
  provider_variant?: string;
  protocol: ProtocolKey;
  category?: string;
  vendor_only?: string;
  wire_format: string;
  model?: string;
  has_sse_fault: boolean;
  sse_fault_type?: string;
  has_tools: boolean;
  tool_names?: string[];
  has_thinking: boolean;
  thinking_type?: string;
  has_multimodal: boolean;
  tags?: string[];
  assertions?: ScenarioAssertion[];
  request: ScenarioRequest;
  response: ScenarioResponse;
  turns?: CassetteInteraction[];
  turn_count: number;
  cassette_id?: string;
  cassette_case_id?: string;
  created_at: string;
  updated_at: string;
}

export interface ScenarioSummary {
  id: string;
  seq_no: number;
  case_id?: string;
  group_key?: string;
  group_title?: string;
  name: string;
  description?: string;
  note?: string;
  negative_spec?: NegativeSpec;
  thinking_spec?: ThinkingSpec;
  source_type: string;
  source_file?: string;
  suite: string;
  provider: string;
  provider_variant?: string;
  protocol: ProtocolKey;
  category?: string;
  vendor_only?: string;
  wire_format: string;
  model?: string;
  status: number;
  frame_count: number;
  turn_count: number;
  duration_ms?: number;
  has_sse_fault: boolean;
  sse_fault_type?: string;
  has_tools: boolean;
  tool_names?: string[];
  has_thinking: boolean;
  thinking_type?: string;
  has_multimodal: boolean;
  tags?: string[];
  assertion_count?: number;
  request_method: string;
  request_path: string;
  text_preview?: string;
  cassette_id?: string;
  cassette_case_id?: string;
  created_at: string;
  updated_at: string;
}

export interface ScenarioPage {
  items: ScenarioSummary[];
  total: number;
  page: number;
  page_size: number;
  total_pages: number;
}

export interface ScenarioStatusBucket {
  status: number;
  is_rst?: boolean;
  count: number;
}

export interface ScenarioGroup {
  group_seq_no: number;
  group_id: string;
  group_key: string;
  group_title: string;
  category: string;
  wire_formats: string[];
  providers: string[];
  suites: string[];
  protocols: ProtocolKey[];
  vendor_only?: string;
  count_total: number;
  status_buckets: ScenarioStatusBucket[];
  has_sse_fault: boolean;
  negative_spec?: NegativeSpec;
  thinking_spec?: ThinkingSpec;
  thinking_effects?: ThinkingEffectBucket[];
  has_boundary_note?: boolean;
  summary_note?: string;
  min_seq_no: number;
  children: ScenarioSummary[];
}

export interface ScenarioGroupPage {
  items: ScenarioGroup[];
  total_groups: number;
  total_scenarios: number;
  page: number;
  page_size: number;
  total_pages: number;
}

export interface ScenarioQueryParams {
  providers: string[];
  protocols: string[];
  category: string; // "" | "s1_basic" .. "s9_sse_faults"
  wire_format: string; // "" | "SSE" | "JSON" | "EMPTY"
  status_group: string; // "" | "2xx" | "4xx" | "rst" | "5xx"
  thinking_intent: string;
  thinking_mechanism: string;
  thinking_level: string;
  thinking_effect: string;
  vendor_only: string; // "" | "common" | "any" | "doubao" | "sglang"
  sse_fault: string; // "" | "any" | "none" | specific fault
  suite: string;
  group_key?: string;
  q: string;
  page: number;
  page_size: number;
}

export interface ScenarioDetailResponse {
  scenario: Scenario;
  curl: string;
}

export interface ParseCurlResponse {
  method: string;
  protocol: ProtocolKey;
  api_base_url: string;
  path: string;
  query?: string;
  api_key?: string;
  model?: string;
  headers?: Record<string, string>;
  request_body: string;
  provider?: string;
  has_sse_fault: boolean;
  sse_fault_type?: string;
  has_tools: boolean;
  has_thinking: boolean;
  has_multimodal: boolean;
  stream: boolean;
}

export interface RecordExecutePayload {
  case_id?: string;
  name?: string;
  description?: string;
  note?: string;
  negative_spec?: NegativeSpec;
  suite?: string;
  protocol: ProtocolKey;
  category?: string;
  vendor_only?: string;
  upstream_endpoint_id?: string;
  api_base_url?: string;
  api_key?: string;
  model?: string;
  method?: string;
  path?: string;
  query?: string;
  headers?: Record<string, string>;
  request_body?: unknown;
  raw_request_body?: string;
  skip_default_headers?: boolean;
  provider?: string;
  has_sse_fault: boolean;
  sse_fault_type?: string;
  has_tools: boolean;
  has_thinking: boolean;
  has_multimodal: boolean;
  write_cassette?: string;
}

export interface ReplayRunPayload {
  suite?: string;
  scenario_ids?: string[];
  target_endpoint_id?: string;
  use_mock_server?: boolean;
  path_mode?: EndpointPathMode;
  api_base_url?: string;
  api_key?: string;
  model?: string;
  protocol?: string;
  interval_ms?: number;
  limit?: number;
  passthrough?: boolean;
}

export interface ReplayRunItem {
  scenario_id: string;
  seq_no: number;
  name: string;
  provider: string;
  protocol: string;
  method: string;
  endpoint: string;
  expected_status: number;
  actual_status: number;
  expected_format: string;
  actual_format: string;
  expected_frames?: number;
  actual_frames?: number;
  passed: boolean;
  duration_ms: number;
  error?: string;
  response_preview?: string;
  assertion_summary?: string;
}

export interface ReplayRun {
  id: string;
  suite: string;
  scenario_ids?: string[];
  target_endpoint_id?: string;
  target_endpoint_name?: string;
  target_base_url: string;
  mock_base_url?: string;
  use_mock_server?: boolean;
  model_override?: string;
  protocol_filter?: string;
  interval_ms: number;
  status: string;
  total: number;
  passed: number;
  failed: number;
  duration_ms: number;
  started_at: string;
  finished_at?: string;
  items: ReplayRunItem[];
}

export interface CoverageDimensionMeta {
  key: string;
  label: string;
  distinct_count: number;
  sample_values?: string[];
}

export interface CoverageScenarioRef {
  id: string;
  seq_no: number;
  group_id?: string;
  name: string;
  suite: string;
  protocol: ProtocolKey;
  status: number;
  category?: string;
}

export interface CoverageMatrixRow {
  tuple_key: string;
  values: Record<string, string>;
  scenario_count: number;
  status_buckets?: ScenarioStatusBucket[];
  group_ids: string[];
  sample_scenarios: CoverageScenarioRef[];
}

export interface CoverageLayerSummary {
  key: string;
  label: string;
  layer: string;
  dims: string[];
  covered_combinations: number;
  space_size: number;
  coverage_ratio: number;
  scenario_count: number;
}

export interface CoverageMatrixResponse {
  total_scenarios: number;
  total_dimensions: number;
  active_dimensions: string[];
  available_dimensions: CoverageDimensionMeta[];
  layered_summaries?: CoverageLayerSummary[];
  covered_combinations: number;
  cartesian_product: string;
  cartesian_overflow?: boolean;
  coverage_ratio: number;
  page: number;
  page_size: number;
  total_pages: number;
  rows: CoverageMatrixRow[];
}
