package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gateway/mock-llm/internal/studio"
)

func runRecordCurlSubcommand(args []string) int {
	fs := flag.NewFlagSet("record-curl", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	curlText := fs.String("curl", "", "raw curl command to parse and record")
	curlFile := fs.String("curl-file", "", "path to file containing raw curl command (use '-' for stdin)")
	suite := fs.String("suite", "", "target suite name under cassettes-dir (required unless --dry-run)")
	caseID := fs.String("case-id", "", "scenario case_id (optional)")
	category := fs.String("category", "", "module category (e.g. s1_basic, s2_thinking, s3_tools)")
	name := fs.String("name", "", "short human-readable scenario title (optional)")
	note := fs.String("note", "", "optional explanation/boundary note")
	provider := fs.String("provider", "", "provider override (auto-detected from curl if omitted)")
	cassettesDir := fs.String("cassettes-dir", "replay/cassettes", "SSOT cassettes directory")
	dataDir := fs.String("data-dir", envOrDefault("MOCK_LLM_DATA_DIR", "data/studio"), "Studio runtime metadata directory")
	dryRun := fs.Bool("dry-run", false, "parse and print sanitized request without calling upstream or writing files")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	rawCurl := strings.TrimSpace(*curlText)
	if rawCurl == "" && *curlFile != "" {
		var b []byte
		var err error
		if *curlFile == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(*curlFile)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: read curl input: %v\n", err)
			return 1
		}
		rawCurl = strings.TrimSpace(string(b))
	}
	if rawCurl == "" {
		fmt.Fprintln(os.Stderr, "error: provide --curl '<cmd>' or --curl-file <path|->")
		fs.Usage()
		return 2
	}

	parsed, err := studio.ParseCurlCommand(rawCurl)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: parse curl: %v\n", err)
		return 1
	}

	if *dryRun {
		safe := *parsed
		if safe.APIKey != "" {
			safe.APIKey = "[REDACTED]"
		}
		out, _ := json.MarshalIndent(safe, "", "  ")
		fmt.Println(string(out))
		return 0
	}

	if strings.TrimSpace(*suite) == "" {
		fmt.Fprintln(os.Stderr, "error: --suite is required (e.g. --suite openai or --suite volcengine-ark)")
		return 2
	}

	ctx := context.Background()
	repo, err := studio.OpenRepository(ctx, studio.StorageConfig{
		Backend:      "file",
		DataDir:      *dataDir,
		CassettesDir: *cassettesDir,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: open repository: %v\n", err)
		return 1
	}
	defer func() { _ = repo.Close() }()

	svc := studio.NewService(repo, nil, studio.ImportSources{
		CassettesDir: *cassettesDir,
	})

	req := studio.RecordExecuteRequest{
		CaseID:        strings.TrimSpace(*caseID),
		Name:          strings.TrimSpace(*name),
		Note:          strings.TrimSpace(*note),
		Suite:         strings.TrimSpace(*suite),
		Category:      strings.TrimSpace(*category),
		Provider:      strings.TrimSpace(*provider),
		Protocol:      parsed.Protocol,
		APIBaseURL:    parsed.APIBaseURL,
		APIKey:        parsed.APIKey,
		Model:         parsed.Model,
		Method:        parsed.Method,
		Path:          parsed.Path,
		Query:         parsed.Query,
		Headers:       parsed.Headers,
		RequestBody:   parsed.RequestBodyJSON,
		HasSSEFault:   parsed.HasSSEFault,
		SSEFaultType:  parsed.SSEFaultType,
		HasTools:      parsed.HasTools,
		HasThinking:   parsed.HasThinking,
		HasMultimodal: parsed.HasMultimodal,
	}
	if len(req.RequestBody) == 0 && strings.TrimSpace(parsed.RequestBody) != "" {
		req.RawRequestBody = parsed.RequestBody
	}
	if req.Provider == "" {
		req.Provider = parsed.Provider
	}

	saved, err := svc.ExecuteRecord(ctx, req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: record failed: %v\n", err)
		return 1
	}

	outPath := filepath.Join(*cassettesDir, saved.CassetteID+".json")
	fmt.Printf("OK recorded scenario\n")
	fmt.Printf("  id:          %s\n", saved.ID)
	fmt.Printf("  suite:       %s\n", saved.Suite)
	fmt.Printf("  protocol:    %s\n", saved.Protocol)
	fmt.Printf("  status:      %d (%s)\n", saved.Response.Status, saved.WireFormat)
	fmt.Printf("  file:        %s\n", outPath)
	fmt.Printf("\nNext step (contribute to community):\n")
	fmt.Printf("  git add %s && git commit -m \"feat(cassettes): add %s %s\"\n", outPath, saved.Suite, saved.CaseID)
	return 0
}
