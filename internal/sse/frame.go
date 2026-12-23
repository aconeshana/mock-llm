package sse

import (
	"bytes"
	"strings"
)

// Frame represents a single logical streaming event before wire serialization.
type Frame struct {
	Event   string `json:"Event,omitempty"`   // optional "event: <Event>" line (used by Anthropic & OpenAI Responses)
	Data    string `json:"Data"`              // raw payload after "data: "
	Comment string `json:"Comment,omitempty"` // optional ": <Comment>" keepalive line
	RawLine string `json:"RawLine,omitempty"` // optional raw unformatted bytes (for corrupt chunk injection)
	IsDone  bool   `json:"IsDone,omitempty"`  // marks terminal frame ([DONE], message_stop, response.completed, final Gemini chunk)
	IsUsage bool   `json:"IsUsage,omitempty"` // marks usage-bearing frame
}

// WireBytes encodes a single frame using standard LF delimiters.
func (f Frame) WireBytes() []byte {
	if f.RawLine != "" {
		return []byte(f.RawLine)
	}
	var buf bytes.Buffer
	if f.Comment != "" {
		buf.WriteString(": ")
		buf.WriteString(f.Comment)
		if f.Event == "" && f.Data == "" {
			buf.WriteString("\n\n")
			return buf.Bytes()
		}
		buf.WriteByte('\n')
	}
	if f.Event != "" {
		buf.WriteString("event: ")
		buf.WriteString(f.Event)
		buf.WriteByte('\n')
	}
	buf.WriteString("data: ")
	buf.WriteString(f.Data)
	buf.WriteString("\n\n")
	return buf.Bytes()
}

// RenderFrames encodes logical SSE frames with the configured EOL style and EOF policy.
// Returns both per-frame wire byte slices and their concatenation.
func RenderFrames(frames []Frame, cfg SliceConfig) (perFrame [][]byte, full []byte) {
	perFrame = make([][]byte, 0, len(frames))
	var buf bytes.Buffer
	mixedDelims := [][2]string{
		{"\n", "\n\n"},
		{"\r\n", "\r\n\r\n"},
		{"\n", "\n\r\n"},
		{"\r\n", "\r\n\n"},
	}

	for i, f := range frames {
		isLast := i == len(frames)-1
		lineEnd := "\n"
		eventDelim := "\n\n"
		switch cfg.EOL {
		case EOLCRLF:
			lineEnd = "\r\n"
			eventDelim = "\r\n\r\n"
		case EOLMixed:
			pair := mixedDelims[i%len(mixedDelims)]
			lineEnd = pair[0]
			eventDelim = pair[1]
		}
		if isLast && cfg.EOFUnterminated {
			eventDelim = ""
		}

		wire := renderSingleFrame(f, lineEnd, eventDelim)
		perFrame = append(perFrame, wire)
		buf.Write(wire)
	}
	return perFrame, buf.Bytes()
}

func renderSingleFrame(f Frame, lineEnd, eventDelim string) []byte {
	if f.RawLine != "" {
		// Normalize raw line endings to requested lineEnd / eventDelim when possible.
		raw := strings.ReplaceAll(f.RawLine, "\r\n", "\n")
		trimmed := strings.TrimRight(raw, "\r\n")
		var b bytes.Buffer
		b.WriteString(strings.ReplaceAll(trimmed, "\n", lineEnd))
		b.WriteString(eventDelim)
		return b.Bytes()
	}
	var b bytes.Buffer
	if f.Comment != "" {
		b.WriteString(": ")
		b.WriteString(f.Comment)
		if f.Event == "" && f.Data == "" {
			b.WriteString(eventDelim)
			return b.Bytes()
		}
		b.WriteString(lineEnd)
	}
	if f.Event != "" {
		b.WriteString("event: ")
		b.WriteString(f.Event)
		b.WriteString(lineEnd)
	}
	b.WriteString("data: ")
	b.WriteString(f.Data)
	b.WriteString(eventDelim)
	return b.Bytes()
}
