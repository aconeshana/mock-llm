package spec

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// PathOperation represents one HTTP method + path declared under `paths:` in an OpenAPI 3.1.0 file.
type PathOperation struct {
	Method      string
	Path        string
	OperationID string
	Summary     string
}

// Document holds parsed paths, schema enums, and concrete examples from replay/openapi.yaml or record/openapi.yaml.
// Parsed without third-party dependencies so mock-llm remains strictly zero-dependency.
type Document struct {
	Operations      []PathOperation
	Scenarios       []string
	SliceModes      []string
	EOLModes        []string
	RecordProtocols []string
	RecordFormats   []string
	Examples        []CaseExample
}

// CaseExample represents one entry under components.examples in replay/openapi.yaml or record/openapi.yaml.
type CaseExample struct {
	ID             string
	Summary        string
	Description    string
	Method         string
	Endpoint       string
	Headers        map[string]string
	Scenario       string
	Category       string
	Cassette       string
	RawChunked     bool
	ExpectedStatus int
	Expected       string
	AssertHeader   string
	AssertContains string
	RecordTarget   string
	RecordProtocol string
	RecordFormat   string
	RecordCassette string
	ValueJSON      string
}

var httpMethods = map[string]bool{
	"get": true, "post": true, "put": true, "delete": true, "patch": true,
}

// Parse extracts `paths:`, schema enums, and `components.examples` from an OpenAPI 3.1.0 YAML document.
func Parse(raw []byte) (*Document, error) {
	doc := &Document{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	topSection := "" // "paths", "components", etc.
	currentPath := ""
	var currentOp *PathOperation

	compSection := "" // "schemas", "examples"
	currentSchema := ""
	inEnum := false
	var currentEx *CaseExample
	lineNo := 0

	flushOp := func() {
		if currentOp != nil {
			doc.Operations = append(doc.Operations, *currentOp)
			currentOp = nil
		}
	}

	flushExample := func() error {
		if currentEx == nil {
			return nil
		}
		if currentEx.Method == "" {
			currentEx.Method = "POST"
		}
		if strings.TrimSpace(currentEx.ValueJSON) != "" && !json.Valid([]byte(currentEx.ValueJSON)) {
			return fmt.Errorf("example %q has invalid JSON value: %s", currentEx.ID, currentEx.ValueJSON)
		}
		doc.Examples = append(doc.Examples, *currentEx)
		currentEx = nil
		return nil
	}

	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := countLeadingSpaces(line)

		if indent == 0 {
			flushOp()
			if err := flushExample(); err != nil {
				return nil, err
			}
			topSection = strings.TrimSuffix(trimmed, ":")
			currentPath = ""
			compSection = ""
			currentSchema = ""
			inEnum = false
			continue
		}

		if topSection == "paths" {
			if indent == 2 && strings.HasPrefix(trimmed, "/") && strings.HasSuffix(trimmed, ":") {
				flushOp()
				currentPath = strings.TrimSuffix(trimmed, ":")
				continue
			}
			if indent == 4 && currentPath != "" && strings.HasSuffix(trimmed, ":") {
				m := strings.TrimSuffix(trimmed, ":")
				if httpMethods[m] {
					flushOp()
					currentOp = &PathOperation{
						Method: strings.ToUpper(m),
						Path:   currentPath,
					}
				}
				continue
			}
			if indent == 6 && currentOp != nil {
				k, v, ok := strings.Cut(trimmed, ":")
				if ok {
					v = unquoteYAML(strings.TrimSpace(v))
					switch k {
					case "operationId":
						currentOp.OperationID = v
					case "summary":
						currentOp.Summary = v
					}
				}
			}
			continue
		}

		if topSection != "components" {
			continue
		}

		if indent == 2 {
			if err := flushExample(); err != nil {
				return nil, err
			}
			currentSchema = ""
			inEnum = false
			switch trimmed {
			case "schemas:":
				compSection = "schemas"
			case "examples:":
				compSection = "examples"
			default:
				if compSection != "" && !strings.HasPrefix(trimmed, "-") {
					compSection = ""
				}
			}
			continue
		}

		if compSection == "schemas" {
			if indent == 4 && strings.HasSuffix(trimmed, ":") {
				currentSchema = strings.TrimSuffix(trimmed, ":")
				inEnum = false
				continue
			}
			if indent == 6 {
				inEnum = trimmed == "enum:"
				continue
			}
			if indent == 8 && inEnum && strings.HasPrefix(trimmed, "- ") {
				item := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
				switch currentSchema {
				case "MockScenario":
					doc.Scenarios = append(doc.Scenarios, item)
				case "SliceMode":
					doc.SliceModes = append(doc.SliceModes, item)
				case "EOLMode":
					doc.EOLModes = append(doc.EOLModes, item)
				case "RecordProtocol":
					doc.RecordProtocols = append(doc.RecordProtocols, item)
				case "RecordFormat":
					doc.RecordFormats = append(doc.RecordFormats, item)
				}
			}
			continue
		}

		if compSection == "examples" {
			if indent == 4 && strings.HasSuffix(trimmed, ":") {
				if err := flushExample(); err != nil {
					return nil, err
				}
				currentEx = &CaseExample{
					ID:     strings.TrimSuffix(trimmed, ":"),
					Method: "POST",
				}
				continue
			}
			if indent == 6 && currentEx != nil {
				key, val, ok := strings.Cut(trimmed, ":")
				if !ok {
					return nil, fmt.Errorf("openapi.yaml:%d: expected key: value inside example %q", lineNo, currentEx.ID)
				}
				val = strings.TrimSpace(val)
				switch key {
				case "summary":
					currentEx.Summary = unquoteYAML(val)
				case "description":
					currentEx.Description = unquoteYAML(val)
				case "x-mock-method":
					currentEx.Method = strings.ToUpper(unquoteYAML(val))
				case "x-mock-endpoint":
					currentEx.Endpoint = unquoteYAML(val)
				case "x-mock-headers":
					hdrs := make(map[string]string)
					if err := json.Unmarshal([]byte(val), &hdrs); err != nil {
						return nil, fmt.Errorf("openapi.yaml:%d: invalid x-mock-headers JSON in %q: %w", lineNo, currentEx.ID, err)
					}
					currentEx.Headers = hdrs
				case "x-mock-scenario":
					currentEx.Scenario = unquoteYAML(val)
				case "x-mock-category":
					currentEx.Category = unquoteYAML(val)
				case "x-mock-cassette":
					currentEx.Cassette = unquoteYAML(val)
				case "x-mock-raw-chunked":
					currentEx.RawChunked = val == "true"
				case "x-mock-expected-status":
					n, err := strconv.Atoi(val)
					if err != nil {
						return nil, fmt.Errorf("openapi.yaml:%d: invalid x-mock-expected-status %q: %w", lineNo, val, err)
					}
					currentEx.ExpectedStatus = n
				case "x-mock-expected":
					currentEx.Expected = unquoteYAML(val)
				case "x-mock-assert-header":
					currentEx.AssertHeader = unquoteYAML(val)
				case "x-mock-assert-contains":
					currentEx.AssertContains = unquoteYAML(val)
				case "x-record-target":
					currentEx.RecordTarget = unquoteYAML(val)
				case "x-record-protocol":
					currentEx.RecordProtocol = unquoteYAML(val)
				case "x-record-format":
					currentEx.RecordFormat = unquoteYAML(val)
				case "x-record-cassette":
					currentEx.RecordCassette = unquoteYAML(val)
				case "value":
					currentEx.ValueJSON = val
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	flushOp()
	if err := flushExample(); err != nil {
		return nil, err
	}
	return doc, nil
}

// RenderReplayCurlScript generates replay/cases.sh from replay/openapi.yaml, including
// suite-level cassette load/reset/replay helpers so cases.sh never bloats with raw fixtures.
func RenderReplayCurlScript(examples []CaseExample) string {
	return renderCurlScript("replay/openapi.yaml", "./replay/cases.sh", examples, true)
}

// RenderRecordCurlScript generates record/cases.sh from record/openapi.yaml.
func RenderRecordCurlScript(examples []CaseExample) string {
	return renderCurlScript("record/openapi.yaml", "./record/cases.sh", examples, false)
}

func renderCurlScript(sourceSpec, scriptPath string, examples []CaseExample, includeReplaySuiteCmds bool) string {
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\n")
	fmt.Fprintf(&b, "# Code generated from %s by cmd/gen-debug. DO NOT EDIT.\n", sourceSpec)
	b.WriteString("# Run `make gen` after modifying OpenAPI specs.\n")
	b.WriteString("set -euo pipefail\n\n")
	b.WriteString("BASE_URL=\"${BASE_URL:-http://127.0.0.1:18080}\"\n\n")
	b.WriteString("usage() {\n  cat <<'EOF'\n")
	fmt.Fprintf(&b, "Usage: %s <command> [args...]\n\n", scriptPath)
	b.WriteString("Commands:\n")
	fmt.Fprintf(&b, "  list                     列出所有从 %s 生成的用例\n", sourceSpec)
	b.WriteString("  show <case_id>           打印可直接复制的 curl 命令\n")
	b.WriteString("  run  <case_id>           使用 curl -sS -i -N 执行用例\n")
	b.WriteString("  raw  <case_id>           使用 curl -sS -i -N --raw 查看原始 HTTP chunked 边界\n")
	if includeReplaySuiteCmds {
		b.WriteString("  suites                   列出 replay/cassettes/ 下的全部已沉淀磁带套件\n")
		b.WriteString("  load <suite|cassette>    加载整套实录（如 sglang-router / sglang-worker）或单盒磁带\n")
		b.WriteString("  replay <cassette> [case] 按磁带 ID 与可选 case_id 无状态回放单条实录\n")
		b.WriteString("  reset                    卸载当前激活磁带，恢复无状态合成模式\n")
	}
	b.WriteString("  trace                    查看最近一次请求的 /__mock/requests?last=1\n")
	b.WriteString("EOF\n}\n\n")

	b.WriteString("list_cases() {\n")
	b.WriteString("  printf '%-34s %-8s %-38s %s\\n' 'CASE_ID' 'METHOD' 'ENDPOINT' 'SUMMARY'\n")
	b.WriteString("  printf '%-34s %-8s %-38s %s\\n' '-------' '------' '--------' '-------'\n")
	for _, ex := range examples {
		fmt.Fprintf(&b, "  printf '%%-34s %%-8s %%-38s %%s\\n' %s %s %s %s\n",
			shellSingleQuote(ex.ID),
			shellSingleQuote(ex.Method),
			shellSingleQuote(ex.Endpoint),
			shellSingleQuote(ex.Summary),
		)
	}
	b.WriteString("}\n\n")

	if includeReplaySuiteCmds {
		b.WriteString("replay_cassette() {\n")
		b.WriteString("  local cas=\"$1\"\n")
		b.WriteString("  local case_id=\"${2:-}\"\n")
		b.WriteString("  local ep=\"/v1/chat/completions\"\n")
		b.WriteString("  case \"$cas\" in\n")
		b.WriteString("    *responses*) ep=\"/v1/responses\" ;;\n")
		b.WriteString("    *anthropic*|*poco*) ep=\"/v1/messages\" ;;\n")
		b.WriteString("    *auxiliary*) ep=\"/v1/models\" ;;\n")
		b.WriteString("  esac\n")
		b.WriteString("  local hdrs=(-H \"X-Mock-Replay-Cassette: ${cas}\")\n")
		b.WriteString("  if [[ -n \"$case_id\" ]]; then hdrs+=(-H \"X-Mock-Replay-Case: ${case_id}\"); fi\n")
		b.WriteString("  if [[ \"$ep\" == \"/v1/models\" ]]; then\n")
		b.WriteString("    curl -sS -i \"${BASE_URL}${ep}\" \"${hdrs[@]}\"\n")
		b.WriteString("  else\n")
		b.WriteString("    curl -sS -i -N -X POST \"${BASE_URL}${ep}\" -H 'Content-Type: application/json' \"${hdrs[@]}\" -d '{\"model\":\"DeepSeek-V4-Flash-Vision-Exp\",\"stream\":true,\"messages\":[{\"role\":\"user\",\"content\":\"replay\"}],\"input\":\"replay\"}'\n")
		b.WriteString("  fi\n")
		b.WriteString("  echo\n}\n\n")
	}

	b.WriteString("run_case() {\n")
	b.WriteString("  local mode=\"$1\"\n  local id=\"$2\"\n")
	b.WriteString("  local flags=(-sS -i -N)\n")
	b.WriteString("  if [[ \"$mode\" == \"raw\" ]]; then flags+=(--raw); fi\n")
	b.WriteString("  case \"$id\" in\n")
	for _, ex := range examples {
		fmt.Fprintf(&b, "    %s)\n", ex.ID)
		var hdrFlags strings.Builder
		if ex.Method == "POST" || ex.Method == "PUT" {
			hdrFlags.WriteString(" -H 'Content-Type: application/json'")
		}
		for _, hk := range sortedHeaderKeys(ex.Headers) {
			fmt.Fprintf(&hdrFlags, " -H %s", shellSingleQuote(hk+": "+ex.Headers[hk]))
		}
		bodyArg := ""
		if strings.TrimSpace(ex.ValueJSON) != "" {
			bodyArg = " -d " + shellSingleQuote(ex.ValueJSON)
		}
		curlLine := fmt.Sprintf("curl \"${flags[@]}\" -X %s \"${BASE_URL}%s\"%s%s", ex.Method, ex.Endpoint, hdrFlags.String(), bodyArg)
		b.WriteString("      if [[ \"$mode\" == \"show\" ]]; then\n")
		fmt.Fprintf(&b, "        echo %s\n", shellSingleQuote("# "+ex.Summary))
		fmt.Fprintf(&b, "        echo %s\n", shellSingleQuote(strings.ReplaceAll(curlLine, "\"${flags[@]}\"", "-sS -i -N")))
		b.WriteString("      else\n")
		fmt.Fprintf(&b, "        echo %s >&2\n", shellSingleQuote("==> ["+ex.ID+"] "+ex.Summary))
		fmt.Fprintf(&b, "        %s\n        echo\n", curlLine)
		b.WriteString("      fi\n      ;;\n")
	}
	b.WriteString("    *)\n      echo \"Unknown case: $id\" >&2; exit 1 ;;\n  esac\n}\n\n")

	b.WriteString("cmd=\"${1:-help}\"\n")
	b.WriteString("case \"$cmd\" in\n")
	b.WriteString("  list)  list_cases ;;\n")
	b.WriteString("  trace) curl -sS \"${BASE_URL}/__mock/requests?last=1\"; echo ;;\n")
	if includeReplaySuiteCmds {
		b.WriteString("  suites) curl -sS \"${BASE_URL}/__mock/replay/cassettes\"; echo ;;\n")
		b.WriteString("  load)  curl -sS -i -X POST \"${BASE_URL}/__mock/replay/load\" -H 'Content-Type: application/json' -d \"{\\\"cassette\\\":\\\"${2:?missing suite or cassette}\\\"}\"; echo ;;\n")
		b.WriteString("  replay) replay_cassette \"${2:?missing cassette_id}\" \"${3:-}\" ;;\n")
		b.WriteString("  reset) curl -sS -i -X POST \"${BASE_URL}/__mock/replay/reset\" -H 'Content-Type: application/json' -d '{}'; echo ;;\n")
	}
	b.WriteString("  show|run|raw) run_case \"$cmd\" \"${2:?missing case_id}\" ;;\n")
	b.WriteString("  *) usage ;;\n")
	b.WriteString("esac\n")
	return b.String()
}

func sortedHeaderKeys(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func countLeadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
