package sse

import (
	"unicode/utf8"
)

// SliceWireBytes partitions a stream (per-frame slices + concatenated bytes) into transport chunks.
func SliceWireBytes(perFrame [][]byte, full []byte, cfg SliceConfig) [][]byte {
	if len(full) == 0 {
		return nil
	}

	switch cfg.Mode {
	case SliceFrame:
		out := make([][]byte, 0, len(perFrame))
		for _, f := range perFrame {
			if len(f) > 0 {
				out = append(out, f)
			}
		}
		return out

	case SliceFixed:
		step := cfg.SplitBytes
		if step < 1 {
			step = 7
		}
		return sliceFixed(full, step)

	case SliceLines:
		return sliceByLines(full)

	case SliceCoalesced:
		return sliceCoalesced(perFrame, full)

	case SliceUTF8:
		return sliceAtUTF8Boundaries(full)

	default:
		return perFrame
	}
}

func sliceFixed(raw []byte, step int) [][]byte {
	out := make([][]byte, 0, (len(raw)+step-1)/step)
	for off := 0; off < len(raw); off += step {
		end := off + step
		if end > len(raw) {
			end = len(raw)
		}
		out = append(out, raw[off:end])
	}
	return out
}

func sliceByLines(raw []byte) [][]byte {
	var out [][]byte
	start := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\r' {
			if i+1 < len(raw) && raw[i+1] == '\n' {
				i++
			}
			out = append(out, raw[start:i+1])
			start = i + 1
		} else if raw[i] == '\n' {
			out = append(out, raw[start:i+1])
			start = i + 1
		}
	}
	if start < len(raw) {
		out = append(out, raw[start:])
	}
	return out
}

// sliceCoalesced emulates real-world proxy/TCP coalescing:
// combines multiple events into one chunk AND splits an event mid-token across chunks.
func sliceCoalesced(perFrame [][]byte, full []byte) [][]byte {
	if len(perFrame) < 2 {
		return sliceFixed(full, max(1, len(full)/2))
	}
	// Chunk 1: frame 0 + first half of frame 1 (coalesced + mid-event split)
	// Chunk 2: second half of frame 1 + frame 2 (if present)
	// Remaining frames coalesced in pairs.
	var out [][]byte
	f0 := perFrame[0]
	f1 := perFrame[1]
	split := len(f1) / 2
	if split < 1 {
		split = 1
	}
	if split >= len(f1) {
		out = append(out, append(append([]byte(nil), f0...), f1...))
	} else {
		c1 := make([]byte, 0, len(f0)+split)
		c1 = append(c1, f0...)
		c1 = append(c1, f1[:split]...)
		out = append(out, c1)

		c2 := append([]byte(nil), f1[split:]...)
		startIdx := 2
		if len(perFrame) > 2 {
			c2 = append(c2, perFrame[2]...)
			startIdx = 3
		}
		out = append(out, c2)

		for i := startIdx; i < len(perFrame); i += 2 {
			chunk := append([]byte(nil), perFrame[i]...)
			if i+1 < len(perFrame) {
				chunk = append(chunk, perFrame[i+1]...)
			}
			out = append(out, chunk)
		}
		return out
	}
	for i := 2; i < len(perFrame); i += 2 {
		chunk := append([]byte(nil), perFrame[i]...)
		if i+1 < len(perFrame) {
			chunk = append(chunk, perFrame[i+1]...)
		}
		out = append(out, chunk)
	}
	return out
}

// sliceAtUTF8Boundaries splits across multi-byte UTF-8 runes (3-byte CJK, 4-byte Emoji)
// to emulate real-world TCP/MTU packet fragmentation breaking multi-byte characters across chunks.
func sliceAtUTF8Boundaries(raw []byte) [][]byte {
	cuts := make(map[int]struct{})
	n := len(raw)

	for i := 0; i < n; {
		if raw[i] < utf8.RuneSelf {
			i++
			continue
		}
		_, size := utf8.DecodeRune(raw[i:])
		if size > 1 {
			for k := 1; k < size && i+k < n; k++ {
				cuts[i+k] = struct{}{}
			}
			i += size
		} else {
			i++
		}
	}

	var out [][]byte
	start := 0
	for i := 1; i < n; i++ {
		if _, ok := cuts[i]; ok {
			out = append(out, raw[start:i])
			start = i
		}
	}
	if start < n {
		out = append(out, raw[start:])
	}
	if len(out) == 0 {
		return [][]byte{raw}
	}
	return out
}
