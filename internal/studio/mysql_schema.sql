-- Mock LLM Studio MySQL 8.0+ Schema
-- Compatible with MySQLRepository (internal/studio/repo_mysql.go).

CREATE TABLE IF NOT EXISTS studio_suites (
    id              VARCHAR(128) PRIMARY KEY,
    name            VARCHAR(255) NOT NULL,
    description     TEXT         NOT NULL,
    provider        VARCHAR(64)  NOT NULL DEFAULT '',
    builtin         TINYINT(1)   NOT NULL DEFAULT 0,
    created_at      VARCHAR(64)  NOT NULL,
    updated_at      VARCHAR(64)  NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS studio_scenarios (
    id                VARCHAR(255) PRIMARY KEY,
    seq_no            INT          NOT NULL,
    case_id           VARCHAR(191) NOT NULL DEFAULT '',
    name              VARCHAR(255) NOT NULL,
    description       TEXT         NOT NULL,
    note              TEXT         NOT NULL,
    negative_spec_json JSON        NULL,
    thinking_spec_json JSON        NULL,
    assertions_json   JSON         NULL,
    source_type       VARCHAR(32)  NOT NULL DEFAULT 'recorded',
    source_file       VARCHAR(255) NOT NULL DEFAULT '',
    suite             VARCHAR(128) NOT NULL DEFAULT 'custom',
    provider          VARCHAR(64)  NOT NULL DEFAULT 'custom',
    provider_variant  VARCHAR(128) NOT NULL DEFAULT '',
    protocol          VARCHAR(32)  NOT NULL DEFAULT 'chat',
    category          VARCHAR(64)  NOT NULL DEFAULT '',
    vendor_only       VARCHAR(32)  NOT NULL DEFAULT '',
    wire_format       VARCHAR(16)  NOT NULL DEFAULT 'JSON',
    model             VARCHAR(191) NOT NULL DEFAULT '',
    has_sse_fault     TINYINT(1)   NOT NULL DEFAULT 0,
    sse_fault_type    VARCHAR(64)  NOT NULL DEFAULT '',
    has_tools         TINYINT(1)   NOT NULL DEFAULT 0,
    tool_names_json   JSON         NULL,
    has_thinking      TINYINT(1)   NOT NULL DEFAULT 0,
    thinking_type     VARCHAR(64)  NOT NULL DEFAULT '',
    has_multimodal    TINYINT(1)   NOT NULL DEFAULT 0,
    tags_json         JSON         NULL,
    request_json      LONGTEXT     NOT NULL,
    response_json     LONGTEXT     NOT NULL,
    turns_json        LONGTEXT     NULL,
    turn_count        INT          NOT NULL DEFAULT 1,
    cassette_id       VARCHAR(255) NOT NULL DEFAULT '',
    cassette_case_id  VARCHAR(191) NOT NULL DEFAULT '',
    created_at        VARCHAR(64)  NOT NULL,
    updated_at        VARCHAR(64)  NOT NULL,
    INDEX idx_studio_scenarios_seq (seq_no),
    INDEX idx_studio_scenarios_provider_proto (provider, protocol),
    INDEX idx_studio_scenarios_suite (suite),
    INDEX idx_studio_scenarios_traits (has_sse_fault, has_tools, has_thinking, has_multimodal)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS studio_replay_runs (
    id               VARCHAR(128) PRIMARY KEY,
    suite            VARCHAR(128) NOT NULL DEFAULT '',
    target_base_url  VARCHAR(512) NOT NULL DEFAULT '',
    model_override   VARCHAR(191) NOT NULL DEFAULT '',
    protocol_filter  VARCHAR(32)  NOT NULL DEFAULT '',
    interval_ms      INT          NOT NULL DEFAULT 0,
    status           VARCHAR(32)  NOT NULL DEFAULT 'completed',
    total            INT          NOT NULL DEFAULT 0,
    passed           INT          NOT NULL DEFAULT 0,
    failed           INT          NOT NULL DEFAULT 0,
    duration_ms      DOUBLE       NOT NULL DEFAULT 0,
    started_at       VARCHAR(64)  NOT NULL,
    finished_at      VARCHAR(64)  NOT NULL DEFAULT '',
    payload_json     LONGTEXT     NOT NULL,
    INDEX idx_studio_replay_runs_started (started_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS studio_endpoints (
    id                    VARCHAR(128) PRIMARY KEY,
    name                  VARCHAR(255) NOT NULL,
    kind                  VARCHAR(32)  NOT NULL,
    provider              VARCHAR(64)  NOT NULL DEFAULT '',
    base_url              VARCHAR(512) NOT NULL,
    api_key               TEXT         NOT NULL,
    default_model         VARCHAR(191) NOT NULL DEFAULT '',
    path_mode             VARCHAR(32)  NOT NULL DEFAULT 'recorded',
    headers_json          JSON         NULL,
    is_default            TINYINT(1)   NOT NULL DEFAULT 0,
    last_check_status     VARCHAR(32)  NOT NULL DEFAULT '',
    last_check_latency_ms DOUBLE       NOT NULL DEFAULT 0,
    last_check_detail     VARCHAR(512) NOT NULL DEFAULT '',
    last_checked_at       VARCHAR(64)  NOT NULL DEFAULT '',
    created_at            VARCHAR(64)  NOT NULL,
    updated_at            VARCHAR(64)  NOT NULL,
    INDEX idx_studio_endpoints_kind (kind, is_default)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
