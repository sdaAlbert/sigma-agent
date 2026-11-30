package rsi

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestExcludedSnapshotPath(t *testing.T) {
	for _, path := range []string{
		"logs/run_evaluation/report.json",
		"var/rsi/private.json",
		"archive/old-run/patch.diff",
		"evals/swebench-verified-mini/tasks/task-configs.json",
		".secrets/provider.json",
		"sigma-agent.exe",
		"build/output.EXE",
		"0",
		"1",
		"minimax__MiniMax-M3.minimax-contract-m3-20261120.json",
	} {
		if !excludedSnapshotPath(path) {
			t.Errorf("excludedSnapshotPath(%q) = false, want true", path)
		}
	}
	for _, path := range []string{
		"internal/rsi/runner.go",
		"cmd/sigma-rsi/main.go",
		"docs/SELF_IMPROVEMENT.md",
	} {
		if excludedSnapshotPath(path) {
			t.Errorf("excludedSnapshotPath(%q) = true, want false", path)
		}
	}
}

func TestValidateRSIChangesAcceptsChangedGoRegressionTest(t *testing.T) {
	paths := []string{"internal/workspace/tools.go", "internal/workspace/tool_runtime_test.go"}
	if err := validateRSIChanges(paths); err != nil {
		t.Fatalf("validateRSIChanges(%v) error = %v, want regression test accepted", paths, err)
	}
}

func TestGitOutputBytesKeepsWarningsOutOfMachineReadableOutput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	repo := t.TempDir()
	commands := [][]string{
		{"init", repo},
		{"-C", repo, "config", "user.name", "RSI Test"},
		{"-C", repo, "config", "user.email", "rsi-test@example.invalid"},
		{"-C", repo, "config", "core.autocrlf", "true"},
	}
	for _, args := range commands {
		if output, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	path := filepath.Join(repo, "sample.go")
	if err := os.WriteFile(path, []byte("package sample\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("git", "-C", repo, "add", "sample.go").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, output)
	}
	if output, err := exec.Command("git", "-C", repo, "commit", "-m", "baseline").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, output)
	}
	if err := os.WriteFile(path, []byte("package changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := gitOutputBytes(context.Background(), repo, "diff", "--name-only", "-z", "HEAD")
	if err != nil {
		t.Fatalf("gitOutputBytes() error = %v", err)
	}
	if string(got) != "sample.go\x00" {
		t.Fatalf("gitOutputBytes() = %q, want only NUL-delimited path", got)
	}
}

func TestPrepareRSIConfigEnablesMetaToolsButKeepsCommandNetworkOffline(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "config.json"), []byte(`{"web_search_enabled":false,"allow_container_network":true,"memory_enabled":true,"max_turns":17}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := prepareRSIConfig(repo, true, true, true, "high")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{
		"web_search_enabled":             true,
		"allow_container_network":        false,
		"disable_configured_mcp_servers": true,
		"disable_workflow_extensions":    true,
		"skills_enabled":                 true,
		"memory_enabled":                 false,
		"memory_auto_write":              false,
		"deepseek_thinking_enabled":      true,
	} {
		var value bool
		if err := json.Unmarshal(got[key], &value); err != nil || value != want {
			t.Errorf("%s = %v (decode error %v), want %v", key, value, err, want)
		}
	}
	var commandMode, filesystemScope string
	_ = json.Unmarshal(got["command_execution_mode"], &commandMode)
	_ = json.Unmarshal(got["command_filesystem_scope"], &filesystemScope)
	if commandMode != "docker" || filesystemScope != "workspace" {
		t.Errorf("command mode/scope = %q/%q, want docker/workspace", commandMode, filesystemScope)
	}
	var commandTools []json.RawMessage
	_ = json.Unmarshal(got["command_tools"], &commandTools)
	if len(commandTools) != 0 {
		t.Errorf("command_tools = %s, want an empty list", got["command_tools"])
	}
	var maxTurns int
	if err := json.Unmarshal(got["max_turns"], &maxTurns); err != nil || maxTurns != 17 {
		t.Errorf("max_turns = %d (decode error %v), want 17", maxTurns, err)
	}
	var auditPath, effort string
	_ = json.Unmarshal(got["web_search_audit_file"], &auditPath)
	_ = json.Unmarshal(got["model_reasoning_effort"], &effort)
	if auditPath != filepath.ToSlash(filepath.Join(".sigma", "rsi-input", "web-search-audit.jsonl")) || effort != "high" {
		t.Errorf("audit path/effort = %q/%q, want RSI audit file and high", auditPath, effort)
	}
}

func TestPrepareOfflineSolverConfigOverridesNetworkAndHostCapabilities(t *testing.T) {
	runDir := t.TempDir()
	source := filepath.Join(t.TempDir(), "solver.json")
	data := []byte(`{"command_execution_mode":"host","command_execution_image":"debian:trixie-slim","command_filesystem_scope":"unrestricted","allow_container_network":true,"web_search_enabled":true,"disable_configured_mcp_servers":false,"disable_workflow_extensions":false,"skills_enabled":true,"memory_enabled":true,"memory_auto_write":true,"project_instructions_file":"answer.md","memory_file":"memory.md","command_tools":[{"name":"host_read","description":"read host files","input_schema":{"type":"object","properties":{}},"command":"cat"}]}`)
	if err := os.WriteFile(source, data, 0o600); err != nil {
		t.Fatal(err)
	}
	path, image, err := prepareOfflineSolverConfig(runDir, source)
	if err != nil {
		t.Fatal(err)
	}
	if image != "debian:trixie-slim" {
		t.Fatalf("image = %q, want configured local image", image)
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{
		"allow_container_network":        false,
		"web_search_enabled":             false,
		"disable_configured_mcp_servers": true,
		"disable_workflow_extensions":    true,
		"memory_enabled":                 false,
		"memory_auto_write":              false,
		"skills_enabled":                 true,
	} {
		var value bool
		if err := json.Unmarshal(got[key], &value); err != nil || value != want {
			t.Errorf("%s = %v (decode error %v), want %v", key, value, err, want)
		}
	}
	var commandMode, filesystemScope string
	_ = json.Unmarshal(got["command_execution_mode"], &commandMode)
	_ = json.Unmarshal(got["command_filesystem_scope"], &filesystemScope)
	if commandMode != "docker" || filesystemScope != "workspace" {
		t.Errorf("command mode/scope = %q/%q, want docker/workspace", commandMode, filesystemScope)
	}
	var commandTools []json.RawMessage
	_ = json.Unmarshal(got["command_tools"], &commandTools)
	if len(commandTools) != 0 {
		t.Errorf("command_tools = %s, want an empty list", got["command_tools"])
	}
	for _, key := range []string{"project_instructions_file", "memory_file", "memory_repository_id", "web_search_audit_file"} {
		if _, ok := got[key]; ok {
			t.Errorf("offline solver config retained %s", key)
		}
	}
}

func TestClassifyRunFailureSeparatesInterruptedAndFailedStages(t *testing.T) {
	tests := []struct {
		name  string
		ctx   context.Context
		stage string
		err   error
		want  string
	}{
		{name: "interrupted", ctx: canceledContext(t), stage: "task_run", err: context.Canceled, want: "interrupted"},
		{name: "candidate validation", ctx: context.Background(), stage: "candidate_validation", err: os.ErrInvalid, want: "candidate_validation_failed"},
		{name: "task run", ctx: context.Background(), stage: "task_run", err: os.ErrInvalid, want: "task_run_failed"},
		{name: "official evaluation", ctx: context.Background(), stage: "official_evaluation", err: os.ErrInvalid, want: "official_evaluation_failed"},
		{name: "preparation", ctx: context.Background(), stage: "preflight", err: os.ErrInvalid, want: "preparation_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyRunFailure(tt.ctx, tt.stage, tt.err); got != tt.want {
				t.Fatalf("classifyRunFailure() = %q, want %q", got, tt.want)
			}
		})
	}
}

func canceledContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestBuildMetaPromptKeepsConfirmationTaskUndisclosed(t *testing.T) {
	prompt := buildMetaPrompt(".sigma/rsi-input/evidence.md", true, true)
	for _, forbidden := range []string{"sphinx-doc__sphinx-8035", "#8035", "historical score", "task issue"} {
		if strings.Contains(strings.ToLower(prompt), strings.ToLower(forbidden)) {
			t.Errorf("meta prompt includes confirmation-task detail %q", forbidden)
		}
	}
	for _, required := range []string{"cross-task aggregate", "task identifiers", "web_search at least twice", "public coding-agent repositories", "tool definitions", "skills", "workflow", "original change", "source URLs", "validation gates"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("meta prompt omits %q", required)
		}
	}
}

func TestValidateMetaResearchRequiresExecutedSearchesAndAuditedSources(t *testing.T) {
	makeTrace := func() string {
		trace := ""
		for i := 0; i < 2; i++ {
			trace += `{"event":{"type":"tool_execution_start","tool":"web_search","span_id":"search-` + strconv.Itoa(i) + `"}}` + "\n"
		}
		return trace
	}
	makeAudit := func(query, urlA, urlB string) string {
		return `{"query":"` + query + `","sources":[{"url":"` + urlA + `"},{"url":"` + urlB + `"}]}` + "\n" +
			`{"query":"generic agent evaluation","sources":[{"url":"` + urlA + `"}]}` + "\n"
	}
	t.Run("missing search calls", func(t *testing.T) {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "meta.jsonl")
		if err := os.WriteFile(logPath, []byte(`{"event":{"type":"tool_execution_start","tool":"run_command","span_id":"one"}}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		auditPath := filepath.Join(dir, "search.jsonl")
		if err := os.WriteFile(auditPath, []byte(makeAudit("generic research", "https://example.org/a", "https://example.org/b")), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := validateMetaResearch(logPath, auditPath, "sphinx-doc__sphinx-9461"); err == nil || !strings.Contains(err.Error(), "expected at least 2 executed web_search calls") {
			t.Fatalf("validateMetaResearch() error = %v, want missing-search error", err)
		}
	})
	t.Run("DeepSeek native searches", func(t *testing.T) {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "meta.jsonl")
		trace := `{"event":{"type":"model_server_tool_call","tool":"web_search"}}` + "\n" +
			`{"event":{"type":"model_server_tool_call","tool":"web_search"}}` + "\n"
		if err := os.WriteFile(logPath, []byte(trace), 0o600); err != nil {
			t.Fatal(err)
		}
		auditPath := filepath.Join(dir, "search.jsonl")
		if err := os.WriteFile(auditPath, []byte(makeAudit("generic research", "https://example.org/a", "https://example.org/b")), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := validateMetaResearch(logPath, auditPath, "sphinx-doc__sphinx-9461"); err != nil {
			t.Fatalf("validateMetaResearch() error = %v, want native searches accepted", err)
		}
	})
	t.Run("missing distinct sources", func(t *testing.T) {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "meta.jsonl")
		if err := os.WriteFile(logPath, []byte(makeTrace()), 0o600); err != nil {
			t.Fatal(err)
		}
		auditPath := filepath.Join(dir, "search.jsonl")
		if err := os.WriteFile(auditPath, []byte(makeAudit("generic research", "https://example.org/same", "https://example.org/same")), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := validateMetaResearch(logPath, auditPath, "sphinx-doc__sphinx-9461"); err == nil || !strings.Contains(err.Error(), "at least 2 distinct source URLs") {
			t.Fatalf("validateMetaResearch() error = %v, want distinct-source error", err)
		}
	})
	t.Run("confirmation task id is rejected", func(t *testing.T) {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "meta.jsonl")
		if err := os.WriteFile(logPath, []byte(makeTrace()), 0o600); err != nil {
			t.Fatal(err)
		}
		auditPath := filepath.Join(dir, "search.jsonl")
		if err := os.WriteFile(auditPath, []byte(makeAudit("sphinx-doc__sphinx-9461 answer", "https://example.org/a", "https://example.org/b")), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := validateMetaResearch(logPath, auditPath, "sphinx-doc__sphinx-9461"); err == nil || !strings.Contains(err.Error(), "confirmation task identifier") {
			t.Fatalf("validateMetaResearch() error = %v, want task-id guard error", err)
		}
	})
	t.Run("successful searches and sources", func(t *testing.T) {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "meta.jsonl")
		if err := os.WriteFile(logPath, []byte(makeTrace()), 0o600); err != nil {
			t.Fatal(err)
		}
		auditPath := filepath.Join(dir, "search.jsonl")
		if err := os.WriteFile(auditPath, []byte(makeAudit("generic research", "https://example.org/paper", "https://docs.example.org/evals")), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := validateMetaResearch(logPath, auditPath, "sphinx-doc__sphinx-9461"); err != nil {
			t.Fatalf("validateMetaResearch() error = %v, want success", err)
		}
	})
}

func TestValidateRSIChangesRequiresProductionCodeAndRegressionTest(t *testing.T) {
	tests := []struct {
		name    string
		paths   []string
		wantErr string
	}{
		{name: "no diff", wantErr: "no tracked source changes"},
		{name: "scratch script only", paths: []string{".scratch/patch_workflow_policy.ps1"}, wantErr: "no eligible Sigma behavior change"},
		{name: "production only", paths: []string{"internal/agent/workflow_policy.go"}, wantErr: "no Go regression test"},
		{name: "test only", paths: []string{"internal/agent/workflow_policy_test.go"}, wantErr: "no eligible Sigma behavior change"},
		{name: "complete candidate", paths: []string{"internal/agent/workflow_policy.go", "internal/agent/workflow_policy_test.go"}},
		{name: "skill change", paths: []string{".agents/skills/sigma-self-improvement/SKILL.md"}},
		{name: "candidate cannot rewrite runner guard", paths: []string{"internal/rsi/runner.go"}, wantErr: "no eligible Sigma behavior change"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateRSIChanges(tt.paths)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("validateRSIChanges() error = %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("validateRSIChanges() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestSplitNULPreservesPathsAndDropsTerminator(t *testing.T) {
	got := splitNUL([]byte("internal/rsi/runner.go\x00internal/rsi/runner_test.go\x00"))
	want := []string{"internal/rsi/runner.go", "internal/rsi/runner_test.go"}
	if len(got) != len(want) {
		t.Fatalf("splitNUL() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitNUL()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestIncludeUntrackedRSIFilesMakesNewSourcesVisible(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init")
	runGit(t, repo, "config", "user.name", "test")
	runGit(t, repo, "config", "user.email", "test@example.invalid")
	runGit(t, repo, "config", "core.autocrlf", "false")
	production := filepath.Join(repo, "internal", "workspace", "tool.go")
	if err := os.MkdirAll(filepath.Dir(production), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(production, []byte("package workspace\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "internal/workspace/tool.go")
	runGit(t, repo, "commit", "-m", "base")
	if err := os.WriteFile(production, []byte("package workspace\n// candidate edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	newTest := filepath.Join(repo, "internal", "workspace", "new_test.go")
	if err := os.MkdirAll(filepath.Dir(newTest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newTest, []byte("package workspace\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	newSkill := filepath.Join(repo, ".agents", "skills", "new-guidance", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(newSkill), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newSkill, []byte("# New guidance\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	scratch := filepath.Join(repo, ".scratch", "note.go")
	if err := os.MkdirAll(filepath.Dir(scratch), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scratch, []byte("package scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := includeUntrackedRSIFiles(context.Background(), repo); err != nil {
		t.Fatalf("includeUntrackedRSIFiles() error = %v", err)
	}
	paths := splitNUL([]byte(runGit(t, repo, "diff", "--name-only", "-z", "HEAD")))
	if err := validateRSIChanges(paths); err != nil {
		t.Fatalf("validateRSIChanges(%#v) rejected a new Go test after collection: %v", paths, err)
	}
	wantPaths := []string{".agents/skills/new-guidance/SKILL.md", "internal/workspace/new_test.go", "internal/workspace/tool.go"}
	if len(paths) != len(wantPaths) {
		t.Fatalf("changed paths = %#v, want %#v", paths, wantPaths)
	}
	for i := range wantPaths {
		if paths[i] != wantPaths[i] {
			t.Fatalf("changed paths = %#v, want %#v", paths, wantPaths)
		}
	}
}

func TestFocusedTestCommandsRunChangedTestPackagesOnceInOrder(t *testing.T) {
	commands := focusedTestCommands([]string{
		"internal/agent/z_test.go",
		"internal/rsi/runner_test.go",
		"internal/agent/a_test.go",
		"internal/agent/workflow_policy.go",
	})
	if len(commands) != 2 {
		t.Fatalf("focusedTestCommands() returned %d commands, want 2: %#v", len(commands), commands)
	}
	wantDirs := []string{"./internal/agent", "./internal/rsi"}
	for i, want := range wantDirs {
		if commands[i].Program != "go" || len(commands[i].Args) != 2 || commands[i].Args[0] != "test" || commands[i].Args[1] != want {
			t.Errorf("commands[%d] = %#v, want go test %s", i, commands[i], want)
		}
	}
}

func TestSnapshotWorkspaceExcludesBenchmarkDataAndParentGitHistory(t *testing.T) {
	source := t.TempDir()
	runGit(t, source, "init")
	runGit(t, source, "config", "user.name", "test")
	runGit(t, source, "config", "user.email", "test@example.invalid")
	write := func(relative, content string) {
		t.Helper()
		path := filepath.Join(source, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n")
	write("evals/tasks/target.json", "target task details")
	write("docs/RSI_METHOD_COMPARISON.md", "general public methodology")
	runGit(t, source, "add", "-A")
	runGit(t, source, "commit", "-m", "initial")
	write("main.go", "package main // current uncommitted source\n")
	write("README.md", "untracked source note\n")

	candidate := filepath.Join(t.TempDir(), "candidate")
	if err := snapshotWorkspace(context.Background(), source, candidate); err != nil {
		t.Fatalf("snapshotWorkspace() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(candidate, "evals", "tasks", "target.json")); !os.IsNotExist(err) {
		t.Fatalf("candidate contains benchmark input, stat error = %v", err)
	}
	for _, relative := range []string{"main.go", "README.md", "docs/RSI_METHOD_COMPARISON.md"} {
		if _, err := os.Stat(filepath.Join(candidate, filepath.FromSlash(relative))); err != nil {
			t.Errorf("candidate is missing source file %s: %v", relative, err)
		}
	}
	mainSource, err := os.ReadFile(filepath.Join(candidate, "main.go"))
	if err != nil || string(mainSource) != "package main // current uncommitted source\n" {
		t.Fatalf("candidate main.go = %q, error = %v", mainSource, err)
	}
	if _, err := os.Stat(filepath.Join(candidate, ".git")); err != nil {
		t.Fatalf("candidate has no isolated git repository: %v", err)
	}
	count := runGit(t, candidate, "rev-list", "--all", "--count")
	if got, err := strconv.Atoi(strings.TrimSpace(count)); err != nil || got != 0 {
		t.Fatalf("candidate inherited parent commits: count=%q, error=%v", count, err)
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
	return string(output)
}
