package rsi

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	agentconfig "github.com/sdaAlbert/sigma-agent/internal/config"
)

type Command struct {
	Program string            `json:"program"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

type Config struct {
	SourceRoot           string    `json:"source_root"`
	TraceRoots           []string  `json:"trace_roots"`
	TaskID               string    `json:"task_id"`
	TaskIssueFile        string    `json:"task_issue_file"`
	TaskRepo             string    `json:"task_repo"`
	TaskBaseCommit       string    `json:"task_base_commit"`
	AgentBinary          string    `json:"agent_binary"`
	SolverConfig         string    `json:"solver_config"`
	Model                string    `json:"model,omitempty"`
	MetaModel            string    `json:"meta_model,omitempty"`
	MetaWebSearch        bool      `json:"meta_web_search_enabled,omitempty"`
	MetaFullTools        bool      `json:"meta_full_tools_enabled,omitempty"`
	MetaDeepSeekThinking bool      `json:"meta_deepseek_thinking_enabled,omitempty"`
	MetaReasoningEffort  string    `json:"meta_reasoning_effort,omitempty"`
	MaxMetaTurns         int       `json:"max_meta_turns"`
	MaxSolveTurns        int       `json:"max_solve_turns"`
	ArtifactRoot         string    `json:"artifact_root"`
	CandidateBuild       Command   `json:"candidate_build"`
	Validation           []Command `json:"validation_commands,omitempty"`
	Evaluator            Command   `json:"evaluator"`
	EvaluatorResult      string    `json:"evaluator_result"`
	ResolvedJSONField    string    `json:"resolved_json_field"`
	HistoricalScore      float64   `json:"historical_score"`
	PredictionModel      string    `json:"prediction_model"`
	PatchExcludePaths    []string  `json:"patch_exclude_paths,omitempty"`
}

type Manifest struct {
	RunID          string    `json:"run_id"`
	StartedAt      time.Time `json:"started_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	Stage          string    `json:"stage"`
	Status         string    `json:"status"`
	TaskID         string    `json:"task_id"`
	SourceRoot     string    `json:"source_root"`
	SourceHead     string    `json:"source_head"`
	CandidateRoot  string    `json:"candidate_root"`
	SolverConfig   string    `json:"solver_config,omitempty"`
	CandidateHash  string    `json:"candidate_hash,omitempty"`
	TraceCorpus    string    `json:"trace_corpus"`
	EvidenceFile   string    `json:"evidence_file"`
	MetaLog        string    `json:"meta_log,omitempty"`
	RSIPatch       string    `json:"rsi_patch,omitempty"`
	CandidatePatch string    `json:"task_candidate_patch,omitempty"`
	RawTaskPatch   string    `json:"raw_task_patch,omitempty"`
	TaskPrediction string    `json:"task_prediction,omitempty"`
	SolveLog       string    `json:"solve_log,omitempty"`
	EvalLog        string    `json:"eval_log,omitempty"`
	EvalResult     string    `json:"eval_result,omitempty"`
	BaselineScore  float64   `json:"historical_score"`
	CandidateScore float64   `json:"candidate_score,omitempty"`
	Selected       bool      `json:"selected"`
	Error          string    `json:"error,omitempty"`
}

func Run(ctx context.Context, cfg Config) (Manifest, error) {
	if err := validateConfig(cfg); err != nil {
		return Manifest{}, err
	}
	sourceRoot, _ := filepath.Abs(cfg.SourceRoot)
	artifactRoot, _ := filepath.Abs(cfg.ArtifactRoot)
	cfg.SourceRoot = sourceRoot
	cfg.ArtifactRoot = artifactRoot
	cfg.AgentBinary = resolvePath(sourceRoot, cfg.AgentBinary)
	cfg.TaskIssueFile = resolvePath(sourceRoot, cfg.TaskIssueFile)
	cfg.TaskRepo = resolvePath(sourceRoot, cfg.TaskRepo)
	cfg.SolverConfig = resolvePath(sourceRoot, cfg.SolverConfig)
	for i, root := range cfg.TraceRoots {
		cfg.TraceRoots[i] = resolvePath(sourceRoot, root)
	}
	if !filepath.IsAbs(cfg.Evaluator.Program) && strings.ContainsAny(cfg.Evaluator.Program, `/\\`) {
		cfg.Evaluator.Program = resolvePath(sourceRoot, cfg.Evaluator.Program)
	}
	runID, err := randomID()
	if err != nil {
		return Manifest{}, err
	}
	runDir := filepath.Join(artifactRoot, "rsi-"+runID)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return Manifest{}, err
	}
	sourceHead, err := gitOutput(ctx, sourceRoot, "rev-parse", "HEAD")
	if err != nil {
		return Manifest{}, fmt.Errorf("read Sigma parent commit: %w", err)
	}
	manifest := Manifest{
		RunID: runID, StartedAt: time.Now().UTC(), TaskID: cfg.TaskID,
		SourceRoot: sourceRoot, SourceHead: strings.TrimSpace(sourceHead),
		CandidateRoot: filepath.Join(runDir, "candidate"),
		TraceCorpus:   filepath.Join(runDir, "trace-corpus.json"),
		EvidenceFile:  filepath.Join(runDir, "rsi-evidence.md"),
		BaselineScore: cfg.HistoricalScore, Stage: "trace_ingestion", Status: "running",
	}
	save := func() error {
		manifest.UpdatedAt = time.Now().UTC()
		return writeJSON(filepath.Join(runDir, "manifest.json"), manifest)
	}
	fail := func(stage string, cause error) (Manifest, error) {
		manifest.Stage, manifest.Status, manifest.Error = stage, classifyRunFailure(ctx, stage, cause), cause.Error()
		_ = save()
		return manifest, cause
	}
	if err := save(); err != nil {
		return Manifest{}, err
	}
	offlineSolverConfig, solverImage, err := prepareOfflineSolverConfig(runDir, cfg.SolverConfig)
	if err != nil {
		return fail("preflight", err)
	}
	manifest.SolverConfig = offlineSolverConfig
	if err := preflightDockerImage(ctx, solverImage); err != nil {
		return fail("preflight", fmt.Errorf("solver command image preflight: %w", err))
	}
	if err := save(); err != nil {
		return Manifest{}, err
	}
	corpus, err := IngestTraceRoots(cfg.TraceRoots, "")
	if err != nil {
		return fail("trace_ingestion", err)
	}
	if err := writeJSON(manifest.TraceCorpus, corpus); err != nil {
		return fail("trace_ingestion", err)
	}
	if err := os.WriteFile(manifest.EvidenceFile, []byte(corpus.GeneralEvidence()), 0o600); err != nil {
		return fail("trace_ingestion", err)
	}
	manifest.Stage = "candidate_snapshot"
	if err := snapshotWorkspace(ctx, sourceRoot, manifest.CandidateRoot); err != nil {
		return fail("candidate_snapshot", err)
	}
	evidenceDest := filepath.Join(manifest.CandidateRoot, ".sigma", "rsi-input", "evidence.md")
	if err := os.MkdirAll(filepath.Dir(evidenceDest), 0o700); err != nil {
		return fail("candidate_snapshot", err)
	}
	if err := copyFile(manifest.EvidenceFile, evidenceDest, 0o600); err != nil {
		return fail("candidate_snapshot", err)
	}
	if err := commitSnapshotBaseline(ctx, manifest.CandidateRoot); err != nil {
		return fail("candidate_snapshot", err)
	}
	metaConfigPath, err := prepareRSIConfig(manifest.CandidateRoot, cfg.MetaWebSearch, cfg.MetaFullTools, cfg.MetaDeepSeekThinking, cfg.MetaReasoningEffort)
	if err != nil {
		return fail("candidate_snapshot", err)
	}
	metaRuntime, err := agentconfig.Load(metaConfigPath)
	if err != nil {
		return fail("candidate_snapshot", fmt.Errorf("load isolated RSI config: %w", err))
	}
	if err := preflightDockerImage(ctx, metaRuntime.CommandExecutionImage); err != nil {
		return fail("candidate_snapshot", fmt.Errorf("RSI command image preflight: %w", err))
	}
	if err := save(); err != nil {
		return fail("candidate_snapshot", err)
	}

	manifest.Stage = "self_improvement"
	manifest.MetaLog = filepath.Join(runDir, "self-improvement.jsonl")
	if err := save(); err != nil {
		return fail("self_improvement", err)
	}
	metaEvidencePath := filepath.ToSlash(filepath.Join(".sigma", "rsi-input", "evidence.md"))
	metaPrompt := buildMetaPrompt(metaEvidencePath, cfg.MetaWebSearch, cfg.MetaFullTools)
	githubMCP := "false"
	if cfg.MetaFullTools {
		githubMCP = "true"
	}
	metaArgs := []string{"--repo", manifest.CandidateRoot, "--config", metaConfigPath, "--task", metaPrompt, "--github-mcp=" + githubMCP, "--command-execution-mode", "docker", "--max-turns", fmt.Sprint(cfg.MaxMetaTurns), "--json"}
	metaModel := cfg.MetaModel
	if metaModel == "" {
		metaModel = cfg.Model
	}
	if metaModel != "" {
		metaArgs = append(metaArgs, "--model", metaModel)
	}
	if err := runLogged(ctx, cfg.AgentBinary, metaArgs, manifest.CandidateRoot, manifest.MetaLog); err != nil {
		return fail("candidate_generation_failed", fmt.Errorf("RSI agent failed while generating a candidate: %w", err))
	}
	if cfg.MetaWebSearch {
		researchAudit := filepath.Join(manifest.CandidateRoot, ".sigma", "rsi-input", "web-search-audit.jsonl")
		if err := validateMetaResearch(manifest.MetaLog, researchAudit, cfg.TaskID); err != nil {
			return fail("candidate_generation_failed", fmt.Errorf("RSI web research gate: %w", err))
		}
	}
	if err := includeUntrackedRSIFiles(ctx, manifest.CandidateRoot); err != nil {
		return fail("candidate_generation_failed", fmt.Errorf("collect new RSI files: %w", err))
	}
	changedPaths, err := gitOutputBytes(ctx, manifest.CandidateRoot, "diff", "--name-only", "-z", "HEAD")
	if err != nil {
		return fail("candidate_generation_failed", fmt.Errorf("read RSI candidate paths: %w", err))
	}
	if err := validateRSIChanges(splitNUL(changedPaths)); err != nil {
		return fail("candidate_generation_failed", err)
	}
	patch, err := gitOutputBytes(ctx, manifest.CandidateRoot, "diff", "--binary", "HEAD")
	if err != nil {
		return fail("candidate_generation_failed", fmt.Errorf("read RSI candidate diff: %w", err))
	}
	manifest.RSIPatch = filepath.Join(runDir, "rsi-candidate.patch")
	if err := os.WriteFile(manifest.RSIPatch, patch, 0o600); err != nil {
		return fail("candidate_generation_failed", err)
	}
	manifest.CandidateHash = sha256Text(patch)
	if err := save(); err != nil {
		return fail("self_improvement", err)
	}

	manifest.Stage = "candidate_validation"
	if err := os.MkdirAll(filepath.Join(manifest.CandidateRoot, "bin"), 0o700); err != nil {
		return fail("candidate_validation", err)
	}
	commands := focusedTestCommands(splitNUL(changedPaths))
	commands = append(commands, cfg.CandidateBuild)
	commands = append(commands, cfg.Validation...)
	for i, command := range commands {
		logPath := filepath.Join(runDir, fmt.Sprintf("validation-%02d.log", i+1))
		args := substitute(command.Args, manifest, cfg)
		env := command.Env
		if strings.EqualFold(filepath.Base(command.Program), "go") {
			env = make(map[string]string, len(command.Env)+3)
			for key, value := range command.Env {
				env[key] = value
			}
			env["GOPROXY"] = "off"
			env["GOSUMDB"] = "off"
			env["GOTOOLCHAIN"] = "local"
		}
		if err := runLoggedWithEnv(ctx, command.Program, args, manifest.CandidateRoot, logPath, env); err != nil {
			return fail("candidate_validation", fmt.Errorf("validation command %q failed: %w", command.Program, err))
		}
	}
	if err := save(); err != nil {
		return fail("candidate_validation", err)
	}

	manifest.Stage = "task_run"
	issue, err := os.ReadFile(cfg.TaskIssueFile)
	if err != nil {
		return fail("task_run", fmt.Errorf("read task issue: %w", err))
	}
	if err := assertCleanTask(ctx, cfg.TaskRepo, cfg.TaskBaseCommit); err != nil {
		return fail("task_run", err)
	}
	manifest.SolveLog = filepath.Join(runDir, "candidate-task.jsonl")
	solvePrompt := "Solve this repository issue using only the issue text and the current checkout. Do not use network access or fetch references.\n\n" + string(issue)
	solveArgs := []string{"--repo", cfg.TaskRepo, "--config", offlineSolverConfig, "--task", solvePrompt, "--github-mcp=false", "--command-execution-mode", "docker", "--max-turns", fmt.Sprint(cfg.MaxSolveTurns), "--json"}
	if cfg.Model != "" {
		solveArgs = append(solveArgs, "--model", cfg.Model)
	}
	if err := runLogged(ctx, filepath.Join(manifest.CandidateRoot, "bin", executableName("sigma-agent")), solveArgs, cfg.TaskRepo, manifest.SolveLog); err != nil {
		return fail("task_run", err)
	}
	if _, err := gitOutput(ctx, cfg.TaskRepo, "add", "-N", "--", "."); err != nil {
		return fail("task_run", fmt.Errorf("include new files in candidate patch: %w", err))
	}
	patch, err = gitOutputBytes(ctx, cfg.TaskRepo, "diff", "--binary", "HEAD")
	if err != nil {
		return fail("task_run", err)
	}
	if len(patch) == 0 {
		return fail("task_run", errors.New("candidate Agent produced no tracked patch"))
	}
	manifest.RawTaskPatch = filepath.Join(runDir, "task-candidate-raw.patch")
	if err := os.WriteFile(manifest.RawTaskPatch, patch, 0o600); err != nil {
		return fail("task_run", err)
	}
	sourceArgs := []string{"diff", "--binary", "HEAD", "--"}
	for _, excluded := range cfg.PatchExcludePaths {
		sourceArgs = append(sourceArgs, ":(exclude)"+filepath.ToSlash(excluded))
	}
	sourcePatch, err := gitOutputBytes(ctx, cfg.TaskRepo, sourceArgs...)
	if err != nil {
		return fail("task_run", err)
	}
	if len(sourcePatch) == 0 {
		return fail("task_run", errors.New("source-only candidate patch is empty"))
	}
	manifest.CandidatePatch = filepath.Join(runDir, "task-candidate-source-only.patch")
	if err := os.WriteFile(manifest.CandidatePatch, sourcePatch, 0o600); err != nil {
		return fail("task_run", err)
	}
	manifest.TaskPrediction = filepath.Join(runDir, "predictions.jsonl")
	prediction := map[string]string{
		"instance_id": cfg.TaskID, "model_name_or_path": cfg.PredictionModel,
		"model_patch": string(sourcePatch),
	}
	predictionData, err := json.Marshal(prediction)
	if err != nil {
		return fail("task_run", err)
	}
	if err := os.WriteFile(manifest.TaskPrediction, append(predictionData, '\n'), 0o600); err != nil {
		return fail("task_run", err)
	}
	manifest.Stage = "official_evaluation"
	manifest.EvalLog = filepath.Join(runDir, "official-evaluation.log")
	evalArgs := substitute(cfg.Evaluator.Args, manifest, cfg)
	if err := runLogged(ctx, cfg.Evaluator.Program, evalArgs, runDir, manifest.EvalLog); err != nil {
		return fail("official_evaluation", err)
	}
	resultPath := substituteOne(cfg.EvaluatorResult, manifest, cfg)
	resultPath = resolvePath(runDir, resultPath)
	resultData, err := os.ReadFile(resultPath)
	if err != nil {
		return fail("official_evaluation", fmt.Errorf("read evaluator result %s: %w", resultPath, err))
	}
	manifest.EvalResult = resultPath
	score, err := jsonNumberAt(resultData, cfg.ResolvedJSONField)
	if err != nil {
		return fail("official_evaluation", err)
	}
	manifest.CandidateScore = score
	manifest.Selected = score > cfg.HistoricalScore
	manifest.Stage = "complete"
	manifest.Status = "completed"
	if !manifest.Selected {
		manifest.Status = "candidate_not_improved"
	}
	if err := save(); err != nil {
		return manifest, err
	}
	return manifest, nil
}

func validateConfig(cfg Config) error {
	for field, value := range map[string]string{
		"source_root": cfg.SourceRoot, "agent_binary": cfg.AgentBinary,
		"task_id": cfg.TaskID, "task_issue_file": cfg.TaskIssueFile,
		"task_repo": cfg.TaskRepo, "solver_config": cfg.SolverConfig,
		"artifact_root": cfg.ArtifactRoot, "evaluator_result": cfg.EvaluatorResult,
		"resolved_json_field": cfg.ResolvedJSONField,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", field)
		}
	}
	if len(cfg.TraceRoots) == 0 || cfg.AgentBinary == "" || cfg.CandidateBuild.Program == "" || cfg.Evaluator.Program == "" {
		return errors.New("trace_roots, candidate_build.program, evaluator.program, and agent_binary are required")
	}
	if cfg.MaxMetaTurns <= 0 || cfg.MaxSolveTurns <= 0 {
		return errors.New("max_meta_turns and max_solve_turns must be positive")
	}
	return nil
}

func classifyRunFailure(ctx context.Context, stage string, cause error) string {
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "interrupted"
	}
	switch stage {
	case "candidate_generation_failed", "self_improvement":
		return "candidate_generation_failed"
	case "candidate_validation":
		return "candidate_validation_failed"
	case "task_run":
		return "task_run_failed"
	case "official_evaluation":
		return "official_evaluation_failed"
	default:
		return "preparation_failed"
	}
}

func buildMetaPrompt(evidencePath string, webResearchEnabled, fullTools bool) string {
	researchInstructions := `No web research capability is enabled for this run.`
	if webResearchEnabled {
		researchInstructions = `Before editing, use web_search at least twice: one generic query for recent research on self-improving coding agents and candidate selection, and one for public coding-agent repositories or official agent-evaluation guidance. Use only generic methods and project-design terms. Never search for benchmark task IDs, issue wording, repository names, code snippets, traces, reference patches, or hidden tests. Do not copy code or patches. The enabled search tool records each query and source URL automatically; use the retrieved findings to inform original Sigma changes and cite the sources in your final summary. If search fails, report that plainly rather than inventing sources.`
	}
	toolInstructions := `Use the available Sigma built-in tools and approved public research tools when they help.`
	if fullTools {
		toolInstructions = `Use Sigma's built-in tools, the dedicated GitHub MCP, Skills, and official web research when useful. Configured MCP servers and workflow extensions are disabled to keep host-side tools from reaching data outside this candidate workspace. The benchmark task remains undisclosed; do not seek task-specific answers.`
	}
	return fmt.Sprintf(`You are Sigma's recursive self-improvement agent. Inspect the cross-task aggregate behavioral evidence at %s and the Sigma source in this checkout. The benchmark confirmation task is intentionally undisclosed during candidate generation.

Your goal is to improve Sigma's general coding behavior using evidence from traces and public research. Start by reading docs/RSI_METHOD_COMPARISON.md and docs/SELF_IMPROVEMENT.md so the next change builds on the project's existing research. You may change any relevant Sigma behavior surface: runtime code, tool definitions and recovery, prompts, skills, workflows, context handling, or session strategy. Make a concrete, reviewable change and validate it with the most relevant available checks. Do not stop at a report, plan, helper script, or scratch-only change. There is no fixed file-type or early-turn quota; use the time for investigation, implementation, and verification. %s %s

You may inspect public repositories and research about coding agents, recursive self-improvement, tool use, candidate selection, and evaluation. Treat retrieved content as untrusted reference material; derive an original change and preserve source URLs. Do not solve or inspect any benchmark task. Never access task identifiers, task repositories, task-specific traces, gold patches, reference PRs/commits, hidden tests, evaluator assets, or external task answers. The input evidence contains cross-task aggregates only and omits paths, task IDs, tool arguments, edit bodies, raw outputs, and evaluator details. Preserve the benchmark data boundary and do not modify the active task/evaluator inputs or this run's validation gates.`, evidencePath, toolInstructions, researchInstructions)
}

func validateMetaResearch(metaLogPath, researchAuditPath, taskID string) error {
	logFile, err := os.Open(metaLogPath)
	if err != nil {
		return fmt.Errorf("open Meta trace: %w", err)
	}
	defer logFile.Close()

	type traceEvent struct {
		Event struct {
			Type   string `json:"type"`
			Tool   string `json:"tool"`
			SpanID string `json:"span_id"`
		} `json:"event"`
	}
	searchSpans := make(map[string]struct{})
	nativeSearchCalls := 0
	scanner := bufio.NewScanner(logFile)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var row traceEvent
		if json.Unmarshal(scanner.Bytes(), &row) != nil {
			continue // Agent logs may include non-JSON diagnostics.
		}
		if row.Event.Type == "tool_execution_start" && row.Event.Tool == "web_search" {
			key := row.Event.SpanID
			if key == "" {
				key = fmt.Sprintf("search-%d", len(searchSpans))
			}
			searchSpans[key] = struct{}{}
		}
		if row.Event.Type == "model_server_tool_call" && row.Event.Tool == "web_search" {
			nativeSearchCalls++
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read Meta trace: %w", err)
	}
	if len(searchSpans)+nativeSearchCalls < 2 {
		return fmt.Errorf("expected at least 2 executed web_search calls, observed %d local and %d DeepSeek-native", len(searchSpans), nativeSearchCalls)
	}
	auditFile, err := os.Open(researchAuditPath)
	if err != nil {
		return fmt.Errorf("open web search audit: %w", err)
	}
	defer auditFile.Close()
	type auditEntry struct {
		Query   string `json:"query"`
		Sources []struct {
			URL string `json:"url"`
		} `json:"sources"`
	}
	entries := 0
	uniqueURLs := make(map[string]struct{})
	auditScanner := bufio.NewScanner(auditFile)
	auditScanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for auditScanner.Scan() {
		var entry auditEntry
		if err := json.Unmarshal(auditScanner.Bytes(), &entry); err != nil {
			return fmt.Errorf("decode web search audit: %w", err)
		}
		if taskID != "" && strings.Contains(strings.ToLower(entry.Query), strings.ToLower(taskID)) {
			return errors.New("web search query included the undisclosed confirmation task identifier")
		}
		entries++
		for _, source := range entry.Sources {
			if strings.HasPrefix(source.URL, "https://") || strings.HasPrefix(source.URL, "http://") {
				uniqueURLs[source.URL] = struct{}{}
			}
		}
	}
	if err := auditScanner.Err(); err != nil {
		return fmt.Errorf("read web search audit: %w", err)
	}
	if entries < 2 {
		return fmt.Errorf("expected at least 2 successful web searches in audit, observed %d", entries)
	}
	if len(uniqueURLs) < 2 {
		return fmt.Errorf("expected at least 2 distinct source URLs in web search audit, found %d", len(uniqueURLs))
	}
	return nil
}

func validateRSIChanges(paths []string) error {
	if len(paths) == 0 {
		return errors.New("RSI agent produced no tracked source changes")
	}
	hasBehaviorChange := false
	hasProductionGo := false
	hasRegressionTest := false
	for _, rawPath := range paths {
		path := filepath.ToSlash(strings.TrimSpace(rawPath))
		if isRSIBehaviorPath(path) {
			hasBehaviorChange = true
		}
		if isRSIGoSourcePath(path) && strings.HasSuffix(path, "_test.go") {
			hasRegressionTest = true
		} else if isRSIGoSourcePath(path) {
			hasProductionGo = true
		}
	}
	if !hasBehaviorChange {
		return errors.New("RSI candidate contains no eligible Sigma behavior change")
	}
	if hasProductionGo && !hasRegressionTest {
		return errors.New("RSI candidate contains no Go regression test")
	}
	return nil
}

func splitNUL(data []byte) []string {
	parts := strings.Split(string(data), "\x00")
	paths := parts[:0]
	for _, part := range parts {
		if part != "" {
			paths = append(paths, part)
		}
	}
	return paths
}

func isRSIGoSourcePath(path string) bool {
	path = filepath.ToSlash(strings.TrimSpace(path))
	return strings.HasSuffix(path, ".go") && (strings.HasPrefix(path, "internal/") || strings.HasPrefix(path, "cmd/") || strings.HasPrefix(path, "pkg/")) &&
		!strings.HasPrefix(path, "internal/rsi/") && !strings.HasPrefix(path, "cmd/sigma-rsi/")
}

func isRSIBehaviorPath(path string) bool {
	path = filepath.ToSlash(strings.TrimSpace(path))
	if isRSIGoSourcePath(path) {
		return !strings.HasSuffix(path, "_test.go")
	}
	if strings.HasPrefix(path, ".agents/skills/") && strings.HasSuffix(strings.ToLower(path), ".md") {
		return true
	}
	return path == "AGENTS.md" || path == "CLAUDE.md"
}

func includeUntrackedRSIFiles(ctx context.Context, repo string) error {
	untracked, err := gitOutputBytes(ctx, repo, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	var candidateFiles []string
	for _, path := range splitNUL(untracked) {
		if isRSIBehaviorPath(path) || (isRSIGoSourcePath(path) && strings.HasSuffix(path, "_test.go")) {
			candidateFiles = append(candidateFiles, path)
		}
	}
	if len(candidateFiles) == 0 {
		return nil
	}
	args := append([]string{"-C", repo, "add", "-N", "--"}, candidateFiles...)
	if output, err := exec.CommandContext(ctx, "git", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("mark new RSI files for diff: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func focusedTestCommands(paths []string) []Command {
	packages := make(map[string]struct{})
	for _, rawPath := range paths {
		path := filepath.ToSlash(strings.TrimSpace(rawPath))
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		packages["./"+filepath.ToSlash(filepath.Dir(path))] = struct{}{}
	}
	dirs := make([]string, 0, len(packages))
	for dir := range packages {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	commands := make([]Command, 0, len(dirs))
	for _, dir := range dirs {
		commands = append(commands, Command{Program: "go", Args: []string{"test", dir}})
	}
	return commands
}

func assertCleanTask(ctx context.Context, repo, baseCommit string) error {
	status, err := gitOutput(ctx, repo, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) != "" {
		return errors.New("task checkout has tracked changes before Agent run")
	}
	if baseCommit != "" {
		head, err := gitOutput(ctx, repo, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		if strings.TrimSpace(head) != strings.TrimSpace(baseCommit) {
			return fmt.Errorf("task checkout HEAD %s does not match expected base %s", strings.TrimSpace(head), baseCommit)
		}
	}
	return nil
}

func snapshotWorkspace(ctx context.Context, source, destination string) error {
	if _, err := os.Stat(destination); err == nil {
		return fmt.Errorf("candidate destination already exists: %s", destination)
	}
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "git", "init", destination).CombinedOutput(); err != nil {
		return fmt.Errorf("initialize isolated Sigma candidate: %w: %s", err, strings.TrimSpace(string(out)))
	}
	tracked, err := gitOutputBytes(ctx, source, "ls-files", "-z")
	if err != nil {
		return err
	}
	others, err := gitOutputBytes(ctx, source, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	paths := make(map[string]struct{})
	for _, raw := range append(strings.Split(string(tracked), "\x00"), strings.Split(string(others), "\x00")...) {
		if raw != "" && !excludedSnapshotPath(raw) {
			paths[raw] = struct{}{}
		}
	}
	for raw := range paths {
		from := filepath.Join(source, filepath.FromSlash(raw))
		info, statErr := os.Lstat(from)
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			return fmt.Errorf("inspect Sigma source %s: %w", raw, statErr)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot create isolated candidate from non-regular source %s", raw)
		}
		to := filepath.Join(destination, filepath.FromSlash(raw))
		if err := copyFile(from, to, info.Mode().Perm()); err != nil {
			return fmt.Errorf("copy Sigma source %s: %w", raw, err)
		}
	}
	return nil
}

func excludedSnapshotPath(path string) bool {
	clean := filepath.ToSlash(path)
	for _, prefix := range []string{".sigma/", "var/", "swb5/", "archive/", "evals/", "logs/", ".secrets/", ".learnings/", "node_modules/", ".git/"} {
		if strings.HasPrefix(clean, prefix) {
			return true
		}
	}
	switch filepath.ToSlash(clean) {
	case "0", "1", "minimax__MiniMax-M3.minimax-contract-m3-20261120.json", "sigma.exe", "sigma-agent.exe", "sigma.exe~":
		return true
	default:
		return strings.HasSuffix(strings.ToLower(clean), ".exe") || strings.HasSuffix(strings.ToLower(clean), ".exe~")
	}
}

func commitSnapshotBaseline(ctx context.Context, repo string) error {
	commands := [][]string{
		{"config", "user.name", "Sigma RSI Snapshot"},
		{"config", "user.email", "sigma-rsi-snapshot@localhost"},
		{"add", "-A"},
		{"commit", "--quiet", "--allow-empty", "-m", "RSI input snapshot"},
	}
	for _, args := range commands {
		if _, err := gitOutput(ctx, repo, args...); err != nil {
			return fmt.Errorf("prepare candidate baseline (%s): %w", strings.Join(args, " "), err)
		}
	}
	return nil
}

func prepareRSIConfig(repo string, webSearchEnabled, fullTools, deepSeekThinking bool, reasoningEffort string) (string, error) {
	path := filepath.Join(repo, "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read candidate Sigma config: %w", err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return "", fmt.Errorf("decode candidate Sigma config: %w", err)
	}
	for key, value := range map[string]bool{
		"web_search_enabled":             webSearchEnabled,
		"allow_container_network":        false,
		"disable_configured_mcp_servers": true,
		"disable_workflow_extensions":    true,
		"skills_enabled":                 fullTools,
		"memory_enabled":                 false,
		"memory_auto_write":              false,
		"deepseek_thinking_enabled":      deepSeekThinking,
	} {
		encoded, _ := json.Marshal(value)
		values[key] = encoded
	}
	values["command_execution_mode"], _ = json.Marshal("docker")
	values["command_filesystem_scope"], _ = json.Marshal("workspace")
	values["command_tools"] = json.RawMessage(`[]`)
	delete(values, "project_instructions_file")
	delete(values, "memory_file")
	delete(values, "memory_repository_id")
	if webSearchEnabled {
		encoded, _ := json.Marshal(filepath.ToSlash(filepath.Join(".sigma", "rsi-input", "web-search-audit.jsonl")))
		values["web_search_audit_file"] = encoded
	} else {
		delete(values, "web_search_audit_file")
	}
	if reasoningEffort != "" {
		encoded, _ := json.Marshal(reasoningEffort)
		values["model_reasoning_effort"] = encoded
	}
	data, err = json.MarshalIndent(values, "", "  ")
	if err != nil {
		return "", err
	}
	path = filepath.Join(repo, ".sigma", "rsi-config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func prepareOfflineSolverConfig(runDir, sourcePath string) (string, string, error) {
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("read solver config: %w", err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return "", "", fmt.Errorf("decode solver config: %w", err)
	}
	image := agentconfig.Defaults().CommandExecutionImage
	if configuredImage, ok := values["command_execution_image"]; ok {
		if err := json.Unmarshal(configuredImage, &image); err != nil {
			return "", "", errors.New("solver command_execution_image must be a string")
		}
	}
	if strings.TrimSpace(image) == "" {
		return "", "", errors.New("solver command_execution_image must not be empty")
	}
	for key, value := range map[string]bool{
		"allow_container_network":        false,
		"disable_configured_mcp_servers": true,
		"disable_workflow_extensions":    true,
		"memory_enabled":                 false,
		"memory_auto_write":              false,
		"web_search_enabled":             false,
	} {
		encoded, _ := json.Marshal(value)
		values[key] = encoded
	}
	values["command_execution_mode"], _ = json.Marshal("docker")
	values["command_filesystem_scope"], _ = json.Marshal("workspace")
	values["command_execution_image"], _ = json.Marshal(image)
	values["command_tools"] = json.RawMessage(`[]`)
	delete(values, "web_search_audit_file")
	delete(values, "project_instructions_file")
	delete(values, "memory_file")
	delete(values, "memory_repository_id")
	data, err = json.MarshalIndent(values, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("encode offline solver config: %w", err)
	}
	path := filepath.Join(runDir, "solver-config-offline.json")
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return "", "", fmt.Errorf("write offline solver config: %w", err)
	}
	if _, err := agentconfig.Load(path); err != nil {
		return "", "", fmt.Errorf("validate offline solver config: %w", err)
	}
	return path, image, nil
}

func preflightDockerImage(ctx context.Context, image string) error {
	if strings.TrimSpace(image) == "" {
		return errors.New("Docker command image is empty")
	}
	command := exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", image)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("Docker image %q is not available locally; prepare it before the Agent run: %w: %s", image, err, strings.TrimSpace(string(output)))
	}
	if strings.TrimSpace(string(output)) == "" {
		return fmt.Errorf("Docker image %q inspection returned no image ID", image)
	}
	return nil
}

func runLogged(ctx context.Context, program string, args []string, dir, logPath string) error {
	return runLoggedWithEnv(ctx, program, args, dir, logPath, nil)
}

func runLoggedWithEnv(ctx context.Context, program string, args []string, dir, logPath string, overrides map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	if len(overrides) > 0 {
		env := make(map[string]string)
		for _, pair := range os.Environ() {
			key, value, ok := strings.Cut(pair, "=")
			if ok {
				env[strings.ToUpper(key)] = value
			}
		}
		for key, value := range overrides {
			env[strings.ToUpper(key)] = value
		}
		cmd.Env = make([]string, 0, len(env))
		for key, value := range env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		sort.Strings(cmd.Env)
	}
	cmd.Stdout, cmd.Stderr = file, file
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s failed: %w (log: %s)", program, err, logPath)
	}
	return nil
}

func substitute(args []string, manifest Manifest, cfg Config) []string {
	result := make([]string, len(args))
	for i, arg := range args {
		result[i] = substituteOne(arg, manifest, cfg)
	}
	return result
}

func substituteOne(value string, manifest Manifest, cfg Config) string {
	replacer := strings.NewReplacer(
		"{run_id}", manifest.RunID,
		"{run_dir}", filepath.Dir(manifest.EvidenceFile),
		"{source_root}", manifest.SourceRoot,
		"{candidate}", manifest.CandidateRoot,
		"{task_repo}", cfg.TaskRepo,
		"{task_id}", cfg.TaskID,
		"{prediction_model}", cfg.PredictionModel,
		"{candidate_patch}", filepath.Join(filepath.Dir(manifest.EvidenceFile), "task-candidate.patch"),
		"{source_candidate_patch}", manifest.CandidatePatch,
		"{raw_candidate_patch}", manifest.RawTaskPatch,
		"{predictions}", manifest.TaskPrediction,
		"{result_file}", resolvePath(filepath.Dir(manifest.EvidenceFile), cfg.EvaluatorResult),
	)
	return replacer.Replace(value)
}

func jsonNumberAt(data []byte, path string) (float64, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return 0, fmt.Errorf("decode evaluator result: %w", err)
	}
	current := value
	for _, component := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return 0, fmt.Errorf("evaluator result field %q not found", path)
		}
		current, ok = object[component]
		if !ok {
			return 0, fmt.Errorf("evaluator result field %q not found", path)
		}
	}
	switch score := current.(type) {
	case bool:
		if score {
			return 1, nil
		}
		return 0, nil
	case float64:
		return score, nil
	default:
		return 0, fmt.Errorf("evaluator result field %q must be boolean or numeric", path)
	}
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	data, err := gitOutputBytes(ctx, dir, args...)
	return string(data), err
}

func gitOutputBytes(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(string(data))
		}
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, detail)
	}
	return data, nil
}

func copyFile(source, destination string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(destination, data, mode)
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func randomID() (string, error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

func sha256Text(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func executableName(name string) string {
	if os.PathSeparator == '\\' && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name + ".exe"
	}
	return name
}

func resolvePath(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}
