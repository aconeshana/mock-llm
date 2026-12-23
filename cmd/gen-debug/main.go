package main

import (
	"fmt"
	"os"
	"path/filepath"

	"gateway/mock-llm/internal/spec"
)

func main() {
	// Clean any retired human-facing .http files (superseded by Mock LLM Studio WebUI).
	_ = os.RemoveAll(filepath.Join("replay", "http"))
	_ = os.Remove(filepath.Join("replay", "cases.http"))
	_ = os.Remove(filepath.Join("record", "cases.http"))

	if err := generateCurlSuite(
		filepath.Join("replay", "openapi.yaml"),
		filepath.Join("replay", "cases.sh"),
		false,
	); err != nil {
		fmt.Fprintf(os.Stderr, "generate replay cli suite: %v\n", err)
		os.Exit(1)
	}

	if err := generateCurlSuite(
		filepath.Join("record", "openapi.yaml"),
		filepath.Join("record", "cases.sh"),
		true,
	); err != nil {
		fmt.Fprintf(os.Stderr, "generate record cli suite: %v\n", err)
		os.Exit(1)
	}
}

func generateCurlSuite(specPath, shPath string, isRecord bool) error {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", specPath, err)
	}
	doc, err := spec.Parse(raw)
	if err != nil {
		return fmt.Errorf("parse %s: %w", specPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(shPath), 0o755); err != nil {
		return err
	}

	var shContent string
	if isRecord {
		shContent = spec.RenderRecordCurlScript(doc.Examples)
	} else {
		shContent = spec.RenderReplayCurlScript(doc.Examples)
	}

	if err := os.WriteFile(shPath, []byte(shContent), 0o755); err != nil {
		return fmt.Errorf("write %s: %w", shPath, err)
	}
	fmt.Printf("Generated %s from %s (%d operations, %d examples)\n",
		shPath, specPath, len(doc.Operations), len(doc.Examples))
	return nil
}
