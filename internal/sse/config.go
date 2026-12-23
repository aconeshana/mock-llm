package sse

import (
	"fmt"
	"strings"

	"gateway/mock-llm/internal/directive"
)

// EOLMode controls SSE line and event delimiter encoding on the wire.
type EOLMode string

const (
	EOLLF    EOLMode = "lf"
	EOLCRLF  EOLMode = "crlf"
	EOLMixed EOLMode = "mixed"
)

// SliceMode controls how wire bytes are fragmented into flushed HTTP chunks.
type SliceMode string

const (
	SliceFrame     SliceMode = "frame"
	SliceFixed     SliceMode = "fixed"
	SliceLines     SliceMode = "lines"
	SliceCoalesced SliceMode = "coalesced"
	SliceUTF8      SliceMode = "utf8"
)

// SliceConfig resolves the wire framing and transport chunking plan for one stream.
type SliceConfig struct {
	Mode            SliceMode `json:"slice_mode"`
	EOL             EOLMode   `json:"eol_mode"`
	EOFUnterminated bool      `json:"eof_unterminated,omitempty"`
	SplitBytes      int       `json:"split_bytes,omitempty"`
}

// StreamTrace records concrete chunk-level wire evidence for /__mock/requests.
type StreamTrace struct {
	SliceMode       SliceMode `json:"slice_mode"`
	EOLMode         EOLMode   `json:"eol_mode"`
	EOFUnterminated bool      `json:"eof_unterminated,omitempty"`
	WireBytes       int       `json:"wire_bytes"`
	ChunkCount      int       `json:"chunk_count"`
	ChunkSizes      []int     `json:"chunk_sizes,omitempty"`
	ChunkSizesTrunc bool      `json:"chunk_sizes_truncated,omitempty"`
}

// HasSlicingDirective reports whether the directive requests any non-default transport slicing or EOL mutation.
func HasSlicingDirective(d *directive.Directive) bool {
	cfg := ResolveConfig(d)
	return cfg.Mode != SliceFrame || cfg.EOL != EOLLF || cfg.EOFUnterminated || d.Has("sse_utf8_split")
}

// ResolveConfig resolves shortcut scenarios and explicit parameters into a normalized SliceConfig.
func ResolveConfig(d *directive.Directive) SliceConfig {
	cfg := SliceConfig{
		Mode: SliceFrame,
		EOL:  EOLLF,
	}

	// 1. Resolve EOL mode from shortcut scenarios or explicit eol= param.
	switch {
	case d.Has("sse_crlf"):
		cfg.EOL = EOLCRLF
	case d.Has("sse_mixed_eol"):
		cfg.EOL = EOLMixed
	}
	if rawEOL := strings.ToLower(strings.TrimSpace(d.Params["eol"])); rawEOL != "" {
		switch EOLMode(rawEOL) {
		case EOLLF, EOLCRLF, EOLMixed:
			cfg.EOL = EOLMode(rawEOL)
		}
	}

	// 2. Resolve EOF unterminated tail (no trailing blank line on last frame).
	if d.Has("sse_eof_unterminated") || strings.EqualFold(d.Params["no_trailing_blank"], "true") {
		cfg.EOFUnterminated = true
	}

	// 3. Resolve slice mode from shortcut scenarios first, then explicit slice_mode= override.
	switch {
	case d.Has("sse_lines"):
		cfg.Mode = SliceLines
	case d.Has("sse_coalesced"):
		cfg.Mode = SliceCoalesced
	case d.Has("sse_utf8_split"):
		cfg.Mode = SliceUTF8
	case d.Has("sse_half_packet"):
		cfg.Mode = SliceFixed
	}

	if rawMode := strings.ToLower(strings.TrimSpace(d.Params["slice_mode"])); rawMode != "" {
		switch SliceMode(rawMode) {
		case SliceFrame, SliceFixed, SliceLines, SliceCoalesced, SliceUTF8:
			cfg.Mode = SliceMode(rawMode)
		}
	}

	// Parameter-inferred mode upgrade when caller omits shortcut name.
	if cfg.Mode == SliceFrame {
		if _, ok := d.Params["split_bytes"]; ok {
			cfg.Mode = SliceFixed
		}
	}

	// 4. Resolve mode-specific parameters.
	if cfg.Mode == SliceFixed {
		step := d.IntParam("split_bytes", 7)
		if step < 1 {
			step = 7
		}
		cfg.SplitBytes = step
	}

	return cfg
}

// BuildTrace constructs a bounded diagnostic summary of the emitted chunks.
func BuildTrace(cfg SliceConfig, wireBytes int, emittedSizes []int) *StreamTrace {
	const maxLoggedChunks = 64
	trace := &StreamTrace{
		SliceMode:       cfg.Mode,
		EOLMode:         cfg.EOL,
		EOFUnterminated: cfg.EOFUnterminated,
		WireBytes:       wireBytes,
		ChunkCount:      len(emittedSizes),
	}
	if len(emittedSizes) > maxLoggedChunks {
		trace.ChunkSizes = append([]int(nil), emittedSizes[:maxLoggedChunks]...)
		trace.ChunkSizesTrunc = true
	} else {
		trace.ChunkSizes = append([]int(nil), emittedSizes...)
	}
	return trace
}

// FormatSummary formats a compact single-line representation for request logs.
func FormatSummary(t *StreamTrace) string {
	if t == nil {
		return ""
	}
	return fmt.Sprintf("slice=%s eol=%s eof_unterm=%v chunks=%d bytes=%d",
		t.SliceMode, t.EOLMode, t.EOFUnterminated, t.ChunkCount, t.WireBytes)
}
