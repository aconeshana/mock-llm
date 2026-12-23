package studio

import (
	"fmt"
	"strings"
	"unicode"
)

// chineseCaseTitles maps every audited recorded & synthetic SSE fault case_id to a concise,
// human-friendly Chinese title that explains the scenario at a glance.
var chineseCaseTitles = map[string]string{
	// ── S1: 基础单轮/多轮与系统提示词 ────────────────────────────────────────
	"S1-01_basic_sync":                       "单轮同步基础对话",
	"S1-02_basic_stream":                     "单轮流式基础对话",
	"S1-02_basic_stream_with_usage":          "单轮流式对话（含用量统计）",
	"S1-03_stream_without_stream_options":    "单轮流式对话（省略 stream_options 不带用量）",
	"S1-04_utf8_emoji_code_stream":           "中文、Emoji 与代码块流式输出",
	"S1-05_instructions_multiturn_stream":    "指令参数与多轮数组流式对话",
	"S1-05_system_blocks_sync":               "数组系统提示词与多轮同步对话",
	"S1-05a_instructions_multiturn_stream":   "指令参数与多轮数组流式对话",
	"S1-05a_system_multiturn_stream":         "系统提示词与多轮历史流式对话",
	"S1-05a_system_string_multiturn_stream":  "字符串系统提示词与多轮流式对话",
	"S1-05b_developer_role_sync":             "开发者角色（developer）同步兼容",
	"S1-05c_developer_role_sync":             "开发者角色（developer）同步兼容",
	"S1-05b_string_input_sync":               "指令参数与纯文本输入同步对话",
	"S1-05b_system_blocks_sync":              "系统消息块附带缓存控制同步对话",

	// ── S2: 深度思考与推理强度 ───────────────────────────────────────────────
	"S2-01a_default_thinking_sync":              "默认思考状态同步对话",
	"S2-01b_default_thinking_stream":            "默认思考状态流式对话",
	"S2-02_effort_minimal_stream":               "极简推理强度（minimal）流式输出",
	"S2-02_effort_high_stream":                  "高强度推理（high）流式输出",
	"S2-02_effort_low_stream":                   "低强度推理（low）流式输出",
	"S2-02_effort_medium_stream":                "中等强度推理（medium）流式输出",
	"S2-02_effort_none_stream":                  "关闭推理强度（none）流式输出",
	"S2-02_effort_xhigh_stream":                 "超高强度推理（xhigh）流式输出",
	"S2-02a_effort_none_sync":                   "关闭推理强度（none）同步输出",
	"S2-02a_thinking_disabled_sync":             "显式禁用思考同步对话",
	"S2-02b_thinking_disabled_stream":           "显式禁用思考流式对话",
	"S2-02b_thinking_enabled_budget_stream":     "开启思考并设定预算流式对话",
	"S2-02b_thinking_enabled_stream":            "显式开启思考流式对话",
	"S2-02c_thinking_enabled_budget_stream":     "开启思考并设定预算流式对话",
	"S2-02c_thinking_enabled_stream":            "显式开启思考流式对话",
	"S2-02d_thinking_adaptive_effort_high":      "自适应思考叠加高强度输出流",
	"S2-02e_output_config_effort_none":          "输出配置关闭推理强度参数校验",
	"S2-03_ctk_probe":                           "模板参数透传思考配置探测",
	"S2-03_effort_high_stream":                  "高强度推理（high）流式输出",
	"S2-03_effort_low_stream":                   "低强度推理（low）流式输出",
	"S2-03_effort_medium_stream":                "中等强度推理（medium）流式输出",
	"S2-03_effort_minimal_stream":               "极简推理强度（minimal）流式输出",
	"S2-03a_ctk_thinking_false":                 "模板参数关闭思考（DeepSeek 风格）",
	"S2-03b_ctk_thinking_true":                  "模板参数开启思考流式输出",
	"S2-03c_ctk_enable_thinking_false":          "模板参数禁用思考（Qwen/GLM 风格）",
	"S2-03a_enable_thinking_false_sync":         "百炼关闭思考（同步）",
	"S2-03b_enable_thinking_false_stream":       "百炼关闭思考（流式）",
	"S2-03c_enable_thinking_true_budget_stream": "百炼开启思考并设定预算（流式）",
	"S2-04a_history_with_real_signature":        "多轮历史携带思考块与真实签名",
	"S2-04a_history_with_reasoning_content":     "多轮历史携带助手推理内容字段",
	"S2-04a_history_with_reasoning_item":        "多轮输入携带推理项（reasoning）",
	"S2-04a_history_with_thinking_sig":          "多轮历史携带思考块与签名",
	"S2-04b_history_missing_signature":          "多轮历史携带无签名思考块容错",
	"S2-04b_history_with_thinking_no_sig":       "多轮历史携带无签名思考块容错",
	"S2-04b_history_without_reasoning_content":  "多轮历史省略助手推理内容字段",
	"S2-04b_history_without_reasoning_item":     "多轮输入省略历史推理项",
	"S2-04c_history_without_thinking":           "多轮历史省略思考内容块",
	"S2-05a_history_with_reasoning_content":     "多轮历史携带助手推理内容字段",
	"S2-05b_history_without_reasoning_content":  "多轮历史省略助手推理内容字段",

	// ── S3: 工具调用与多轮闭环 ───────────────────────────────────────────────
	"S3-01a_single_tool_sync":               "单工具调用同步返回",
	"S3-01b_single_tool_stream":             "单工具调用参数流式增量返回",
	"S3-02_empty_args_tool_stream":          "无参工具调用流式返回",
	"S3-03_parallel_tools_sync":             "多工具并行调用同步返回",
	"S3-03_text_and_tool_mixed_stream":      "正文与工具调用同轮混合流式输出",
	"S3-04_parallel_tools_stream":           "多工具并行调用流式返回",
	"S3-04a_parallel_tools_sync":            "多工具并行调用同步返回",
	"S3-04b_parallel_tools_stream":          "多工具并行调用流式返回",
	"S3-05_r1_tool_call":                    "多轮工具闭环首轮触发调用",
	"S3-05_r1_tool_use":                     "多轮工具闭环首轮触发调用",
	"S3-05_r2_tool_output_stream":           "多轮工具闭环次轮回传结果流",
	"S3-05_r2_tool_result_stream":           "多轮工具闭环次轮回传结果流",
	"S3-06a_tool_choice_none":               "工具选择策略：禁止调用（none）",
	"S3-06b_tool_choice_auto":               "工具选择策略：自动决策（auto）",
	"S3-06b_tool_choice_named":              "工具选择策略：强制指定函数名",
	"S3-06c_tool_choice_any":                "工具选择策略：必调任一工具（any）",
	"S3-06c_tool_choice_required":           "工具选择策略：必调工具（required）",
	"S3-06d_tool_choice_named":              "工具选择策略：强制指定函数名",
	"S3-07_complex_nested_tool_args_stream": "复杂嵌套中文转义工具参数流式输出",

	// ── S4: 截断、停止词、结构化输出与有状态会话 ─────────────────────────────
	"S4-01_max_tokens_truncation_stream":            "输出达到最大 Token 上限流式截断",
	"S4-01_thinking_truncation_stream":              "思考阶段达到最大 Token 流式截断",
	"S4-01a_thinking_truncation_sync":               "思考阶段达到最大 Token 同步截断",
	"S4-01b_thinking_truncation_stream":             "思考阶段达到最大 Token 流式截断",
	"S4-02_content_truncation_stream":               "关闭思考后正文达到上限流式截断",
	"S4-03_stop_probe_stream":                       "停止词（stop）参数兼容性流式探测",
	"S4-03_stop_sequence_stream":                    "自定义停止词触发流式截断",
	"S4-03_stop_sequences_stream":                   "自定义停止词触发流式截断",
	"S4-04a_json_object_sync":                       "结构化 JSON 对象输出（同步）",
	"S4-04a_json_schema_nothink_sync":               "关闭思考下 JSON Schema 同步输出",
	"S4-04b_json_object_stream":                     "结构化 JSON 对象输出（流式）",
	"S4-04b_json_schema_nothink_stream":             "关闭思考下 JSON Schema 流式输出",
	"S4-04b_json_schema_sync":                       "严格 JSON Schema 结构化输出（同步）",
	"S4-04c_json_schema_default_think_stream":       "默认思考下 JSON Schema 流式输出",
	"S4-04c_json_schema_nothink_sync":               "关闭思考下 JSON Schema 同步输出",
	"S4-04c_json_schema_stream":                     "严格 JSON Schema 结构化输出（流式）",
	"S4-04d_json_schema_nothink_stream":             "关闭思考下 JSON Schema 流式输出",
	"S4-04e_json_schema_default_think_stream":       "默认思考下 JSON Schema 流式输出",
	"S4-05_sampling_logprobs":                       "采样参数与对数概率（logprobs）校验",
	"S4-05_sampling_top_k_metadata":                 "采样参数 top_k 与元数据组合请求",
	"S4-05a_sampling_logprobs_max_completion_tokens": "采样参数、随机种子与对数概率校验",
	"S4-05a_store_false":                            "无状态响应模式（store=false）",
	"S4-05a_store_false_metadata":                   "采样参数、元数据与无状态模式",
	"S4-05b_multi_choice_n2":                        "单次生成多候选回复（n=2）",
	"S4-05b_r1_store_true":                          "有状态会话首轮存储（store=true）",
	"S4-05b_r2_previous_response_id":                "有状态会话次轮引用前序响应 ID",
	"S4-05b_r3_get_response":                        "按响应 ID 查询已存储会话结果",
	"S4-05c_r1_caching_enabled":                     "显式开启会话缓存权限校验",

	// ── S5: 前缀缓存冷热命中 ─────────────────────────────────────────────────
	"S5-01a_cache_cold_sync":         "长前缀缓存首轮冷启动（同步）",
	"S5-01a_cache_control_cold_sync": "显式缓存控制首轮冷启动（同步）",
	"S5-01b_cache_control_warm_sync": "显式缓存控制次轮热命中（同步）",
	"S5-01b_cache_warm_sync":         "长前缀缓存次轮热命中（同步）",
	"S5-01c_cache_cold_stream":       "长前缀缓存首轮冷启动（流式）",
	"S5-01c_cache_warm_stream":       "长前缀缓存次轮热命中（流式）",
	"S5-01d_cache_warm_stream":       "长前缀缓存次轮热命中（流式）",
	"S5-02_inc_turn1":                "三轮增量前缀缓存第 1 轮流式对话",
	"S5-02_inc_turn2":                "三轮增量前缀缓存第 2 轮流式对话",
	"S5-02_inc_turn3":                "三轮增量前缀缓存第 3 轮流式对话",

	// ── S6: 多模态视觉理解 ───────────────────────────────────────────────────
	"S6-01a_image_base64_sync":  "单张 Base64 图片理解（同步）",
	"S6-01b_image_base64_stream": "单张 Base64 图片理解（流式）",
	"S6-02_image_url_stream":    "远程 URL 图片理解（流式）",
	"S6-02_image_url_sync":      "远程 URL 图片理解（同步）",
	"S6-02a_image_url_sync":     "远程 URL 图片理解（同步）",
	"S6-02b_image_url_stream":   "远程 URL 图片理解（流式）",
	"S6-03_image_url_404":       "不可达 404 图片链接错误返回",
	"S6-04a_multi_image_sync":   "单消息多张 Base64 图片联合理解",
	"S6-04b_tool_output_image":  "工具返回结果携带图片内容块",
	"S6-04b_tool_result_image":  "工具返回结果携带图片内容块",

	// ── S7: 错误边界、参数校验与鉴权探测 ─────────────────────────────────────
	"S7-01_nonexistent_model":               "请求不存在模型名错误处理",
	"S7-01a_context_overflow_sync":          "输出上限超出上下文窗口报错（同步）",
	"S7-01b_context_overflow_stream":        "输出上限超出上下文窗口报错（流式）",
	"S7-02_invalid_temperature":             "非法越界温度参数校验",
	"S7-02_missing_max_tokens":              "省略 max_tokens 参数兼容性校验",
	"S7-02a_nonexistent_model_sync":         "请求不存在模型名探测（同步）",
	"S7-02b_nonexistent_model_stream":       "请求不存在模型名探测（流式）",
	"S7-03_empty_input":                     "空输入数组参数错误校验",
	"S7-03_empty_messages":                  "空消息列表参数错误校验",
	"S7-03a_invalid_temperature_sync":       "非法越界温度参数校验（同步）",
	"S7-03b_invalid_temperature_stream":     "非法越界温度参数校验（流式）",
	"S7-03b_missing_max_tokens_stream":      "流式请求缺失 max_tokens 校验",
	"S7-03c_invalid_reasoning_effort_stream": "非法推理强度枚举值报错校验",
	"S7-03c_invalid_thinking_type_stream":   "非法思考类型枚举值报错校验",
	"S7-04a_empty_input_sync":               "空输入数组参数错误校验（同步）",
	"S7-04a_empty_messages_sync":            "空消息列表参数错误校验（同步）",
	"S7-04a_malformed_json":                 "残缺畸形请求 JSON 解析报错",
	"S7-04b_empty_input_stream":             "空输入数组参数错误校验（流式）",
	"S7-04b_empty_messages_stream":          "空消息列表参数错误校验（流式）",
	"S7-04b_wrong_method_get":               "POST 接口误用 GET 方法错误返回",
	"S7-04c_orphan_function_call_output":    "孤立工具输出缺少前置调用报错",
	"S7-04c_orphan_tool_message":            "孤立工具消息缺少前置调用报错",
	"S7-04c_orphan_tool_result":             "孤立工具结果缺少前置调用报错",
	"S7-04c_wrong_content_type":             "错误 Content-Type 请求头容错校验",
	"S7-05_unknown_top_field":               "未知顶层扩展字段容错探测",
	"S7-05a_malformed_json":                 "残缺畸形请求 JSON 解析报错",
	"S7-05b_missing_required_input":         "缺失必填 input 字段参数报错",
	"S7-05b_missing_required_messages":      "缺失必填 messages 字段参数报错",
	"S7-05c_wrong_method_get":               "POST 接口误用 GET 方法返回 405",
	"S7-05d_wrong_content_type":             "text/plain 内容类型容错探测",
	"S7-06a_no_auth_header":                 "缺失鉴权请求头返回 401 校验",
	"S7-06a_unknown_top_field":              "未知顶层扩展字段容错探测",
	"S7-06b_cross_proto_ctk":                "跨协议透传模板参数兼容性探测",
	"S7-06b_cross_proto_thinking_field":     "跨协议传入思考对象兼容性探测",
	"S7-06b_invalid_auth_header":            "无效 Bearer 令牌返回 401 校验",
	"S7-06b_invalid_x_api_key":              "无效 x-api-key 返回 401 校验",
	"S7-06b_missing_anthropic_version":      "省略 anthropic-version 请求头容错",
	"S7-06c_valid_x_api_key_auth":           "使用 x-api-key 请求头正常鉴权",
	"S7-07a_no_auth_header":                 "内网免鉴权无请求头直连探测",
	"S7-07b_dummy_bearer_auth":              "内网携带占位 Bearer 令牌容错",
	"S7-07b_dummy_x_api_key":                "内网携带占位 x-api-key 令牌容错",

	// ── S8: 辅助能力与扩展接口 ───────────────────────────────────────────────
	"S8-01a_list_models":                "查询可用模型列表",
	"S8-01b_get_model":                  "按模型 ID 查询单模型详情",
	"S8-02_anthropic_count_tokens":      "消息输入 Token 数量预估计算",
	"S8-02a_completions_sync":           "传统文本补全接口（同步）",
	"S8-02b_completions_stream":         "传统文本补全接口（流式）",
	"S8-03_anthropic_count_tokens":      "消息输入 Token 数量预估计算",
	"S8-03_tokenization":                "原生文本分词与 Token 计数接口",
	"S8-05a_bot_sync":                   "应用 Bot 智能体同步对话",
	"S8-05b_bot_stream":                 "应用 Bot 智能体 CRLF 紧凑流式对话",
	"S8-06_responses_web_search_stream": "内置联网搜索工具流式问答",

	// ── 17 条真实生产级 SSE 拆包/断链/流异常合成用例 ─────────────────────────
	"sse_lines":               "SSE按单行独立拆包发送",
	"sse_coalesced":           "SSE多事件粘包与跨块截断",
	"sse_utf8_split":          "SSE多字节中文与Emoji跨包劈分",
	"sse_crlf":                "SSE标准CRLF双回车换行",
	"sse_mixed_eol":           "SSE四种换行分隔符混用轮转",
	"sse_eof_unterminated":    "SSE末尾事件缺失尾空行直接EOF",
	"sse_half_packet":         "SSE固定7字节半包切分",
	"sse_mid_error":           "SSE流中途注入协议级错误事件",
	"sse_tcp_reset":           "SSE流中途TCP RST强制断链",
	"sse_corrupt_chunk":       "SSE流中途混入畸形JSON帧",
	"sse_missing_done":        "SSE流关闭但缺失终止帧",
	"sse_missing_usage":       "SSE流缺失最终计费Usage帧",
	"sse_keepalive_flood":     "SSE高频穿插心跳注释帧",
	"sse_stall":               "SSE首包后中途卡顿延迟",
	"sse_malformed_tool_json": "SSE工具参数JSON半截截断",
	"sse_out_of_order":        "SSE终结帧后追加乱序尾包",
	"sse_oversized_event":     "SSE流中途注入超大事件帧",
}

type groupOverride struct {
	slug  string
	title string
}

// canonicalGroupOverrides unifies cross-protocol & cross-provider equivalent case_ids
// into a single logical scenario group (e.g. Chat messages vs Responses input vs Anthropic tool_use)
// with zero (suite, protocol) collisions across the entire catalog.
var canonicalGroupOverrides = map[string]groupOverride{
	// S1
	"S1-02_basic_stream":                    {slug: "s1_02_basic_stream", title: "单轮流式基础对话"},
	"S1-02_basic_stream_with_usage":         {slug: "s1_02_basic_stream", title: "单轮流式基础对话"},
	"S1-05a_system_multiturn_stream":        {slug: "s1_05a_system_multiturn_stream", title: "系统提示词与多轮流式对话"},
	"S1-05_instructions_multiturn_stream":   {slug: "s1_05a_system_multiturn_stream", title: "系统提示词与多轮流式对话"},
	"S1-05a_instructions_multiturn_stream":  {slug: "s1_05a_system_multiturn_stream", title: "系统提示词与多轮流式对话"},
	"S1-05a_system_string_multiturn_stream": {slug: "s1_05a_system_multiturn_stream", title: "系统提示词与多轮流式对话"},
	"S1-05_system_blocks_sync":              {slug: "s1_05b_system_blocks_sync", title: "结构化系统提示词块同步对话"},
	"S1-05b_system_blocks_sync":             {slug: "s1_05b_system_blocks_sync", title: "结构化系统提示词块同步对话"},
	"S1-05b_developer_role_sync":            {slug: "s1_05b_developer_role_sync", title: "开发者角色（developer）同步兼容"},
	"S1-05c_developer_role_sync":            {slug: "s1_05b_developer_role_sync", title: "开发者角色（developer）同步兼容"},
	// S2 (ordered canonically by 01 默认 -> 02/03 关闭 -> 04 开启/预算/自适应 -> 05 强度梯度 -> 06 多轮历史)
	"S2-01a_default_thinking_sync":             {slug: "s2_01a_default_sync", title: "默认思考状态（同步）"},
	"S2-01b_default_thinking_stream":           {slug: "s2_01b_default_stream", title: "默认思考状态（流式）"},
	"S2-02a_effort_none_sync":                  {slug: "s2_02a_disable_effort_none_sync", title: "关闭思考（effort=none，同步）"},
	"S2-02_effort_none_stream":                 {slug: "s2_02b_disable_effort_none_stream", title: "关闭思考（effort=none，流式）"},
	"S2-02e_output_config_effort_none":         {slug: "s2_02c_disable_anthropic_effort_none", title: "关闭思考探测（output_config.effort=none）"},
	"S2-03a_ctk_thinking_false":                {slug: "s2_03a_disable_ctk_deepseek", title: "模板参数关闭思考（DeepSeek: thinking=false）"},
	"S2-03_ctk_probe":                          {slug: "s2_03a_disable_ctk_deepseek", title: "模板参数关闭思考（DeepSeek: thinking=false）"},
	"S2-03c_ctk_enable_thinking_false":         {slug: "s2_03b_disable_ctk_qwen_glm", title: "模板参数关闭思考（Qwen/GLM: enable_thinking=false）"},
	"S2-02b_thinking_enabled_stream":           {slug: "s2_04a_enable_thinking_doubao", title: "显式开启思考（豆包扩展，流式）"},
	"S2-02c_thinking_enabled_stream":           {slug: "s2_04a_enable_thinking_doubao", title: "显式开启思考（豆包扩展，流式）"},
	"S2-02b_thinking_enabled_budget_stream":    {slug: "s2_04b_enable_thinking_budget", title: "开启思考并设定预算（budget_tokens）"},
	"S2-02c_thinking_enabled_budget_stream":    {slug: "s2_04b_enable_thinking_budget", title: "开启思考并设定预算（budget_tokens）"},
	"S2-02d_thinking_adaptive_effort_high":     {slug: "s2_04c_enable_thinking_adaptive", title: "自适应思考叠加高强度（adaptive + high）"},
	"S2-03b_ctk_thinking_true":                 {slug: "s2_04d_enable_ctk_deepseek", title: "模板参数开启思考（DeepSeek: thinking=true）"},
	"S2-03a_enable_thinking_false_sync":        {slug: "s2_03a_enable_thinking_false_sync", title: "百炼关闭思考（enable_thinking=false，同步）"},
	"S2-03b_enable_thinking_false_stream":      {slug: "s2_03b_enable_thinking_false_stream", title: "百炼关闭思考（enable_thinking=false，流式）"},
	"S2-03c_enable_thinking_true_budget_stream": {slug: "s2_03c_enable_thinking_true_budget_stream", title: "百炼开启思考并设定预算（enable_thinking=true）"},
	"S2-02_effort_minimal_stream":              {slug: "s2_05a_effort_minimal", title: "推理强度梯度：极简（minimal）"},
	"S2-03_effort_minimal_stream":              {slug: "s2_05a_effort_minimal", title: "推理强度梯度：极简（minimal）"},
	"S2-02_effort_low_stream":                  {slug: "s2_05b_effort_low", title: "推理强度梯度：低（low）"},
	"S2-03_effort_low_stream":                  {slug: "s2_05b_effort_low", title: "推理强度梯度：低（low）"},
	"S2-02_effort_medium_stream":               {slug: "s2_05c_effort_medium", title: "推理强度梯度：中（medium）"},
	"S2-03_effort_medium_stream":               {slug: "s2_05c_effort_medium", title: "推理强度梯度：中（medium）"},
	"S2-02_effort_high_stream":                 {slug: "s2_05d_effort_high", title: "推理强度梯度：高（high）"},
	"S2-03_effort_high_stream":                 {slug: "s2_05d_effort_high", title: "推理强度梯度：高（high）"},
	"S2-02_effort_xhigh_stream":                {slug: "s2_05e_effort_xhigh", title: "推理强度梯度：超高（xhigh）"},
	"S2-04a_history_with_reasoning_content":    {slug: "s2_06a_history_with_reasoning", title: "多轮历史回传思考与推理内容"},
	"S2-05a_history_with_reasoning_content":    {slug: "s2_06a_history_with_reasoning", title: "多轮历史回传思考与推理内容"},
	"S2-04a_history_with_reasoning_item":       {slug: "s2_06a_history_with_reasoning", title: "多轮历史回传思考与推理内容"},
	"S2-04a_history_with_thinking_sig":         {slug: "s2_06a_history_with_reasoning", title: "多轮历史回传思考与推理内容"},
	"S2-04a_history_with_real_signature":       {slug: "s2_06a_history_with_reasoning", title: "多轮历史回传思考与推理内容"},
	"S2-04b_history_with_thinking_no_sig":      {slug: "s2_06b_history_no_sig", title: "多轮历史携带无签名思考块容错"},
	"S2-04b_history_missing_signature":         {slug: "s2_06b_history_no_sig", title: "多轮历史携带无签名思考块容错"},
	"S2-04b_history_without_reasoning_content": {slug: "s2_06c_history_without_reasoning", title: "多轮历史省略思考与推理内容"},
	"S2-05b_history_without_reasoning_content": {slug: "s2_06c_history_without_reasoning", title: "多轮历史省略思考与推理内容"},
	"S2-04b_history_without_reasoning_item":    {slug: "s2_06c_history_without_reasoning", title: "多轮历史省略思考与推理内容"},
	"S2-04c_history_without_thinking":          {slug: "s2_06c_history_without_reasoning", title: "多轮历史省略思考与推理内容"},
	// S3
	"S3-06c_tool_choice_any":      {slug: "s3_06c_tool_choice_required", title: "工具选择策略：必调工具（required / any）"},
	"S3-06c_tool_choice_required": {slug: "s3_06c_tool_choice_required", title: "工具选择策略：必调工具（required / any）"},
	// S4
	"S4-01_thinking_truncation_stream":   {slug: "s4_01b_thinking_truncation_stream", title: "思考阶段达到最大 Token 流式截断"},
	"S4-01b_thinking_truncation_stream":  {slug: "s4_01b_thinking_truncation_stream", title: "思考阶段达到最大 Token 流式截断"},
	"S4-01_max_tokens_truncation_stream": {slug: "s4_01b_thinking_truncation_stream", title: "思考阶段达到最大 Token 流式截断"},
	"S4-03_stop_sequence_stream":         {slug: "s4_03_stop_stream", title: "自定义停止词（stop）触发流式截断"},
	"S4-03_stop_sequences_stream":        {slug: "s4_03_stop_stream", title: "自定义停止词（stop）触发流式截断"},
	"S4-03_stop_probe_stream":            {slug: "s4_03_stop_stream", title: "自定义停止词（stop）触发流式截断"},
	// S5
	"S5-01a_cache_cold_sync":         {slug: "s5_01a_cache_cold_sync", title: "长前缀缓存首轮冷启动（同步）"},
	"S5-01a_cache_control_cold_sync": {slug: "s5_01a_cache_cold_sync", title: "长前缀缓存首轮冷启动（同步）"},
	"S5-01b_cache_warm_sync":         {slug: "s5_01b_cache_warm_sync", title: "长前缀缓存次轮热命中（同步）"},
	"S5-01b_cache_control_warm_sync": {slug: "s5_01b_cache_warm_sync", title: "长前缀缓存次轮热命中（同步）"},
	// S7
	"S7-01_nonexistent_model":               {slug: "s7_02a_nonexistent_model_sync", title: "请求不存在模型名探测（同步）"},
	"S7-02a_nonexistent_model_sync":         {slug: "s7_02a_nonexistent_model_sync", title: "请求不存在模型名探测（同步）"},
	"S7-02_invalid_temperature":             {slug: "s7_03a_invalid_temperature_sync", title: "非法越界温度参数校验（同步）"},
	"S7-03a_invalid_temperature_sync":       {slug: "s7_03a_invalid_temperature_sync", title: "非法越界温度参数校验（同步）"},
	"S7-02_missing_max_tokens":              {slug: "s7_03b_missing_max_tokens", title: "Anthropic 缺失 max_tokens 参数校验"},
	"S7-03b_missing_max_tokens_stream":      {slug: "s7_03b_missing_max_tokens", title: "Anthropic 缺失 max_tokens 参数校验"},
	"S7-03c_invalid_reasoning_effort_stream": {slug: "s7_03c_invalid_thinking_enum", title: "非法推理强度与思考类型枚举值校验"},
	"S7-03c_invalid_thinking_type_stream":   {slug: "s7_03c_invalid_thinking_enum", title: "非法推理强度与思考类型枚举值校验"},
	"S7-03_empty_messages":                  {slug: "s7_04a_empty_messages_sync", title: "空消息或输入数组参数校验（同步）"},
	"S7-03_empty_input":                     {slug: "s7_04a_empty_messages_sync", title: "空消息或输入数组参数校验（同步）"},
	"S7-04a_empty_messages_sync":            {slug: "s7_04a_empty_messages_sync", title: "空消息或输入数组参数校验（同步）"},
	"S7-04a_empty_input_sync":               {slug: "s7_04a_empty_messages_sync", title: "空消息或输入数组参数校验（同步）"},
	"S7-04b_empty_messages_stream":          {slug: "s7_04b_empty_messages_stream", title: "空消息或输入数组参数校验（流式）"},
	"S7-04b_empty_input_stream":             {slug: "s7_04b_empty_messages_stream", title: "空消息或输入数组参数校验（流式）"},
	"S7-04c_orphan_tool_message":            {slug: "s7_04c_orphan_tool_output", title: "孤立工具返回结果缺少前置调用校验"},
	"S7-04c_orphan_function_call_output":    {slug: "s7_04c_orphan_tool_output", title: "孤立工具返回结果缺少前置调用校验"},
	"S7-04c_orphan_tool_result":             {slug: "s7_04c_orphan_tool_output", title: "孤立工具返回结果缺少前置调用校验"},
	"S7-05b_missing_required_messages":      {slug: "s7_05b_missing_required_messages", title: "缺失必填 messages / input 字段报错"},
	"S7-05b_missing_required_input":         {slug: "s7_05b_missing_required_messages", title: "缺失必填 messages / input 字段报错"},
	"S7-04b_wrong_method_get":               {slug: "s7_05c_wrong_method_get", title: "POST 接口误用 GET 方法错误校验"},
	"S7-05c_wrong_method_get":               {slug: "s7_05c_wrong_method_get", title: "POST 接口误用 GET 方法错误校验"},
	"S7-04c_wrong_content_type":             {slug: "s7_05d_wrong_content_type", title: "text/plain 非 JSON 内容类型容错探测"},
	"S7-05d_wrong_content_type":             {slug: "s7_05d_wrong_content_type", title: "text/plain 非 JSON 内容类型容错探测"},
	"S7-06b_invalid_auth_header":            {slug: "s7_06b_invalid_auth", title: "无效鉴权令牌返回 401 校验"},
	"S7-06b_invalid_x_api_key":              {slug: "s7_06b_invalid_auth", title: "无效鉴权令牌返回 401 校验"},
	"S7-07b_dummy_bearer_auth":              {slug: "s7_07b_dummy_auth", title: "内网携带占位鉴权令牌容错"},
	"S7-07b_dummy_x_api_key":                {slug: "s7_07b_dummy_auth", title: "内网携带占位鉴权令牌容错"},
}

// CanonicalScenarioGroup resolves the logical scenario (group_key, group_title) for a scenario
// so equivalent protocol/provider variants collapse cleanly into a single Level-1 entry while
// separating standard protocol semantics from vendor-private extensions (e.g. Doubao thinking on Chat/Responses).
func CanonicalScenarioGroup(category, protocol, caseID, name string) (groupKey, groupTitle string) {
	cat := strings.TrimSpace(category)
	if cat == "" {
		cat = "uncategorized"
	}
	cid := strings.TrimSpace(caseID)
	proto := strings.ToLower(strings.TrimSpace(protocol))

	// Separate Anthropic standard thinking.type=disabled (message) from Doubao private extension (chat/responses).
	switch cid {
	case "S2-02a_thinking_disabled_sync":
		if proto == ProtoMessage {
			return cat + "--s2_02d_disable_thinking_std_sync", "关闭思考（Anthropic 标准，同步）"
		}
		return cat + "--s2_02f_disable_thinking_doubao_sync", "关闭思考（豆包扩展，同步）"
	case "S2-02b_thinking_disabled_stream":
		if proto == ProtoMessage {
			return cat + "--s2_02e_disable_thinking_std_stream", "关闭思考（Anthropic 标准，流式）"
		}
		return cat + "--s2_02g_disable_thinking_doubao_stream", "关闭思考（豆包扩展，流式）"
	}

	if ov, ok := canonicalGroupOverrides[cid]; ok {
		return cat + "--" + ov.slug, ov.title
	}
	title := strings.TrimSpace(name)
	if title == "" {
		title = ChineseScenarioTitle(cid, "", 200)
	}
	return cat + "--" + title, title
}

// ChineseScenarioTitle returns a concise Chinese title for any recorded or synthetic scenario.
func ChineseScenarioTitle(caseID, wireFmt string, status int) string {
	if title, ok := chineseCaseTitles[caseID]; ok {
		return title
	}
	// Deterministic Chinese fallback for any future newly recorded case_id.
	lower := strings.ToLower(caseID)
	mode := "同步对话"
	if wireFmt == "SSE" || strings.Contains(lower, "stream") {
		mode = "流式对话"
	}
	switch {
	case strings.Contains(lower, "tool"):
		return "工具调用" + mode
	case strings.Contains(lower, "think") || strings.Contains(lower, "reason"):
		return "深度思考" + mode
	case strings.Contains(lower, "image") || strings.Contains(lower, "vision") || strings.Contains(lower, "multimodal"):
		return "多模态图片" + mode
	case strings.Contains(lower, "cache"):
		return "前缀缓存" + mode
	case status >= 400:
		return fmt.Sprintf("HTTP %d 异常边界场景", status)
	default:
		return "录制场景" + mode
	}
}

var chineseCaseDescriptions = map[string]string{
	"S8-01a_list_models":                 "验证模型列表查询接口（GET /v1/models 等）返回可用模型清单的完整响应结构。",
	"S8-01b_get_model":                   "验证单模型查询接口的上游行为差异：直连 SGLang Worker 真实返回 200 模型详情，而 sgl-router 与火山方舟真实返回 404 空响应，用于测试网关探测降级容错。",
	"S8-02a_completions_sync":            "验证 OpenAI 早期第一代非对话文本续写接口（POST /v1/completions，传 prompt 字符串而非 messages 数组）的同步返回兼容性。",
	"S8-02b_completions_stream":          "验证 OpenAI 早期第一代非对话文本续写接口（POST /v1/completions，传 prompt 字符串而非 messages 数组）的流式 SSE 返回兼容性。",
	"S8-02_anthropic_count_tokens":       "验证 Anthropic 消息 Token 数量预估接口（count_tokens）的真实计费估算结构。",
	"S8-03_anthropic_count_tokens":       "验证 Anthropic 消息 Token 数量预估接口（POST /v1/messages/count_tokens）的真实计费估算结构。",
	"S8-03_tokenization":                 "验证火山方舟原生分词接口（POST /api/v3/tokenization）的 Token 切分与计数返回。",
	"S8-05a_bot_sync":                    "验证火山方舟应用 Bot 接口（POST /api/v3/bots/chat/completions）的同步响应与 bot_usage / references 字段。",
	"S8-05b_bot_stream":                  "验证火山方舟应用 Bot 流式响应的真实线缆特性：采用 CRLF 换行且 data: 后无空格（data:{...}），并携带 bot_usage 与联网引用。",
	"S8-06_responses_web_search_stream":  "验证 Responses 接口内置联网搜索工具（web_search）的流式搜索状态事件、引用标注与 tool_usage 统计。",
	"S7-01_nonexistent_model":            "真实上游负例录制：故意请求不存在的模型名，捕获上游返回的 404 错误体结构，用于验证网关准确识别并透传模型不存在错误。",
	"S7-02a_nonexistent_model_sync":      "真实上游差异录制：请求不存在模型名时，直连 Worker 返回 404 错误而 sgl-router 直接转发返回 200，用于验证网关路由与错误透传。",
	"S7-02b_nonexistent_model_stream":    "真实上游差异录制：流式请求不存在模型名时，直连 Worker 返回 404 错误而 sgl-router 返回 200，用于验证流式错误边界处理。",
	"S7-04b_wrong_method_get":            "真实上游负例录制：向仅支持 POST 的接口发送 GET 请求，火山方舟真实返回 404（PathNotFound），用于验证网关对不同上游 404/405 差异的兼容。",
	"S7-05c_wrong_method_get":            "真实上游负例录制：向仅支持 POST 的接口发送 GET 请求，捕获上游 405 Method Not Allowed（含 Allow: POST）真实响应形态。",
}

// ChineseScenarioDescription generates a clear, self-explanatory Chinese description for any scenario.
func ChineseScenarioDescription(suite, proto, caseID, method, reqPath, wireFmt string, status, turnCount int) string {
	if desc, ok := chineseCaseDescriptions[caseID]; ok {
		if turnCount > 1 {
			return fmt.Sprintf("%s（实录共 %d 轮交互）", desc, turnCount)
		}
		return desc
	}
	title := ChineseScenarioTitle(caseID, wireFmt, status)
	suiteLabel := map[string]string{
		"sglang-router":  "SGLang Router",
		"sglang-worker":  "SGLang Worker",
		"volcengine-ark": "火山方舟 Volcengine Ark",
	}[suite]
	if suiteLabel == "" {
		suiteLabel = suite
	}
	protoLabel := map[string]string{
		ProtoChat:      "OpenAI Chat",
		ProtoResponses: "OpenAI Responses",
		ProtoMessage:   "Anthropic Messages",
		ProtoGemini:    "Google Gemini",
	}[proto]
	if protoLabel == "" {
		protoLabel = proto
	}
	fmtLabel := "同步 JSON"
	if wireFmt == "SSE" {
		fmtLabel = "流式 SSE"
	} else if wireFmt == "EMPTY" {
		fmtLabel = "空响应体"
	}
	if status >= 400 {
		return fmt.Sprintf("来自 %s 的真实负例实录（%s %s %s），验证「%s」场景下上游真实返回的 HTTP %d（%s）错误形态。", suiteLabel, protoLabel, method, reqPath, title, status, fmtLabel)
	}
	return fmt.Sprintf("来自 %s 的真实上游实录（%s %s %s），验证「%s」场景的 HTTP %d（%s）响应兼容性。", suiteLabel, protoLabel, method, reqPath, title, status, fmtLabel)
}

var chineseSSEFaultLabels = map[string]string{
	"sse_coalesced":           "多事件粘包与跨块截断",
	"sse_corrupt_chunk":       "流中途混入畸形 JSON 帧",
	"sse_crlf":                "标准 CRLF 双回车换行",
	"sse_eof_unterminated":    "末尾缺失空行直接 EOF",
	"sse_half_packet":         "固定 7 字节半包切分",
	"sse_keepalive_flood":     "高频穿插心跳注释帧",
	"sse_lines":               "按单行独立拆包发送",
	"sse_malformed_tool_json": "工具参数 JSON 半截截断",
	"sse_mid_error":           "流中途注入协议错误事件",
	"sse_missing_done":        "流关闭但缺失终止帧",
	"sse_missing_usage":       "流缺失末尾计费帧",
	"sse_mixed_eol":           "四种换行分隔符混用",
	"sse_out_of_order":        "终结帧后追加乱序尾包",
	"sse_oversized_event":     "流中途注入超大事件帧",
	"sse_stall":               "首包后流中途卡顿延迟",
	"sse_tcp_reset":           "流中途 TCP RST 强制断链",
	"sse_utf8_split":          "多字节中文/Emoji 跨包劈分",
	"stream_error":            "真实上游流中途报错",
	"sse_anomaly":             "SSE 流传输异常",
	"corrupt_json":            "响应畸形 JSON",
	"timeout_headers":         "响应头超时挂起",
	"prompt_too_long":         "上下文超限报错",
}

func hasHanRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// ChineseSSEFaultLabel translates an internal SSE fault key into a human-friendly Chinese label.
func ChineseSSEFaultLabel(faultKey string) string {
	key := strings.TrimSpace(faultKey)
	if key == "" {
		return ""
	}
	lower := strings.ToLower(key)
	if label, ok := chineseSSEFaultLabels[lower]; ok {
		return label
	}
	if hasHanRune(key) {
		return key
	}
	if strings.HasPrefix(lower, "http_") {
		return "HTTP 状态异常 (" + strings.TrimPrefix(lower, "http_") + ")"
	}
	return "SSE 传输异常 (" + key + ")"
}

// ProviderDisplayLabel returns a clear display label for a provider facet key.
func ProviderDisplayLabel(providerKey string) string {
	key := strings.TrimSpace(providerKey)
	switch strings.ToLower(key) {
	case "synthetic":
		return "内置故障注入"
	case "volcengine-ark", "volcengine_ark", "volcengine", "volcanoengine", "ark", "火山方舟", "方舟":
		return "火山方舟"
	default:
		return key
	}
}

var chineseCategoryLabels = map[string]string{
	CatBasic:            "基础对话",
	CatThinking:         "深度思考",
	CatTools:            "工具调用",
	CatLimitsStructured: "输出与结构化",
	CatCache:            "上下文缓存",
	CatMultimodal:       "多模态视觉",
	CatErrorsEdge:       "异常与负例",
	CatAuxiliary:        "辅助与扩展",
	CatSSEFaults:        "SSE 传输故障",
}

// ChineseCategoryLabel maps a canonical module category key to its concise Chinese label.
func ChineseCategoryLabel(cat string) string {
	key := strings.ToLower(strings.TrimSpace(cat))
	if label, ok := chineseCategoryLabels[key]; ok {
		return label
	}
	if key == "" {
		return "基础对话"
	}
	return cat
}

// VendorOnlyDisplayLabel maps a vendor_only key ("doubao", "sglang", etc.) to its Chinese badge label.
func VendorOnlyDisplayLabel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return ""
	case "doubao", "volcanoengine", "volcengine":
		return "豆包独有"
	case "sglang":
		return "SGLang 独有"
	default:
		return v + " 独有"
	}
}
