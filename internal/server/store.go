package server

import (
	"sync"

	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

// CapturedRequest records full wire evidence of an incoming LLM request for test assertions.
type CapturedRequest struct {
	Seq          int64               `json:"seq"`
	Timestamp    string              `json:"timestamp"`
	Method       string              `json:"method"`
	Path         string              `json:"path"`
	Query        string              `json:"query,omitempty"`
	Headers      map[string][]string `json:"headers"`
	Protocol     directive.Protocol  `json:"protocol"`
	Model        string              `json:"model"`
	Stream       bool                `json:"stream"`
	Scenarios    []string            `json:"scenarios"`
	Body         map[string]any      `json:"body,omitempty"`
	RawBody      string              `json:"raw_body,omitempty"`
	ResultStatus int                 `json:"result_status"`
	ResultNote   string              `json:"result_note"`
	StreamTrace  *sse.StreamTrace    `json:"stream_trace,omitempty"`
	DurationMs   float64             `json:"duration_ms"`
}

// QueuedFault represents a scenario scheduled via POST /__mock/scenarios for upcoming requests.
type QueuedFault struct {
	Scenario  string `json:"scenario"`
	Remaining int    `json:"times"`
}

type store struct {
	mu         sync.Mutex
	seq        int64
	maxHistory int
	history    []CapturedRequest
	queue      []QueuedFault
}

func newStore(maxHistory int) *store {
	if maxHistory <= 0 {
		maxHistory = 500
	}
	return &store{
		maxHistory: maxHistory,
		history:    make([]CapturedRequest, 0, 64),
	}
}

func (st *store) snapshot() []CapturedRequest {
	st.mu.Lock()
	defer st.mu.Unlock()
	items := make([]CapturedRequest, len(st.history))
	copy(items, st.history)
	return items
}

func (st *store) clear() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.history = st.history[:0]
	st.queue = st.queue[:0]
}

func (st *store) clearQueue() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.queue = st.queue[:0]
}

func (st *store) enqueue(qf QueuedFault) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.queue = append(st.queue, qf)
	return len(st.queue)
}

func (st *store) popScenario() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.queue) == 0 {
		return ""
	}
	sc := st.queue[0].Scenario
	st.queue[0].Remaining--
	if st.queue[0].Remaining <= 0 {
		st.queue = st.queue[1:]
	}
	return sc
}

func (st *store) appendRecord(rec CapturedRequest) int64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.seq++
	rec.Seq = st.seq
	if len(st.history) >= st.maxHistory {
		copy(st.history, st.history[1:])
		st.history[len(st.history)-1] = rec
	} else {
		st.history = append(st.history, rec)
	}
	return rec.Seq
}
