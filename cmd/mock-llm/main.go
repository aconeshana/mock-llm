package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	mockllm "gateway/mock-llm"
	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/studio"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "record-curl" {
		os.Exit(runRecordCurlSubcommand(os.Args[2:]))
	}

	addr := flag.String("addr", "127.0.0.1:18080", "listen address for Mock LLM HTTP server (use 127.0.0.1:0 for ephemeral port)")
	maxHistory := flag.Int("max-history", 500, "maximum captured requests retained in /__mock/requests")
	quiet := flag.Bool("quiet", false, "suppress per-request debug logging")
	cassettesDir := flag.String("cassettes-dir", "replay/cassettes", "directory storing recorded replayable cassette JSON files")
	upstreamConfig := flag.String("upstream-config", "record/upstream.local.json", "local upstream LLM configuration file for recording")
	cassetteID := flag.String("cassette", "", "optional cassette ID or suite directory to pre-load for replay on startup")
	matchMode := flag.String("match-mode", "", "optional replay match mode when -cassette is set: track or request")

	storageBackend := flag.String("storage", envOrDefault("MOCK_LLM_STORAGE", "file"), "Studio storage backend: file or mysql")
	dataDir := flag.String("data-dir", envOrDefault("MOCK_LLM_DATA_DIR", "data/studio"), "directory for Studio FileRepository storage")
	mysqlDriver := flag.String("mysql-driver", envOrDefault("MOCK_LLM_MYSQL_DRIVER", "mysql"), "database/sql driver name when -storage=mysql")
	mysqlDSN := flag.String("mysql-dsn", os.Getenv("MOCK_LLM_MYSQL_DSN"), "MySQL DSN when -storage=mysql")
	autoImport := flag.Bool("auto-import", true, "automatically bootstrap Studio JSON storage from replay/cassettes/ and built-in SSE faults when empty")
	webDistDir := flag.String("web-dir", "web/dist", "optional disk directory for Studio WebUI static files (falls back to embedded assets)")
	flag.Parse()

	logger := log.New(os.Stdout, "", log.LstdFlags|log.Lmicroseconds)
	srvHandler := server.NewWithOptions(*maxHistory, *quiet, logger, server.Options{
		CassettesDir:       *cassettesDir,
		UpstreamConfigPath: *upstreamConfig,
		InitialCassette:    *cassetteID,
		InitialMatchMode:   *matchMode,
	})
	srvHandler.SetOpenAPISpec(mockllm.ReplayOpenAPIYAML)
	srvHandler.SetRecordOpenAPISpec(mockllm.RecordOpenAPIYAML)

	ctx := context.Background()
	repo, err := studio.OpenRepository(ctx, studio.StorageConfig{
		Backend:      *storageBackend,
		DataDir:      *dataDir,
		CassettesDir: *cassettesDir,
		MySQLDriver:  *mysqlDriver,
		MySQLDSN:     *mysqlDSN,
	})
	if err != nil {
		logger.Fatalf("studio storage init failed: %v", err)
	}
	defer func() { _ = repo.Close() }()

	studioSvc := studio.NewService(repo, srvHandler, studio.ImportSources{
		CassettesDir:      *cassettesDir,
		ReplayOpenAPIYAML: mockllm.ReplayOpenAPIYAML,
	})

	if *autoImport {
		if cnt, err := repo.CountScenarios(ctx); err == nil && cnt == 0 {
			if report, impErr := studioSvc.ImportLegacy(ctx); impErr != nil {
				logger.Printf("[studio] auto-import warning: %v", impErr)
			} else {
				logger.Printf("[studio] auto-imported %d legacy scenarios across %d suites in %.1fms (backend=%s)",
					report.TotalImported, report.SuitesCreated, report.DurationMs, repo.BackendName())
			}
		}
	}

	srvHandler.SetStudioHandler(studio.NewHandler(studioSvc))
	if uiHandler := buildStaticUIHandler(*webDistDir); uiHandler != nil {
		srvHandler.SetStaticUIHandler(uiHandler)
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		logger.Fatalf("mock-llm listen failed on %s: %v", *addr, err)
	}
	actualAddr := ln.Addr().String()
	studioSvc.SetSelfBaseURL("http://" + actualAddr)

	httpSrv := &http.Server{
		Handler:           srvHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctxShut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctxShut)
	}()

	fmt.Fprintf(os.Stdout, "READY http://%s\n", actualAddr)
	fmt.Fprintf(os.Stdout, "Mock LLM Studio listening on http://%s (UI: /, Studio OpenAPI: /api/v1/openapi.json, storage=%s)\n",
		actualAddr, repo.BackendName())
	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
		logger.Fatalf("mock-llm server failed: %v", err)
	}
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func buildStaticUIHandler(diskDir string) http.Handler {
	if diskDir != "" {
		if info, err := os.Stat(filepath.Join(diskDir, "index.html")); err == nil && !info.IsDir() {
			fsHandler := http.FileServer(http.Dir(diskDir))
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rel := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
				if rel != "" && rel != "." {
					if st, err := os.Stat(filepath.Join(diskDir, rel)); err == nil && !st.IsDir() {
						fsHandler.ServeHTTP(w, r)
						return
					}
				}
				http.ServeFile(w, r, filepath.Join(diskDir, "index.html"))
			})
		}
	}
	return mockllm.EmbeddedWebUIHandler()
}
