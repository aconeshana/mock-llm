const PROVIDER_DISPLAY_LABELS: Record<string, string> = {
  "volcengine-ark": "火山方舟",
  volcengine: "火山方舟",
  volcanoEngine: "火山方舟",
  synthetic: "内置故障注入",
};

const SUITE_DISPLAY_LABELS: Record<string, string> = {
  "synthetic-sse-faults": "SSE 故障注入集",
};

export const CATEGORY_OPTIONS: { value: string; label: string }[] = [
  { value: "s1_basic", label: "基础对话" },
  { value: "s2_thinking", label: "深度思考" },
  { value: "s3_tools", label: "工具调用" },
  { value: "s4_limits_structured", label: "输出与结构化" },
  { value: "s5_cache", label: "上下文缓存" },
  { value: "s6_multimodal", label: "多模态视觉" },
  { value: "s7_errors_edge", label: "异常与负例" },
  { value: "s8_auxiliary", label: "辅助与扩展" },
  { value: "s9_sse_faults", label: "SSE 传输故障" },
];

const CATEGORY_DISPLAY_LABELS: Record<string, string> = Object.fromEntries(
  CATEGORY_OPTIONS.map((item) => [item.value, item.label])
);

export const VENDOR_ONLY_OPTIONS: { value: string; label: string }[] = [
  { value: "", label: "通用标准协议" },
  { value: "doubao", label: "豆包独有" },
  { value: "sglang", label: "SGLang 独有" },
];

const VENDOR_ONLY_LABELS: Record<string, string> = {
  doubao: "豆包独有",
  sglang: "SGLang 独有",
  common: "通用标准协议",
  any: "全部厂商独有",
};

const PROVIDER_SHORT_LABELS: Record<string, string> = {
  sglang: "SGLang",
  "volcengine-ark": "火山方舟",
  volcengine: "火山方舟",
  volcanoEngine: "火山方舟",
  "dashscope-bailian": "百炼",
  "tencent-tokenhub": "腾讯云",
  "zhipu-glm": "智谱",
  "moonshot-kimi": "Kimi",
  minimax: "MiniMax",
  gemini: "Gemini",
  synthetic: "内置故障注入",
};

export function formatProviderLabel(provider: string): string {
  return PROVIDER_DISPLAY_LABELS[provider] ?? provider;
}

export function formatProviderShortLabel(provider: string): string {
  return PROVIDER_SHORT_LABELS[provider] ?? formatProviderLabel(provider);
}

export function formatSuiteLabel(suiteId: string): string {
  return SUITE_DISPLAY_LABELS[suiteId] ?? suiteId;
}

export function formatCategoryLabel(category?: string): string {
  if (!category) return "";
  return CATEGORY_DISPLAY_LABELS[category] ?? category;
}

export function formatVendorOnlyLabel(vendorOnly?: string): string {
  if (!vendorOnly) return "";
  return VENDOR_ONLY_LABELS[vendorOnly] ?? `${vendorOnly} 独有`;
}

export const THINKING_INTENT_LABELS: Record<string, string> = {
  default: "默认行为",
  disable: "关闭思考",
  enable: "开启 / 预算",
  effort: "强度梯度",
  history: "历史回传",
};

export const THINKING_MECHANISM_LABELS: Record<string, string> = {
  none: "无参数 (默认)",
  effort_param: "effort 字段",
  thinking_obj: "thinking 对象",
  ctk_deepseek: "模板参数 (DeepSeek)",
  ctk_qwen_glm: "模板参数 (Qwen/GLM)",
  history_turn: "多轮历史块",
};

export const THINKING_LEVEL_LABELS: Record<string, string> = {
  default: "默认",
  off: "关闭 (off)",
  on: "开启 (on)",
  budget: "预算 (budget)",
  adaptive: "自适应 (adaptive)",
  minimal: "极简 (minimal)",
  low: "低 (low)",
  medium: "中 (medium)",
  high: "高 (high)",
  xhigh: "超高 (xhigh)",
  with_sig: "含签名/推理",
  no_sig: "无签名容错",
  omitted: "省略思考",
};

export const THINKING_EFFECT_LABELS: Record<string, string> = {
  thought: "产出思考",
  suppressed: "成功关闭",
  silent_noop: "静默失效",
  rejected: "参数被拒",
};

export function formatThinkingIntentLabel(v?: string): string {
  if (!v) return "";
  return THINKING_INTENT_LABELS[v] ?? v;
}

export function formatThinkingMechanismLabel(v?: string): string {
  if (!v) return "";
  return THINKING_MECHANISM_LABELS[v] ?? v;
}

export function formatThinkingLevelLabel(v?: string): string {
  if (!v) return "";
  return THINKING_LEVEL_LABELS[v] ?? v;
}

export function formatThinkingEffectLabel(v?: string): string {
  if (!v) return "";
  return THINKING_EFFECT_LABELS[v] ?? v;
}
