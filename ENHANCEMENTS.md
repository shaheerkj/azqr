# Azure Quick Review (azqr) — Enhancement Roadmap

> **Purpose**: This document catalogs all identified improvements, new features, and fixes for the azqr fork at `github.com/shaheerkj/azqr`. Each section describes the current state, what's missing, and actionable items. Designed to be read by Copilot or any contributor as a self-contained context document.

---

## Table of Contents

1. [Web Viewer & Frontend](#1-web-viewer--frontend)
2. [Security](#2-security)
3. [Pipeline & Scan Engine](#3-pipeline--scan-engine)
4. [Renderers & Output Formats](#4-renderers--output-formats)
5. [Plugin System](#5-plugin-system)
6. [MCP Server](#6-mcp-server)
7. [CLI & Commands](#7-cli--commands)
8. [Graph Scanner](#8-graph-scanner)
9. [Models & Data Layer](#9-models--data-layer)
10. [Testing](#10-testing)
11. [CI/CD & DevOps](#11-cicd--devops)
12. [Code Quality & Typos](#12-code-quality--typos)
13. [Docker & Deployment](#13-docker--deployment)

---

## 1. Web Viewer & Frontend

**Files**: `internal/viewer/`, `internal/viewer/static/`, `cmd/azqr/commands/serve.go`, `cmd/azqr/commands/show.go`

### Current State
- Two modes: **show** (read-only dashboard from an existing report file) and **serve** (live web app with credential input, subscription discovery, scan triggering, and result viewing).
- Frontend is vanilla JS + Bootstrap 5, embedded via `//go:embed static/*`.
- API routes: `/api/datasets`, `/api/summary`, `/api/analytics`, `/api/plugins`, `/api/plugin/{name}`, `/api/data/{dataset}`, `/api/credentials`, `/api/subscriptions`, `/api/scan`, `/api/scan/status`.
- `ScanManager` in `scan_handler.go` manages credentials, scan state (idle/running/completed/failed), and the in-memory `DataStore`.

### Enhancements

#### 1.1 Real-time scan progress via WebSocket
- **Current**: Frontend polls `GET /api/scan/status` every 2 seconds.
- **Improve**: Add a WebSocket endpoint (`/ws/scan`) that pushes stage-level progress (e.g., "Running Advisor scan...", "Defender scan complete 4/15"). This requires adding a progress callback to the pipeline's `Stage.Execute()` signature or a channel-based observer.
- **Where to change**: `internal/pipeline/pipeline.go` (add progress callback), `internal/viewer/scan_handler.go` (WebSocket handler), `internal/viewer/static/app.js` (WebSocket client).

#### 1.2 Export from viewer
- **Current**: Scan results are only viewable in the browser. No way to download Excel/JSON/CSV from the web UI.
- **Improve**: Add API endpoint `GET /api/export?format=xlsx|json|csv` that triggers the existing renderers and returns the file as a download. The renderers already exist in `internal/renderers/`.
- **Where to change**: `internal/viewer/server.go` (new route), `internal/viewer/scan_handler.go` (export handler using `ReportData`).

#### 1.3 Dark mode toggle
- **Current**: Light-only Bootstrap 5 theme.
- **Improve**: Add `data-bs-theme="dark"` toggle on `<html>` element. Store preference in `localStorage`. Bootstrap 5.3+ supports this natively.
- **Where to change**: `internal/viewer/static/index.html`, `internal/viewer/static/app.js`, `internal/viewer/static/styles.css`.

#### 1.4 Scan history
- **Current**: Only the latest scan result is held in memory. Previous scans are lost.
- **Improve**: Keep an in-memory ring buffer (last N scans) or persist to a temp directory. Allow the user to switch between scan results in the dashboard.
- **Where to change**: `internal/viewer/scan_handler.go` (`ScanManager` to hold a slice of `DataStore`).

#### 1.5 Direct data passing (performance)
- **Current**: `RunScan()` serializes `ReportData` to JSON via `jsonrenderer.CreateJsonOutput()`, then `LoadDataStoreFromJSON()` deserializes it back. This is wasteful.
- **Improve**: Create a `LoadDataStoreFromReportData(rd *renderers.ReportData) *DataStore` function that converts directly without the JSON round-trip.
- **Where to change**: `internal/viewer/scan_handler.go`, possibly new function in `internal/viewer/datastore.go`.

#### 1.6 Table pagination
- **Current**: All rows are rendered at once in the DOM. Large datasets (10k+ rows) cause browser lag.
- **Improve**: Implement virtual scrolling or server-side pagination (`/api/data/{dataset}?page=1&pageSize=100`). The DataStore already supports filtering; adding `offset`/`limit` parameters is straightforward.
- **Where to change**: `internal/viewer/server.go` (pagination params), `internal/viewer/static/app.js` (paginated rendering).

#### 1.7 Session timeout / logout
- **Current**: Once credentials are set, they live in memory indefinitely until the process dies. No logout button.
- **Improve**: Add `DELETE /api/credentials` to clear credentials. Add inactivity timeout (e.g., 30 minutes). Add a "Disconnect" button in the UI next to the nav.
- **Where to change**: `internal/viewer/scan_handler.go`, `internal/viewer/static/app.js`.

---

## 2. Security

### Current State
- Viewer runs on plain HTTP (localhost).
- `POST /api/credentials` accepts `clientSecret` in JSON body over HTTP.
- No CSRF protection on mutation endpoints.
- No authentication or authorization on the viewer or MCP HTTP server.
- `escapeHTML()` is used consistently in the frontend (good).
- `ReadHeaderTimeout` is set on HTTP servers (good).

### Enhancements

#### 2.1 TLS support for serve/show commands
- **Improve**: Add `--tls-cert` and `--tls-key` flags to `serve` and `show` commands. Use `srv.ListenAndServeTLS()` when provided. When running with credentials over the network, TLS should be enforced.
- **Where to change**: `cmd/azqr/commands/serve.go`, `cmd/azqr/commands/show.go`, `internal/viewer/server.go`.

#### 2.2 CSRF protection
- **Improve**: Require `Content-Type: application/json` header on ALL POST endpoints (simple check that blocks form-based CSRF). Optionally add a CSRF token flow.
- **Where to change**: `internal/viewer/scan_handler.go` (`RegisterScanRoutes`), `internal/viewer/server.go`.

#### 2.3 Authentication for live mode
- **Improve**: Add optional bearer token or basic auth for the viewer in live mode (`--auth-token` flag). This prevents other processes on the machine from accessing the scan API.
- **Where to change**: `cmd/azqr/commands/serve.go`, `internal/viewer/server.go` (middleware).

#### 2.4 MCP HTTP server authentication
- **Current**: The MCP server in HTTP/SSE mode has no authentication at all.
- **Improve**: Add API key authentication via `--api-key` flag. Validate on every request.
- **Where to change**: `internal/mcpserver/server.go`.

#### 2.5 Replace `log.Fatal()` across codebase
- **Current**: Many places use `log.Fatal()` which calls `os.Exit(1)` and kills the process without cleanup. This is dangerous in serve mode — a single scan error kills the web server.
- **Improve**: Replace all `log.Fatal()` in non-`main` packages with returned errors. The pipeline, scanners, and graph client are the worst offenders.
- **Files affected**: `internal/graph/graph.go`, `internal/pipeline/stage_*.go`, `internal/scanners/*.go`, `internal/mcpserver/tool_scan.go`.

#### 2.6 HTTP server timeouts
- **Current**: `ReadHeaderTimeout` is set (10s), but `WriteTimeout` and `IdleTimeout` are not.
- **Improve**: Set `WriteTimeout: 300 * time.Second` (large for scan exports) and `IdleTimeout: 120 * time.Second`.
- **Where to change**: `internal/viewer/server.go` (`StartServer`, `StartLiveServer`).

---

## 3. Pipeline & Scan Engine

**Files**: `internal/pipeline/`

### Current State
- 15 sequential stages with a `Stage` interface (`Name()`, `Execute()`, `Skip()`).
- Fluent `ScanPipelineBuilder` with `BuildDefault()` and `BuildPluginOnly()`.
- Graph Scan uses 10 concurrent workers. Cost stage uses worker pool per subscription.
- Stages can be individually enabled/disabled via `StageConfigs`.

### Enhancements

#### 3.1 Parallel independent stages
- **Current**: All 15 stages run sequentially. Advisor, Defender, Defender Recommendations, Azure Policy, and Arc SQL are independent of each other.
- **Improve**: Add a `ParallelStage` wrapper that runs multiple stages concurrently and merges results. Group: `[Advisor, Defender, DefenderRecommendations, AzurePolicy, ArcSQL]` into one parallel block.
- **Where to change**: `internal/pipeline/pipeline.go` (new `ParallelStage` type), `internal/pipeline/builder.go`.

#### 3.2 Progress callback / observer
- **Current**: No way for external consumers (web viewer, MCP) to observe stage progress.
- **Improve**: Add a `ProgressFunc func(stageName string, message string)` field to `ScanParams` or `Pipeline`. Each stage calls it before and after execution. The viewer's `ScanManager` hooks into this to update `ScanStatus.Message` in real-time.
- **Where to change**: `internal/models/scan_params.go`, `internal/pipeline/pipeline.go`, `internal/pipeline/stage_*.go`.

#### 3.3 Graceful error handling
- **Current**: Many stages call `log.Fatal()` on error, killing the entire process.
- **Improve**: Change `Stage.Execute()` to return `error`. On error, log it, mark that stage as failed in metrics, and continue to the next stage. Add a `--fail-fast` flag to optionally halt on first error.
- **Where to change**: `internal/pipeline/pipeline.go`, all `stage_*.go` files.

#### 3.4 Stage retry logic
- **Improve**: Add configurable retry (up to 3 attempts with exponential backoff) for transient Azure API failures. Wrap `Stage.Execute()` with retry logic in the pipeline runner.
- **Where to change**: `internal/pipeline/pipeline.go`.

#### 3.5 Scan cancellation
- **Current**: The pipeline runs to completion. No cancellation support.
- **Improve**: Pass `context.Context` through the pipeline and all stages. Check `ctx.Done()` between stages. The viewer's scan cancel button can call `cancel()`.
- **Where to change**: `internal/pipeline/pipeline.go`, `internal/pipeline/scanner.go`, all stages.

---

## 4. Renderers & Output Formats

**Files**: `internal/renderers/`

### Current State
- **Excel** (`excel/`) — 11 files, one per sheet (advisor, arc_sql, azure_policy, cost, defender, impacted, recommendations, resources, resourceTypes).
- **JSON** (`json/`) — Single consolidated JSON file.
- **CSV** (`csv/`) — Multi-file CSV output.
- **HTML** (`html/`) — **Empty directory. No implementation.**
- **Stdout** — Tabular stdout output.

### Enhancements

#### 4.1 HTML renderer
- **Current**: `internal/renderers/html/` exists as an empty directory.
- **Improve**: Implement an HTML renderer that produces a self-contained, single-file HTML report (inline CSS/JS). This would be the embedded viewer HTML with data baked in, so users can share reports as a single `.html` file.
- **Where to change**: `internal/renderers/html/`.

#### 4.2 SARIF output for CI/CD
- **Improve**: Add SARIF (Static Analysis Results Interchange Format) output. This integrates with GitHub Advanced Security, Azure DevOps, and other tools. Map `GraphResult` to SARIF `Result` with `ruleId`, `level` (from impact), and `location` (resource ID).
- **Where to change**: New `internal/renderers/sarif/` package.

#### 4.3 Markdown report
- **Improve**: Generate a Markdown summary report (suitable for PR comments or wiki pages). Include summary counts, top issues, and a link to the full report.
- **Where to change**: New `internal/renderers/markdown/` package.

#### 4.4 PDF report
- **Improve**: Convert the HTML renderer output to PDF using a Go PDF library (e.g., `go-wkhtmltopdf` or `chromedp`). Lower priority since HTML can be printed to PDF manually.

#### 4.5 JUnit XML for test pipelines
- **Improve**: Generate JUnit XML where each recommendation violation is a "test failure". This allows CI/CD pipelines to show azqr results as test results with pass/fail counts.
- **Where to change**: New `internal/renderers/junit/` package.

---

## 5. Plugin System

**Files**: `internal/plugins/`

### Current State
- Two plugin types: **YAML** (KQL-based queries) and **Internal** (Go-based).
- YAML plugins loaded from `~/.azqr/plugins/` and `./plugins/`.
- 3 internal plugins: `carbon-emissions`, `openai-throttling`, `zone-mapping`.
- Thread-safe plugin registry with auto-generated CLI commands per plugin.
- Viewer integration with column metadata and filter types.

### Enhancements

#### 5.1 Plugin path environment variable
- **Current**: Plugins only discovered in two hardcoded directories.
- **Improve**: Add `AZQR_PLUGIN_PATH` environment variable (colon/semicolon-separated) for additional plugin directories.
- **Where to change**: `internal/plugins/loader.go`.

#### 5.2 Hot-reload in serve mode
- **Current**: Plugins loaded once at startup.
- **Improve**: In `serve` mode, watch plugin directories with `fsnotify` and reload YAML plugins when files change. Show a notification in the UI.
- **Where to change**: `internal/plugins/loader.go`, `internal/viewer/scan_handler.go`.

#### 5.3 Plugin validation command
- **Improve**: Add `azqr plugins validate <path>` that validates a YAML plugin's schema, tests its KQL query syntax, and reports errors without running a scan.
- **Where to change**: `cmd/azqr/commands/plugins.go`.

#### 5.4 Plugin template generator
- **Improve**: Add `azqr plugins init <name>` that scaffolds a new YAML plugin from a template with sample KQL query and metadata.
- **Where to change**: `cmd/azqr/commands/plugins.go`.

#### 5.5 Plugin dependency / compatibility
- **Current**: No versioning or compatibility checking.
- **Improve**: Add `minAzqrVersion` field to plugin YAML. Skip plugins that are incompatible with current version with a warning.
- **Where to change**: `internal/plugins/yaml.go`, `internal/plugins/loader.go`.

---

## 6. MCP Server

**Files**: `internal/mcpserver/`

### Current State
- Supports `stdio` and `http` (SSE) modes via `mcp-go` SDK.
- 6 tools: `scan`, `get-recommendations-catalog`, `get-supported-services`, `scan-carbon-emissions`, `scan-openai-throttling`, `scan-zone-mapping`.
- 4 prompts: `scan_subscription`, `analyze_carbon_emissions`, `check_openai_throttling`, `get_zone_mappings`.
- Results registered as MCP resources (Excel + JSON blobs).

### Enhancements

#### 6.1 Scan comparison tool
- **Improve**: Add MCP tool `compare-scans` that accepts two scan result resource URIs and returns a diff (new issues, resolved issues, changed severity).
- **Where to change**: `internal/mcpserver/tools.go`, new `tool_compare.go`.

#### 6.2 Streaming scan progress
- **Current**: Scan tool blocks until completion, or returns immediately and the client has no progress visibility.
- **Improve**: Use MCP progress notifications to stream stage updates during scan execution.
- **Where to change**: `internal/mcpserver/tool_scan.go`.

#### 6.3 Resource templates
- **Improve**: Add MCP resource templates for dynamic URIs (e.g., `azqr://scan/{scanId}/results`).
- **Where to change**: `internal/mcpserver/server.go`.

#### 6.4 Error handling
- **Current**: `tool_scan.go` uses `log.Fatal()` on errors which kills the MCP server process.
- **Improve**: Return proper MCP error responses instead of crashing.
- **Where to change**: `internal/mcpserver/tool_scan.go`.

---

## 7. CLI & Commands

**Files**: `cmd/azqr/commands/`

### Current State
- Commands: `scan`, `scan <service>`, `compare`, `show`, `serve`, `mcp`, `rules`, `types`, `plugins list`, `plugins info`.
- Dynamic service command generation from scanner registry (51+ services).
- Profiling flags only on `debug` builds.

### Enhancements

#### 7.1 `azqr doctor` command
- **Improve**: Add a `doctor` command that validates: Azure CLI installed, credentials available, correct permissions, network connectivity to Azure Resource Graph, Go version (for plugin development).
- **Where to change**: New `cmd/azqr/commands/doctor.go`.

#### 7.2 `azqr config` command
- **Improve**: Add a `config` command to manage persistent defaults (default subscriptions, output format, stages, plugin paths). Store in `~/.azqr/config.yaml`.
- **Where to change**: New `cmd/azqr/commands/config.go`.

#### 7.3 Filter preview
- **Improve**: Add `--dry-run` flag to `scan` that shows what resources/subscriptions would be included/excluded by the current filters, without actually scanning.
- **Where to change**: `cmd/azqr/commands/scan.go`, `internal/pipeline/stage_resource_discovery.go`.

#### 7.4 Deduplicate flag parsing
- **Current**: `scan()` and `scanWithPlugin()` in `scan.go` have duplicate flag extraction logic.
- **Improve**: Extract shared flag parsing into a helper function.
- **Where to change**: `cmd/azqr/commands/scan.go`.

#### 7.5 Verbose version info
- **Current**: `--version` only shows version string.
- **Improve**: Add `azqr version` subcommand showing version, commit SHA, build date, Go version, OS/arch, and linked scanner count.
- **Where to change**: `cmd/azqr/commands/root.go` or new `version.go`.

---

## 8. Graph Scanner

**Files**: `internal/graph/`

### Current State
- `GraphQueryClient` — HTTP client for Azure Resource Graph with pagination (5000/page), batching (300 subs/batch), retry via custom HTTP client.
- `GraphScanner` — Walks embedded YAML/KQL from 3 sources: APRL, Azure Orphan Resources, azqr custom.
- 10 concurrent workers with bucketing (capacity 14).

### Enhancements

#### 8.1 Query result caching
- **Current**: Same ARG query may execute multiple times across different rules.
- **Improve**: Add an in-memory LRU cache keyed by `(query_hash, subscription_set)`. Cache TTL of 5 minutes.
- **Where to change**: `internal/graph/graph.go`.

#### 8.2 Query dry-run / explain
- **Improve**: Add a mode where KQL queries are validated against the Resource Graph API without returning full results. Useful for plugin development and CI validation.
- **Where to change**: `internal/graph/graph.go`, could be used by `azqr plugins validate`.

#### 8.3 Error recovery instead of fatal
- **Current**: `graph.go` `Query()` calls `log.Fatal()` on API errors.
- **Improve**: Return `([]GraphResult, error)`. Let the caller decide how to handle (skip rule, retry, abort).
- **Where to change**: `internal/graph/graph.go`, `internal/graph/graph_scanner.go`.

#### 8.4 Custom KQL injection
- **Improve**: Allow users to pass arbitrary KQL files via `--kql-dir` flag. These get loaded alongside the embedded APRL/AOR/azqr rules.
- **Where to change**: `internal/graph/graph_scanner.go`, `cmd/azqr/commands/scan.go`.

---

## 9. Models & Data Layer

**Files**: `internal/models/`

### Current State
- `ScanParams` — Central config. `ScanArgs` / `PluginScanArgs` for serialization.
- `StageConfigs` — Map-based stage enable/disable with `-` prefix syntax.
- `StageOptionRegistry` — Schema-validated typed options per stage (**currently empty/commented out**).
- `Filters` — Include/exclude by subscription, resource group, resource type, service, recommendation.
- Result types: `GraphResult`, `DefenderResult`, `CostResult`, `AdvisorResult`, `AzurePolicyResult`, `ArcSQLResult`.

### Enhancements

#### 9.1 Activate StageOptionRegistry
- **Current**: `StageOptionRegistry` in `stage_options.go` is fully implemented but has no registered options (example code is commented out).
- **Improve**: Register options for stages that need configuration (e.g., cost analysis date range, advisor category filter, graph scan concurrency).
- **Where to change**: `internal/models/stage_options.go`, individual `stage_*.go` files.

#### 9.2 ScanParams validation
- **Current**: No `Validate()` method on `ScanParams`.
- **Improve**: Add validation: at least one subscription or management group, valid output format flags, non-conflicting stage configs.
- **Where to change**: `internal/models/scan_params.go`.

#### 9.3 Wildcard filters
- **Current**: Filters use exact string matching.
- **Improve**: Support glob patterns in resource type and service filters (e.g., `Microsoft.Compute/*`).
- **Where to change**: `internal/models/filters.go`.

#### 9.4 Global mutable ScannerList
- **Current**: `models.ScannerList` is a global `map[string][]IScanner` that scanners register into via `init()`. This is a potential race condition.
- **Improve**: Make it read-only after initialization or use `sync.Map`.
- **Where to change**: `internal/models/models.go`, `internal/scanners/registry/`.

---

## 10. Testing

### Current State
- Unit tests in most packages. Table-driven tests used consistently.
- Integration tests exist but require Azure credentials.
- Makefile targets: `test`, `test-integration`, `test-integration-setup`.
- The `KQLValidator` agent validates KQL files against recommendation YAML.

### Enhancements

#### 10.1 Viewer API tests for live mode
- **Current**: Tests only cover read-only (`NewHandler`) endpoints.
- **Improve**: Add tests for `RegisterScanRoutes`: credential submission, credential status, subscription listing (mocked), scan trigger, scan status polling. Test error cases (missing fields, unauthorized, concurrent scans).
- **Where to change**: `internal/viewer/server_test.go` or new `scan_handler_test.go`.

#### 10.2 MCP tool handler tests
- **Current**: Only server initialization is tested.
- **Improve**: Test each MCP tool handler with mocked Azure clients. Verify correct parameter validation, error responses, and result formatting.
- **Where to change**: `internal/mcpserver/server_test.go`.

#### 10.3 Benchmark tests
- **Improve**: Add `Benchmark*` tests for: graph query pagination, Excel generation for large datasets, DataStore filtering, JSON serialization of ReportData.
- **Where to change**: Respective `*_test.go` files.

#### 10.4 Fuzz tests
- **Improve**: Add Go native fuzz tests (`func FuzzXxx`) for: YAML plugin parsing, KQL file loading, filter file loading, API query parameter parsing.
- **Where to change**: `internal/plugins/yaml_test.go`, `internal/graph/graph_scanner_test.go`, `internal/models/filters_test.go`.

#### 10.5 End-to-end viewer test
- **Improve**: Add a test that starts `StartLiveServer`, hits the HTML endpoint, verifies Bootstrap CSS/JS/fonts are served with correct MIME types, and checks API JSON responses.
- **Where to change**: `internal/viewer/server_test.go`.

---

## 11. CI/CD & DevOps

### Current State
- GitHub Actions: build, CodeQL, dependency review, Docker publish, GH Pages, integration tests, OSSF Scorecard, stale issues, WinGet bump.
- Examples for GitHub Actions and Azure DevOps pipelines.

### Enhancements

#### 11.1 SARIF upload in CI
- **Improve**: Once SARIF renderer exists (4.2), add a CI step that uploads SARIF to GitHub Advanced Security for in-PR annotations.
- **Where to change**: `.github/workflows/build.yml`.

#### 11.2 Performance regression tests
- **Improve**: Run benchmark tests in CI and compare against baseline. Flag regressions.
- **Where to change**: `.github/workflows/build.yml`, new benchmark baseline file.

#### 11.3 Docker image for serve mode
- **Improve**: Add a Compose file or Helm chart example showing `serve` mode behind a reverse proxy (nginx/caddy) with TLS termination.
- **Where to change**: New `examples/docker-compose.yml` or `examples/helm/`.

#### 11.4 Automated release notes
- **Improve**: Generate release notes from conventional commits. The commit messages already follow `feat:`, `fix:`, `build:` conventions.

---

## 12. Code Quality & Typos

### Known Typos
| Location | Current | Should Be |
|----------|---------|-----------|
| `internal/renderers/report_data.go` | `ExludedResources` | `ExcludedResources` |
| `internal/scanners/subscriptions.go` | `SubcriptionDiscovery` | `SubscriptionDiscovery` |

### Code Improvements
- **Deduplicate `scan()` / `scanWithPlugin()`** — shared flag extraction in `cmd/azqr/commands/scan.go`.
- **Graph Scanner double initialization** — `graph_scanner.go` creates the scanner list twice (all scanners, then filtered). Optimize to single pass.
- **Consistent error handling** — Replace `log.Fatal()` with returned errors in all non-main packages. Audit with: `grep -rn "log.Fatal" internal/`.
- **WriteTimeout / IdleTimeout** — Set on all HTTP servers in `internal/viewer/server.go` and `internal/mcpserver/server.go`.

---

## Priority Matrix

| Priority | Enhancement | Effort | Impact |
|----------|------------|--------|--------|
| **P0** | Replace `log.Fatal()` with error returns (2.5, 3.3, 6.4, 8.3) | Medium | High — prevents crashes in serve/MCP mode |
| **P0** | CSRF / Content-Type enforcement (2.2) | Low | High — security baseline |
| **P1** | WebSocket scan progress (1.1, 3.2) | Medium | High — much better UX |
| **P1** | Export from viewer (1.2) | Low | High — most requested feature |
| **P1** | Session timeout / logout (1.7) | Low | Medium — security hygiene |
| **P1** | TLS support (2.1) | Low | Medium — required for non-localhost use |
| **P2** | Parallel pipeline stages (3.1) | Medium | Medium — performance improvement |
| **P2** | SARIF renderer (4.2) | Medium | Medium — CI/CD integration |
| **P2** | HTML standalone report (4.1) | Medium | Medium — shareable reports |
| **P2** | Plugin path env var (5.1) | Low | Low — flexibility |
| **P2** | Viewer API tests (10.1) | Medium | Medium — confidence in live mode |
| **P3** | Dark mode (1.3) | Low | Low — cosmetic |
| **P3** | Table pagination (1.6) | Medium | Medium — large dataset UX |
| **P3** | `doctor` command (7.1) | Low | Low — onboarding UX |
| **P3** | Query caching (8.1) | Medium | Low — marginal perf gain |
| **P3** | Scan history (1.4) | Medium | Low — nice to have |
| **P3** | Direct data passing (1.5) | Low | Low — marginal perf gain |
| **P3** | Fix typos (12) | Low | Low — code quality |

---

## Notes for Copilot / Contributors

- **Branch**: All work happens on `shahe/viewer-enhancements` (or feature branches off it) in the fork `github.com/shaheerkj/azqr`.
- **Go module path**: Kept as `github.com/Azure/azqr` intentionally — do NOT change it, as all internal imports depend on it.
- **Upstream**: `upstream` remote points to `github.com/Azure/azqr`. Sync manually with `git fetch upstream && git merge upstream/main` only when intentional.
- **Docker**: Multi-stage Dockerfile compiles inside Docker. No pre-built binary needed. Base image is `gcr.io/distroless/static-debian12:nonroot`.
- **Testing**: Run `go test ./...` before committing. Run `go build ./...` to verify compilation. Viewer tests: `go test ./internal/viewer/`. Command tests: `go test ./cmd/azqr/commands/`.
- **Embedded files**: Frontend changes in `internal/viewer/static/` require recompilation (`go build`) since files are embedded via `//go:embed`.
