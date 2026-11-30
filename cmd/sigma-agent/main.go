package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sdaAlbert/sigma-agent/internal/agent"
	"github.com/sdaAlbert/sigma-agent/internal/buildinfo"
	"github.com/sdaAlbert/sigma-agent/internal/config"
	modelconfig "github.com/sdaAlbert/sigma-agent/internal/model"
	"github.com/sdaAlbert/sigma-agent/internal/pkgmgr"
	"github.com/sdaAlbert/sigma-agent/internal/server"
	"github.com/sdaAlbert/sigma-agent/internal/sigmahome"
	"github.com/sdaAlbert/sigma-agent/internal/tracecontext"
	"github.com/sdaAlbert/sigma-agent/internal/workflow"
	workspaceagent "github.com/sdaAlbert/sigma-agent/internal/workspace"
)

func main() {
	serve := flag.Bool("serve", false, "run the HTTP/SSE task service")
	indexMemory := flag.Bool("index-memory", false, "synchronize repository memory into Qdrant")
	repoArg := flag.String("repo", "", "workspace folder to work in (defaults to the current directory)")
	configPath := flag.String("config", "config.json", "JSON file with tunable runtime limits")
	commandMode := flag.String("command-execution-mode", "", "override config: run commands on the host or in Docker (host|docker)")
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address when --serve is enabled")
	maxConcurrent := flag.Int("max-concurrent", 2, "maximum concurrent agent tasks when --serve is enabled")
	task := flag.String("task", "", "coding task text for the agent (not a file path), or an additional instruction when resuming")
	interactive := flag.Bool("interactive", false, "start a persistent terminal conversation (default when no task or resume is given)")
	tui := flag.Bool("tui", false, "start the integrated terminal UI for setup and Agent interaction")
	jsonOutput := flag.Bool("json", false, "write Agent lifecycle events and the final run result as JSONL to stdout")
	resumeID := flag.String("resume", "", "resume a persisted session by ID; omit --task to continue it")
	isolated := flag.Bool("isolated", false, "start a new Git session in a separate worktree")
	listSessions := flag.Bool("list-sessions", false, "list saved sessions for the selected repository")
	sessionDiff := flag.String("session-diff", "", "show the saved workspace diff for a session ID")
	exportPatch := flag.String("export-patch", "", "export a saved workspace patch as SESSION_ID=PATH")
	publishSession := flag.String("publish-session", "", "commit, push, and open a draft PR for an isolated session")
	publishBranch := flag.String("publish-branch", "", "new feature branch to publish")
	pullRequestTitle := flag.String("draft-pr-title", "", "draft pull request title used with --publish-session")
	pullRequestBody := flag.String("draft-pr-body", "", "draft pull request body used with --publish-session")
	pullRequestBase := flag.String("draft-pr-base", "", "base branch for the draft pull request")
	githubMCP := flag.Bool("github-mcp", true, "enable read-only GitHub MCP tools when credentials are configured (default true)")
	allowContainerNetwork := flag.Bool("allow-container-network", false, "advanced: allow container internet access at startup")
	maxTurns := flag.Int("max-turns", 0, "override config: maximum assistant turns")
	maxToolCalls := flag.Int("max-tool-calls", 0, "override config: maximum tool calls per task")
	contextTokens := flag.Int("context-tokens", 0, "override config: maximum estimated context tokens")
	contextCompactionTokens := flag.Int("context-compaction-tokens", 0, "override config: proactively compact context above this estimated token count")
	modelOutputTokens := flag.Int("model-output-tokens", 0, "override config: maximum model output tokens")
	modelArg := flag.String("model", "", "override saved/session model using provider/model-id syntax")
	showVersion := flag.Bool("version", false, "print the Sigma Agent version and exit")
	sessionID := flag.String("session-id", "", "use this id for a new session")
	eventFile := flag.String("event-file", "", "append agent lifecycle events to this JSONL file")
	messageFile := flag.String("message-file", "", "read durable task messages from this JSONL file")
	traceParent := flag.String("traceparent", "", "internal W3C trace context inherited from the task dispatcher")
	taskID := flag.String("task-id", "", "internal asynchronous task correlation ID")
	workerID := flag.String("worker-id", "", "internal worker handling the asynchronous task")
	installSource := flag.String("install", "", "install a package (npm:<name>, git:<repo>, or a local path) and exit")
	uninstallSource := flag.String("uninstall", "", "remove a package from the registry and exit")
	listInstalled := flag.Bool("list-packages", false, "list the installed packages and exit")
	listMCPServers := flag.Bool("list-mcp", false, "connect to the configured MCP servers, list their tools, and exit")
	validateExtensionPackage := flag.String("validate-extension-package", "", "statically validate a local extension package candidate and exit")
	localScope := flag.Bool("local", false, "install or remove the package in the project scope instead of the user scope")
	flag.Parse()
	contextSettingsExplicit := false
	flag.Visit(func(parsed *flag.Flag) {
		if parsed.Name == "context-tokens" || parsed.Name == "context-compaction-tokens" {
			contextSettingsExplicit = true
		}
	})
	if *showVersion {
		fmt.Printf("sigma-agent v%s\n", buildinfo.Version)
		return
	}
	if strings.TrimSpace(*validateExtensionPackage) != "" {
		result, validateErr := pkgmgr.ValidateExtensionPackage(context.Background(), *validateExtensionPackage)
		if validateErr != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent: extension package validation failed:", validateErr)
			os.Exit(1)
		}
		version := result.PackageVersion
		if version == "" {
			version = "no version"
		}
		fmt.Printf("Valid package candidate: %s@%s\n", result.PackageName, version)
		fmt.Printf("Command tools with valid declarations: %d\n", len(result.CommandTools))
		for _, name := range result.CommandTools {
			fmt.Printf("  command tool: %s\n", name)
		}
		fmt.Printf("JavaScript extension modules syntax-checked (not executed): %d\n", len(result.JavaScriptModules))
		for _, path := range result.JavaScriptModules {
			fmt.Printf("  extension: %s\n", path)
		}
		if len(result.TypeScriptModules) > 0 {
			fmt.Printf("TypeScript modules not checked (compile them to JavaScript first): %d\n", len(result.TypeScriptModules))
			for _, path := range result.TypeScriptModules {
				fmt.Printf("  TypeScript: %s\n", path)
			}
		}
		return
	}
	if *installSource != "" && *uninstallSource != "" {
		fmt.Fprintln(os.Stderr, "sigma-agent: --install and --uninstall cannot be combined")
		os.Exit(2)
	}
	if *installSource != "" || *uninstallSource != "" || *listInstalled || *listMCPServers {
		if err := runPackageCommand(*installSource, *uninstallSource, *listInstalled, *listMCPServers, *localScope, ""); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", err)
			os.Exit(1)
		}
		return
	}
	runtimeConfig, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sigma-agent:", err)
		os.Exit(2)
	}
	if strings.TrimSpace(*commandMode) != "" {
		runtimeConfig.CommandExecutionMode = strings.TrimSpace(*commandMode)
	}
	requestedModel := modelconfig.Selection{}
	modelExplicit := false
	if strings.TrimSpace(*modelArg) != "" {
		selection, action, modelErr := parseModelCommand(*modelArg, nil)
		if modelErr != nil || action != "switch" {
			if modelErr == nil {
				modelErr = errors.New("--model requires provider/model-id syntax")
			}
			fmt.Fprintln(os.Stderr, "sigma-agent:", modelErr)
			os.Exit(2)
		}
		requestedModel = selection
		modelExplicit = true
	}
	if *maxTurns > 0 {
		runtimeConfig.MaxTurns = *maxTurns
	}
	if *maxToolCalls > 0 {
		runtimeConfig.MaxToolCalls = *maxToolCalls
	}
	if *contextTokens > 0 {
		runtimeConfig.MaxContextTokens = *contextTokens
		if runtimeConfig.ContextCompactionThresholdTokens > *contextTokens {
			runtimeConfig.ContextCompactionThresholdTokens = *contextTokens
		}
	}
	if *contextCompactionTokens > 0 {
		runtimeConfig.ContextCompactionThresholdTokens = *contextCompactionTokens
	}
	if *modelOutputTokens > 0 {
		runtimeConfig.ModelOutputTokens = *modelOutputTokens
	}
	if err := runtimeConfig.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "sigma-agent: invalid runtime config:", err)
		os.Exit(2)
	}
	if *indexMemory {
		workspacePath, pathErr := resolveWorkspacePath(*repoArg)
		if pathErr != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", pathErr)
			os.Exit(1)
		}
		var memoryCount int
		if runtimeConfig.MemoryFile != "" {
			memoryCount, err = workspaceagent.IndexProjectMemoryFile(runtimeConfig.MemoryFile, runtimeConfig.MemoryRepositoryID)
		} else {
			memoryCount, err = workspaceagent.IndexRepositoryMemory(workspacePath)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", err)
			os.Exit(1)
		}
		fmt.Printf("Indexed %d repository memory entries into Qdrant.\n", memoryCount)
		return
	}
	if *tui && *serve {
		fmt.Fprintln(os.Stderr, "sigma-agent: --tui cannot be combined with --serve")
		os.Exit(2)
	}
	if *serve {
		if err := server.ListenAndServeWithCommandMode(*addr, *maxConcurrent, *configPath, strings.TrimSpace(*commandMode)); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", err)
			os.Exit(1)
		}
		return
	}
	sessionOperation := *listSessions || *sessionDiff != "" || *exportPatch != "" || *publishSession != ""
	if sessionOperation && (*tui || *interactive || strings.TrimSpace(*task) != "" || strings.TrimSpace(*resumeID) != "") {
		fmt.Fprintln(os.Stderr, "sigma-agent: session inspection and publishing commands cannot be combined with an Agent run")
		os.Exit(2)
	}
	interactiveMode := shouldStartInteractive(*tui, *interactive, *task, *resumeID, sessionOperation)
	if *jsonOutput && interactiveMode {
		fmt.Fprintln(os.Stderr, "sigma-agent: --json requires a one-shot --task or --resume invocation; interactive mode is not supported")
		os.Exit(2)
	}
	if *allowContainerNetwork {
		runtimeConfig.AllowContainerNetwork = true
	}
	if interactiveMode {
		workspacePath, pathErr := resolveWorkspacePath(*repoArg)
		if pathErr != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", pathErr)
			os.Exit(1)
		}
		selection := requestedModel
		if !modelExplicit {
			selection, err = modelconfig.LoadDefaultSelection()
			if err != nil {
				fmt.Fprintln(os.Stderr, "sigma-agent:", err)
				os.Exit(1)
			}
		}
		if selection.Provider == "" {
			selection = modelconfig.Selection{Provider: "minimax", Model: modelconfig.DefaultModel("minimax")}
		}
		setup := interactiveSetupOptions{
			workspace: workspacePath, sessionID: *sessionID, resumeID: *resumeID,
			allowNetwork:               runtimeConfig.AllowContainerNetwork,
			deepSeekThinking:           runtimeConfig.DeepSeekThinkingEnabled,
			modelReasoningEffort:       runtimeConfig.ModelReasoningEffort,
			maxContextTokens:           runtimeConfig.MaxContextTokens,
			modelOutputTokens:          runtimeConfig.ModelOutputTokens,
			contextCompactionTokens:    runtimeConfig.ContextCompactionThresholdTokens,
			contextKeepRecentTokens:    runtimeConfig.ContextKeepRecentTokens,
			summaryTokens:              runtimeConfig.SummaryTokens,
			configuredCompactionTokens: runtimeConfig.ContextCompactionThresholdTokens,
			configuredKeepRecentTokens: runtimeConfig.ContextKeepRecentTokens,
			configuredSummaryTokens:    runtimeConfig.SummaryTokens,
			contextSettingsExplicit:    contextSettingsExplicit,
			projectInstructionsFile:    runtimeConfig.ProjectInstructionsFile,
			githubMCP:                  *githubMCP, model: selection, modelExplicit: modelExplicit,
			initialPrompt: *task,
		}
		if err := startTUI(setup, func(options interactiveSetupOptions, bridge *tuiBridge) error {
			runConfig := runtimeConfig
			runConfig.AllowContainerNetwork = options.allowNetwork
			runConfig.DeepSeekThinkingEnabled = options.deepSeekThinking
			runConfig.ContextCompactionThresholdTokens = options.contextCompactionTokens
			runConfig.ContextKeepRecentTokens = options.contextKeepRecentTokens
			runConfig.SummaryTokens = options.summaryTokens
			if options.modelReasoningEffort != "" {
				runConfig.ModelReasoningEffort = options.modelReasoningEffort
			}
			return run(options.workspace, options.initialPrompt, runConfig, options.resumeID, options.githubMCP, options.sessionID, *eventFile, *messageFile, "", "", "", true, false, options.model, options.modelExplicit, nil, bridge, *isolated)
		}); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", err)
			os.Exit(1)
		}
		return
	}
	workspacePath, err := resolveWorkspacePath(*repoArg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sigma-agent:", err)
		os.Exit(1)
	}
	if *listSessions || *sessionDiff != "" || *exportPatch != "" {
		if err := inspectSessions(workspacePath, *listSessions, *sessionDiff, *exportPatch); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", err)
			os.Exit(1)
		}
		return
	}
	if *publishSession != "" {
		if err := publishIsolatedSession(workspacePath, *publishSession, *publishBranch, *pullRequestTitle, *pullRequestBody, *pullRequestBase); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(workspacePath, *task, runtimeConfig, *resumeID, *githubMCP, *sessionID, *eventFile, *messageFile, *traceParent, *taskID, *workerID, interactiveMode, *jsonOutput, requestedModel, modelExplicit, nil, nil, *isolated); err != nil {
		fmt.Fprintln(os.Stderr, "sigma-agent:", err)
		os.Exit(1)
	}
}

func shouldStartInteractive(tui, interactive bool, task, resumeID string, sessionOperation bool) bool {
	return tui || interactive || (strings.TrimSpace(task) == "" && strings.TrimSpace(resumeID) == "" && !sessionOperation)
}

func inspectSessions(repository string, list bool, diffID, exportSpec string) error {
	workingDir, err := os.Getwd()
	if err != nil {
		return err
	}
	if list {
		seen := make(map[string]bool)
		for _, directory := range sessionDirectories(workingDir) {
			store, err := agent.NewFileSessionStore(directory)
			if err != nil {
				return err
			}
			sessions, err := store.List()
			if err != nil {
				return err
			}
			for _, saved := range sessions {
				if seen[saved.ID] {
					continue
				}
				workspace, _, _, err := savedSessionWorkspace(store.Directory, repository, saved.ID)
				if err == nil {
					seen[saved.ID] = true
					fmt.Printf("%s\t%s\t%s\n", saved.ID, saved.UpdatedAt.Format(time.RFC3339), workspace)
				}
			}
		}
		return nil
	}
	if exportSpec != "" {
		var ok bool
		diffID, exportSpec, ok = strings.Cut(exportSpec, "=")
		if !ok || diffID == "" || exportSpec == "" {
			return errors.New("--export-patch expects SESSION_ID=PATH")
		}
	}
	if diffID == "" {
		return errors.New("choose --list-sessions, --session-diff SESSION_ID, or --export-patch SESSION_ID=PATH")
	}
	workspace, baseCommit, _, err := savedSessionWorkspace(sessionDirectoryForID(workingDir, diffID), repository, diffID)
	if err != nil {
		return err
	}
	patch, err := workspaceagent.WorkspaceDiff(workspace, baseCommit)
	if err != nil {
		return fmt.Errorf("collect session diff: %w", err)
	}
	if exportSpec != "" {
		if !filepath.IsAbs(exportSpec) {
			exportSpec = filepath.Join(repository, exportSpec)
		}
		if err := os.WriteFile(exportSpec, []byte(patch), 0o600); err != nil {
			return fmt.Errorf("export session patch: %w", err)
		}
		fmt.Println(exportSpec)
		return nil
	}
	fmt.Print(patch)
	return nil
}

func sessionDirectories(workingDir string) []string {
	return []string{sigmahome.Sessions(workingDir), filepath.Join(workingDir, "var", "sessions")}
}

func sessionDirectoryForID(workingDir, id string) string {
	if !agent.ValidSessionID(id) {
		return sigmahome.Sessions(workingDir)
	}
	for _, directory := range sessionDirectories(workingDir) {
		if _, err := os.Stat(filepath.Join(directory, id+".json")); err == nil {
			return directory
		}
	}
	return sigmahome.Sessions(workingDir)
}

func savedSessionWorkspace(sessionsDir, repository, id string) (string, string, string, error) {
	if !agent.ValidSessionID(id) {
		return "", "", "", errors.New("invalid session ID")
	}
	metadataPath := filepath.Join(sessionsDir, id, "metadata.json")
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		return "", "", "", fmt.Errorf("read session metadata: %w", err)
	}
	var metadata struct {
		Repo           string `json:"repo"`
		StartingCommit string `json:"starting_commit"`
		WorkspaceMode  string `json:"workspace_mode"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		return "", "", "", fmt.Errorf("decode session metadata: %w", err)
	}
	if filepath.Clean(metadata.Repo) != filepath.Clean(repository) {
		return "", "", "", errors.New("session belongs to a different repository")
	}
	workspace := repository
	if metadata.WorkspaceMode == "isolated" {
		workspace = filepath.Join(sessionsDir, id, "workspace")
	}
	if _, err := os.Stat(workspace); err != nil {
		return "", "", "", fmt.Errorf("session workspace is unavailable: %w", err)
	}
	return workspace, metadata.StartingCommit, metadata.WorkspaceMode, nil
}

func publishIsolatedSession(repository, sessionID, branch, title, body, base string) error {
	workingDir, err := os.Getwd()
	if err != nil {
		return err
	}
	sessionsDir := sessionDirectoryForID(workingDir, sessionID)
	workspace, _, mode, err := savedSessionWorkspace(sessionsDir, repository, sessionID)
	if err != nil {
		return err
	}
	if mode != "isolated" {
		return errors.New("publishing is only available for an isolated session worktree")
	}
	branch = strings.TrimSpace(branch)
	if branch == "" || strings.EqualFold(branch, "main") || strings.EqualFold(branch, "master") || strings.HasPrefix(branch, "-") {
		return errors.New("choose a new feature branch, not main or master")
	}
	if checked, checkErr := gitOutput(workspace, "check-ref-format", "--branch", branch); checkErr != nil || strings.TrimSpace(checked) != branch {
		return fmt.Errorf("invalid feature branch %q", branch)
	}
	title = strings.TrimSpace(title)
	if title == "" || strings.ContainsAny(title, "\r\n\x00") {
		return errors.New("--draft-pr-title must be a non-empty single line")
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("--draft-pr-body is required")
	}
	if base == "" {
		defaultRef, defaultErr := gitOutput(repository, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
		if defaultErr != nil {
			return errors.New("could not determine the base branch; pass --draft-pr-base")
		}
		base = strings.TrimPrefix(strings.TrimSpace(defaultRef), "origin/")
	}
	if err := validateFeatureBranch(repository, workspace, branch, base); err != nil {
		return err
	}
	current, err := gitOutput(workspace, "branch", "--show-current")
	if err != nil {
		return err
	}
	if strings.TrimSpace(current) == "" {
		if _, err := gitOutput(workspace, "checkout", "-b", branch); err != nil {
			return fmt.Errorf("create feature branch: %w", err)
		}
	} else if strings.TrimSpace(current) != branch {
		return fmt.Errorf("session is already on branch %q", strings.TrimSpace(current))
	}
	if _, err := gitOutput(workspace, "add", "--all"); err != nil {
		return fmt.Errorf("stage isolated session changes: %w", err)
	}
	status, err := gitOutput(workspace, "status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) != "" {
		if _, err := gitOutput(workspace, "commit", "-m", title); err != nil {
			return fmt.Errorf("commit isolated session changes: %w", err)
		}
	}
	commit, err := gitOutput(workspace, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	remoteBranch, err := gitOutput(repository, "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		return fmt.Errorf("check remote feature branch: %w", err)
	}
	if err := pushFeatureBranch(workspace, branch, strings.TrimSpace(commit), remoteBranch); err != nil {
		return err
	}
	remoteURL, err := gitOutput(repository, "remote", "get-url", "origin")
	if err != nil {
		return err
	}
	owner, repositoryName, err := githubRepositoryFromRemote(strings.TrimSpace(remoteURL))
	if err != nil {
		return err
	}
	client, err := agent.StartGitHubMCPForDraftPR(context.Background(), agent.GitHubPullRequestScope{Owner: owner, Repository: repositoryName, HeadBranch: branch, BaseBranch: base})
	if err != nil {
		return err
	}
	defer client.Close()
	arguments, err := json.Marshal(map[string]any{
		"owner": owner, "repo": repositoryName, "head": branch, "base": base,
		"title": title, "body": body, "draft": true,
	})
	if err != nil {
		return err
	}
	result, err := client.CallTool(context.Background(), "create_pull_request", arguments)
	if err != nil {
		if isExistingPullRequestError(err.Error() + " " + result) {
			fmt.Printf("Updated %s; GitHub reports that a pull request already exists for this branch and base.\n%s\n", branch, result)
			return nil
		}
		return fmt.Errorf("create draft pull request: %w", err)
	}
	fmt.Printf("Published %s and opened a draft pull request.\n%s\n", branch, result)
	return nil
}

func pushFeatureBranch(workspace, branch, commit, remoteBranch string) error {
	remoteBranch = strings.TrimSpace(remoteBranch)
	if remoteBranch != "" {
		remoteFields := strings.Fields(remoteBranch)
		if len(remoteFields) == 0 {
			return errors.New("GitHub returned an invalid remote feature branch reference")
		}
		remoteCommit := remoteFields[0]
		if remoteCommit != commit {
			if _, err := gitOutput(workspace, "merge-base", "--is-ancestor", remoteCommit, commit); err != nil {
				return errors.New("remote feature branch has commits not present in this session; refusing a non-fast-forward update")
			}
		}
	}
	if _, err := gitOutput(workspace, "push", "--set-upstream", "origin", branch+":"+branch); err != nil {
		return fmt.Errorf("push feature branch: %w", err)
	}
	return nil
}

func isExistingPullRequestError(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "pull request already exists") || strings.Contains(message, "a pull request already exists")
}

func validateFeatureBranch(repository, workspace, branch, base string) error {
	if branch == base {
		return errors.New("feature branch and PR base branch must differ")
	}
	if _, err := gitOutput(repository, "remote", "get-url", "origin"); err != nil {
		return errors.New("publishing requires a GitHub origin remote")
	}
	for _, protected := range []string{"main", "master", "develop", "trunk"} {
		if strings.EqualFold(branch, protected) {
			return fmt.Errorf("refusing to publish protected branch %q", branch)
		}
	}
	if _, err := gitOutput(repository, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		current, branchErr := gitOutput(workspace, "branch", "--show-current")
		if branchErr != nil || strings.TrimSpace(current) != branch {
			return fmt.Errorf("local branch %q already exists", branch)
		}
	}
	return nil
}

func githubRepositoryFromRemote(remote string) (string, string, error) {
	path := ""
	if strings.HasPrefix(remote, "git@github.com:") {
		path = strings.TrimPrefix(remote, "git@github.com:")
	} else {
		parsed, err := url.Parse(remote)
		if err != nil || !strings.EqualFold(parsed.Hostname(), "github.com") {
			return "", "", errors.New("draft PR publishing currently requires an origin remote hosted on github.com")
		}
		path = strings.TrimPrefix(parsed.Path, "/")
	}
	parts := strings.Split(strings.TrimSuffix(path, ".git"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", errors.New("origin remote must identify a GitHub owner and repository")
	}
	return parts[0], parts[1], nil
}

func resolveWorkspacePath(repoArg string) (string, error) {
	workspacePath := strings.TrimSpace(repoArg)
	if workspacePath == "" {
		var err error
		workspacePath, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	workspacePath, err := filepath.Abs(workspacePath)
	if err != nil {
		return "", fmt.Errorf("resolve workspace path: %w", err)
	}
	info, err := os.Stat(workspacePath)
	if err != nil {
		return "", fmt.Errorf("resolve workspace folder: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("workspace path must be a directory")
	}
	return workspacePath, nil
}

func run(workspaceArg, task string, runtimeConfig config.Runtime, resumeID string, githubMCP bool, requestedSessionID, requestedEventFile, requestedMessageFile, requestedTraceParent, requestedTaskID, requestedWorkerID string, interactive, jsonOutput bool, requestedModel modelconfig.Selection, modelExplicit bool, setupInput *bufio.Scanner, tui *tuiBridge, isolationOptions ...bool) error {
	workspacePath, err := filepath.Abs(workspaceArg)
	if err != nil {
		return fmt.Errorf("resolve workspace path: %w", err)
	}
	if info, statErr := os.Stat(workspacePath); statErr != nil || !info.IsDir() {
		if statErr != nil {
			return fmt.Errorf("resolve workspace folder: %w", statErr)
		}
		return errors.New("workspace path must be a directory")
	}
	gitDiffAvailable := workspaceagent.HasGitCommit(workspacePath)
	isolated := len(isolationOptions) > 0 && isolationOptions[0]
	workingDir, err := os.Getwd()
	if err != nil {
		return err
	}
	baseDir := sigmahome.Runs(workingDir)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return err
	}
	sessionsDir := sessionDirectoryForID(workingDir, resumeID)
	store, err := agent.NewFileSessionStore(sessionsDir)
	if err != nil {
		return err
	}
	runID, err := newRunID()
	if err != nil {
		return err
	}
	var runTrace tracecontext.Context
	if strings.TrimSpace(requestedTraceParent) != "" {
		parentTrace, parseErr := tracecontext.ParseTraceparent(requestedTraceParent)
		if parseErr != nil {
			return fmt.Errorf("parse inherited trace context: %w", parseErr)
		}
		runTrace, err = tracecontext.Child(parentTrace)
	} else {
		runTrace, err = tracecontext.New()
	}
	if err != nil {
		return err
	}
	runDir := filepath.Join(baseDir, runID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}
	sessionID := strings.TrimSpace(resumeID)
	newSession := sessionID == ""
	activeModelSelection := requestedModel
	if activeModelSelection.Provider == "" {
		activeModelSelection, err = defaultModelSelection()
		if err != nil {
			return err
		}
	}
	if newSession {
		sessionID = strings.TrimSpace(requestedSessionID)
		if sessionID == "" {
			sessionID = runID
		}
		if !agent.ValidSessionID(sessionID) {
			return errors.New("invalid requested session id")
		}
	} else if !agent.ValidSessionID(sessionID) {
		return errors.New("invalid session id")
	}
	sessionLease, err := store.AcquireSession(sessionID)
	if err != nil {
		return err
	}
	defer sessionLease.Close()
	sessionDir := filepath.Join(sessionsDir, sessionID)
	workspace := workspacePath
	var restoredSnapshot *agent.SessionSnapshot
	if !newSession {
		snapshot, loadErr := store.Load(sessionID)
		if loadErr != nil {
			return fmt.Errorf("load session %s: %w", sessionID, loadErr)
		}
		restoredSnapshot = &snapshot
	}
	startingCommit := ""
	workspaceMode := "direct"
	var runErr error
	if newSession {
		if gitDiffAvailable {
			commit, commitErr := gitOutput(workspacePath, "rev-parse", "HEAD")
			if commitErr != nil {
				return commitErr
			}
			startingCommit = strings.TrimSpace(commit)
		}
		if isolated {
			if !gitDiffAvailable {
				return errors.New("--isolated requires a Git repository with at least one commit")
			}
			workspaceMode = "isolated"
			workspace = filepath.Join(sessionDir, "workspace")
			if err := os.MkdirAll(sessionDir, 0o700); err != nil {
				return err
			}
			if _, err := gitOutput(workspacePath, "worktree", "add", "--detach", workspace, startingCommit); err != nil {
				return fmt.Errorf("create isolated session worktree: %w", err)
			}
		}
		if err := os.MkdirAll(sessionDir, 0o700); err != nil {
			return err
		}
		metadata, _ := json.MarshalIndent(map[string]any{
			"repo": workspacePath, "starting_commit": startingCommit,
			"git_diff_available": gitDiffAvailable,
			"workspace_mode":     workspaceMode,
			"model_provider":     activeModelSelection.Provider, "model_id": activeModelSelection.Model,
		}, "", "  ")
		if err := os.WriteFile(filepath.Join(sessionDir, "metadata.json"), metadata, 0o600); err != nil {
			return err
		}
	} else {
		var metadata struct {
			Repo             string `json:"repo"`
			StartingCommit   string `json:"starting_commit"`
			GitDiffAvailable *bool  `json:"git_diff_available"`
			WorkspaceMode    string `json:"workspace_mode"`
			ModelProvider    string `json:"model_provider"`
			ModelID          string `json:"model_id"`
		}
		data, err := os.ReadFile(filepath.Join(sessionDir, "metadata.json"))
		if err != nil {
			return fmt.Errorf("read session metadata: %w", err)
		}
		if err := json.Unmarshal(data, &metadata); err != nil {
			return fmt.Errorf("decode session metadata: %w", err)
		}
		if filepath.Clean(metadata.Repo) != filepath.Clean(workspacePath) {
			return errors.New("resume workspace does not match the session's original folder")
		}
		if metadata.WorkspaceMode != "direct" {
			// Keep support for resuming sessions created before the direct-workspace
			// migration. New sessions always use the current folder as the workspace.
			workspaceMode = "isolated"
			workspace = filepath.Join(sessionDir, "workspace")
		}
		if !modelExplicit && metadata.ModelProvider != "" && metadata.ModelID != "" {
			activeModelSelection = modelconfig.Selection{Provider: metadata.ModelProvider, Model: metadata.ModelID}
		}
		if !modelExplicit && restoredSnapshot != nil {
			if providerText, modelID, ok := strings.Cut(restoredSnapshot.ModelID, "/"); ok {
				if provider, valid := modelconfig.NormalizeProvider(providerText); valid && modelID != "" {
					activeModelSelection = modelconfig.Selection{Provider: provider, Model: modelID}
				}
			}
		}
		startingCommit = metadata.StartingCommit
		if metadata.GitDiffAvailable != nil {
			gitDiffAvailable = *metadata.GitDiffAvailable
		} else {
			gitDiffAvailable = startingCommit != ""
		}
		if _, err := os.Stat(workspace); err != nil {
			return fmt.Errorf("session workspace is unavailable; start a new task or restore the workspace: %w", err)
		}
		if gitDiffAvailable {
			worktreeRoot, gitErr := gitOutput(workspace, "rev-parse", "--show-toplevel")
			if gitErr != nil || filepath.Clean(strings.TrimSpace(worktreeRoot)) != filepath.Clean(workspace) {
				return errors.New("session workspace is not the original Git worktree")
			}
		}
	}
	if workspaceMode == "isolated" {
		message := "This task is using its own Git worktree at " + workspace
		if tui != nil {
			tui.notice(message)
		} else if !jsonOutput {
			fmt.Fprintln(os.Stderr, "[workspace]", message)
		}
	}
	memorySourceHash := ""
	if runtimeConfig.MemoryFile != "" {
		memorySourceHash, err = workspaceagent.CopyProjectMemoryFromFile(runtimeConfig.MemoryFile, workspace, runtimeConfig.MemoryRepositoryID)
		if err != nil {
			return fmt.Errorf("load configured shared memory into active workspace: %w", err)
		}
	}
	toolOutputStore, err := agent.NewFileToolOutputStore(filepath.Join(sessionDir, "tool_outputs"))
	if err != nil {
		return err
	}
	var checkpoints *workspaceagent.WorkspaceCheckpoints
	if manager, checkpointErr := workspaceagent.NewWorkspaceCheckpoints(workspace, sessionID); checkpointErr != nil {
		if workspaceagent.IsGitRepository(workspace) {
			fmt.Fprintln(os.Stderr, "sigma-agent: code checkpoints unavailable:", checkpointErr)
		}
	} else {
		checkpoints = manager
		if _, _, err := checkpoints.Create(context.Background(), "session start", 0); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent: warning: could not create initial code checkpoint:", err)
		}
	}

	tracePath := filepath.Join(runDir, "trace.jsonl")
	if requestedEventFile != "" {
		tracePath = requestedEventFile
		if err := os.MkdirAll(filepath.Dir(tracePath), 0o700); err != nil {
			return err
		}
	}
	traceFile, err := os.OpenFile(tracePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer traceFile.Close()
	authorizationLogPath := filepath.Join(sessionDir, "authorizations.jsonl")
	authorizationLog, err := os.OpenFile(authorizationLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open session authorization log: %w", err)
	}
	defer authorizationLog.Close()
	var traceMu sync.Mutex
	var stdoutMu sync.Mutex
	var workflowHost *workflow.Host
	runStarted := time.Now()
	eventSink := func(event agent.Event) {
		if event.At.IsZero() {
			event.At = time.Now().UTC()
		}
		if event.TraceID == "" {
			event.TraceID = runTrace.TraceID
		}
		if event.SpanID == "" {
			event.SpanID = runTrace.SpanID
			event.ParentSpanID = runTrace.ParentSpanID
		}
		if event.TaskID == "" {
			event.TaskID = requestedTaskID
		}
		if event.RunID == "" {
			event.RunID = runID
		}
		if event.WorkerID == "" {
			event.WorkerID = requestedWorkerID
		}
		traceMu.Lock()
		_ = json.NewEncoder(traceFile).Encode(event)
		traceMu.Unlock()
		if checkpoints != nil && event.Type == "tool_execution_end" && event.Status == "completed" && isCheckpointMutationTool(event.Tool) {
			if checkpoint, created, checkpointErr := checkpoints.Create(context.Background(), event.Tool, event.Turn); checkpointErr != nil {
				fmt.Fprintln(os.Stderr, "sigma-agent: warning: could not save code checkpoint:", checkpointErr)
			} else if created {
				message := "Code checkpoint saved: " + checkpoint.ID
				if tui != nil {
					tui.notice(message)
				} else if !jsonOutput {
					fmt.Fprintln(os.Stderr, "[checkpoint]", checkpoint.ID)
				}
			}
		}
		if jsonOutput {
			stdoutMu.Lock()
			protocolEvent := event
			protocolEvent.Args = nil
			protocolEvent.ResultSummary = ""
			protocolEvent.ResultOutput = ""
			protocolEvent.ToolCallID = ""
			protocolEvent.Status = ""
			protocolEvent.CompactionSummary = ""
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"protocol_version": 1, "type": "agent_event", "event": protocolEvent})
			stdoutMu.Unlock()
		} else if tui != nil {
			tui.sendEvent(event)
		} else if event.Type == "model_text_delta" {
			_, _ = io.WriteString(os.Stdout, event.Text)
		} else if event.Type == "tool_execution_start" {
			fmt.Fprintf(os.Stderr, "\n[tool] %s started\n", event.Tool)
		} else if event.Type == "tool_execution_end" {
			fmt.Fprintf(os.Stderr, "[tool] %s finished (%d ms)\n", event.Tool, event.Duration)
		} else if event.Error != "" {
			fmt.Fprintf(os.Stderr, "\n[%s] %s\n", event.Type, event.Error)
		}
		if workflowHost != nil {
			if projected, ok := workflowEvent(event); ok {
				workflowHost.Dispatch(projected)
			}
		}
	}
	authorizationAudit := func(event agent.Event) error {
		if event.TraceID == "" {
			event.TraceID = runTrace.TraceID
		}
		if event.SpanID == "" {
			event.SpanID = runTrace.SpanID
			event.ParentSpanID = runTrace.ParentSpanID
		}
		event.TaskID, event.RunID, event.WorkerID = requestedTaskID, runID, requestedWorkerID
		var auditErr error
		event, auditErr = appendAuthorizationAuditEvent(event, sessionID, authorizationLog, traceFile, &traceMu)
		if auditErr != nil {
			return auditErr
		}
		if jsonOutput {
			stdoutMu.Lock()
			defer stdoutMu.Unlock()
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"protocol_version": 1, "type": "agent_event", "event": event})
		}
		return nil
	}

	model, err := modelconfig.NewConfigured(activeModelSelection)
	if err != nil {
		return err
	}
	configureModelRuntime(model, runtimeConfig)
	backgroundTasks, err := workspaceagent.NewBackgroundCommandManager(workspace, runtimeConfig.CommandExecutionImage, filepath.Join(sessionDir, "background_tasks"), startingCommit, runtimeConfig.AllowContainerNetwork)
	if err != nil {
		return fmt.Errorf("configure background task manager: %w", err)
	}
	tools, err := workspaceagent.BuiltinToolsWithChangeContractMode(workspace, runtimeConfig.MaxRetrievalQueryBytes, model, toolOutputStore, backgroundTasks, runtimeConfig.AllowContainerNetwork, runtimeConfig.MemoryRepositoryID, runtimeConfig.MemorySearchBackend, runtimeConfig.RequireChangeContractBeforeWrite, startingCommit)
	if err != nil {
		return err
	}
	if runtimeConfig.MemoryEnabled {
		tools = append(tools, workspaceagent.RememberProjectMemoryTool(workspace, runtimeConfig.MemoryFile, runtimeConfig.MemoryRepositoryID))
	}
	tools = append(tools, agent.CompactContextTool())
	tools = append(tools, agent.PriorSessionSearchTool(store, workspacePath, sessionID))
	var commandTools []agent.Tool
	var closeCommandSession func() error
	if interactive {
		commandTools, closeCommandSession, err = workspaceagent.CommandExecutionToolsForMode(workspace, runtimeConfig.CommandExecutionImage, backgroundTasks, runtimeConfig.CommandExecutionMode, runtimeConfig.AllowContainerNetwork, runtimeConfig.CommandFilesystemScope, true, startingCommit)
		if closeCommandSession != nil {
			defer func() {
				if closeErr := closeCommandSession(); closeErr != nil {
					fmt.Fprintf(os.Stderr, "sigma-agent: command session cleanup failed: %v\n", closeErr)
				}
			}()
		}
	} else {
		commandTools, closeCommandSession, err = workspaceagent.CommandExecutionToolsForMode(workspace, runtimeConfig.CommandExecutionImage, backgroundTasks, runtimeConfig.CommandExecutionMode, runtimeConfig.AllowContainerNetwork, runtimeConfig.CommandFilesystemScope, false, startingCommit)
		if closeCommandSession != nil {
			defer func() {
				if closeErr := closeCommandSession(); closeErr != nil {
					fmt.Fprintf(os.Stderr, "sigma-agent: command session cleanup failed: %v\n", closeErr)
				}
			}()
		}
	}
	if err != nil {
		return fmt.Errorf("configure command execution tool: %w", err)
	}
	tools = append(tools, commandTools...)
	tools = append(tools, agent.ReadToolOutputTool(toolOutputStore, runtimeConfig.MaxToolResultBytes))
	allPackageScopes, err := packageScopes(workspacePath)
	if err != nil {
		return fmt.Errorf("resolve package scopes: %w", err)
	}
	executableScopes, projectTrusted, trustErr := executablePackageScopes(allPackageScopes, workspacePath)
	if trustErr != nil && tui == nil {
		fmt.Fprintln(os.Stderr, "sigma-agent: project trust settings could not be read; project extensions and MCP servers remain disabled")
	}
	if !projectTrusted && projectHasExecutableResources(workspacePath) && tui == nil {
		fmt.Fprintln(os.Stderr, "sigma-agent: project extensions and MCP servers are disabled until this folder is trusted in the TUI with /trust")
	}
	var extensionPaths []string
	if !runtimeConfig.DisableWorkflowExtensions {
		extensionPaths, err = packageExtensions(executableScopes)
		if err != nil {
			return fmt.Errorf("discover workflow extensions: %w", err)
		}
	} else {
		fmt.Fprintln(os.Stderr, "sigma-agent: workflow extensions disabled by run config")
	}
	var extensionHandler workflow.Handler = consoleWorkflowHandler{}
	if tui != nil {
		extensionHandler = tui
	}
	workflowHost, closeWorkflow, err := workflow.LoadJavaScript(context.Background(), extensionPaths, extensionHandler)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sigma-agent: warning: workflow extensions are unavailable:", err)
		workflowHost = workflow.NewHost(extensionHandler)
		closeWorkflow = func() error { return nil }
	}
	defer func() {
		if err := closeWorkflow(); err != nil {
			fmt.Fprintln(os.Stderr, "sigma-agent: warning: close workflow extensions:", err)
		}
	}()
	var configuredCommandTools []agent.CommandPlugin
	for _, plugin := range runtimeConfig.CommandTools {
		configuredCommandTools = append(configuredCommandTools, agent.CommandPlugin{
			Name: plugin.Name, Description: plugin.Description, InputSchema: plugin.InputSchema,
			Command: plugin.Command, Args: append([]string(nil), plugin.Args...), ModifiesWorkspace: plugin.ModifiesWorkspace,
		})
	}
	commandContributions := agent.CommandPluginTools(workspace, configuredCommandTools)
	var packageContributions []agent.Tool
	if !runtimeConfig.DisableWorkflowExtensions {
		packageContributions, err = packageCommandTools(executableScopes, workspace)
		if err != nil {
			return fmt.Errorf("discover package command tools: %w", err)
		}
	}
	registerAgentTools(workflowHost, commandContributions)
	registerAgentTools(workflowHost, packageContributions)
	mcpTools, shutdownMCPServers, err := startConfiguredMCPServers(context.Background(), executableScopes, runtimeConfig.DisableConfiguredMCPServers)
	if runtimeConfig.DisableConfiguredMCPServers {
		fmt.Fprintln(os.Stderr, "sigma-agent: configured MCP servers disabled by run config")
	}
	if err != nil {
		// A broken MCP configuration must not take the session down. The
		// failure is reported and the run continues without those tools.
		fmt.Fprintln(os.Stderr, "sigma-agent: warning: MCP servers are unavailable:", err)
		shutdownMCPServers = func() {}
		mcpTools = nil
	}
	defer shutdownMCPServers()
	registerAgentTools(workflowHost, mcpTools)
	contributedSkills, err := packageSkills(allPackageScopes)
	if err != nil {
		return fmt.Errorf("load package skills: %w", err)
	}
	projectGuidance, err := workspaceagent.LoadProjectGuidanceWithProfile(workspace, contributedSkills, runtimeConfig.ProjectInstructionsFile)
	if err != nil {
		return fmt.Errorf("load repository skills and memory: %w", err)
	}
	projectGuidance.RequireChangeContract = runtimeConfig.RequireChangeContractBeforeWrite
	if !runtimeConfig.MemoryEnabled {
		projectGuidance.Memory = ""
		filtered := tools[:0]
		for _, registeredTool := range tools {
			if registeredTool.Definition.Name != "search_memory" && registeredTool.Definition.Name != "remember_memory" {
				filtered = append(filtered, registeredTool)
			}
		}
		tools = filtered
	}
	if !runtimeConfig.SkillsEnabled {
		projectGuidance.Skills = nil
	}
	if runtimeConfig.SkillsEnabled {
		tools = append(tools,
			projectGuidance.SkillSearchTool(),
			projectGuidance.SkillTool(),
			projectGuidance.SkillCreationTool(),
		)
	}
	if runtimeConfig.WebSearchEnabled {
		searchProvider, ok := model.(interface {
			WebSearch(context.Context, string) (string, error)
		})
		if !ok {
			return fmt.Errorf("web search is enabled but %s/%s does not provide native search; configure an explicit web_search provider", activeModelSelection.Provider, activeModelSelection.Model)
		}
		if runtimeConfig.WebSearchAuditFile != "" {
			auditPath := filepath.Join(workspacePath, runtimeConfig.WebSearchAuditFile)
			tools = append(tools, workspaceagent.WebSearchToolWithAudit(searchProvider.WebSearch, auditPath))
		} else {
			tools = append(tools, workspaceagent.WebSearchTool(searchProvider.WebSearch))
		}
	}
	githubMCPEnabled := githubMCP && agent.GitHubMCPConfigured()
	if githubMCPEnabled {
		client, err := agent.StartGitHubMCP(context.Background())
		if err != nil {
			return err
		}
		defer func() {
			if err := client.Close(); err != nil {
				fmt.Fprintln(os.Stderr, "warning: close GitHub MCP server:", err)
			}
		}()
		githubTools, err := client.Tools(context.Background())
		if err != nil {
			return err
		}
		registerAgentTools(workflowHost, githubTools)
	}
	tools = append(tools, workflowAgentTools(workflowHost, tools)...)
	registry, err := agent.NewToolRegistry(tools)
	if err != nil {
		return err
	}
	registry.ActivateRelevantTools(task)
	var session *agent.Session
	useMemorySearch := false
	for _, registeredTool := range tools {
		if registeredTool.Definition.Name == "search_memory" {
			useMemorySearch = true
			break
		}
	}
	if !useMemorySearch {
		projectGuidance.Memory = ""
	}
	var requiredSkills []string
	if runtimeConfig.SkillsEnabled {
		requiredSkills = projectGuidance.MatchingSkillNames(task)
	}
	systemPrompt := projectGuidance.SystemPromptWithRequiredSkills(codingSystemPrompt, requiredSkills)
	if runtimeConfig.SkillsEnabled && len(projectGuidance.Skills) == 0 {
		systemPrompt += "\n\nNo Agent Skills are currently installed. If the user explicitly asks to create or summarize reusable guidance as a project Skill, use create_skill; do not create one speculatively."
	}
	if runtimeConfig.CommandExecutionMode == "host" {
		systemPrompt += "\n\nCOMMAND EXECUTION MODE — HOST: run_command executes in the host shell, not Docker. It inherits the current user's environment, filesystem permissions, and network access, and can access files outside the selected workspace. On Windows use PowerShell syntax; on macOS/Linux use Bash syntax (or sh if Bash is unavailable). Use run_command with rg --files / rg -n for repository listing and code search when available; its tool description gives the detected host fallback. Keep search paths workspace-relative. Use only task-relevant host paths and programs. Docker image selection, prepare_environment, and background action=start are unavailable in this mode."
	} else {
		systemPrompt += "\n\nCOMMAND EXECUTION MODE — DOCKER: run_command executes Linux shell commands in Docker. The selected workspace is mounted writable at /workspace; other host directories are not mounted. Container network access is controlled by allow_container_network. Before testing an unfamiliar repository, inspect its Dockerfile/devcontainer, CI workflows, README, and dependency manifests. Use prepare_environment with the project's appropriate base image and a minimal setup_command only when a required system tool or library is missing. Prepared images and package caches persist. In an interactive session, reuse the existing command container; do not change images unless a required tool is missing."
	}
	if workspaceMode == "direct" {
		systemPrompt += "\n\nYou are working directly in the user's selected folder. File changes take effect there immediately. Preserve unrelated existing files and changes. If this folder has Git with a commit, review the diff before finishing; otherwise explain that Git diff is unavailable. Never revert user changes unless the user asks."
	}
	systemPrompt += "\n\nCONTEXT AND MEMORY: Sigma checkpoints older session history while retaining the full transcript. Use search with scope=session_history or prior_sessions to recover details from the current or earlier conversations. These are lexical excerpts; verify cited session and message indices. Project memory is separate under scope=memory. When the user explicitly asks you to remember a stable preference, correction, or project decision, save it immediately with remember_memory. Also save clear corrections that should change future behavior. Do not save temporary task details or facts already stated in repository instructions."
	if newSession {
		session = &agent.Session{ID: sessionID, System: systemPrompt, Store: store}
	} else {
		session, err = agent.RestoreSession(*restoredSnapshot, model, registry, store)
		if err != nil {
			return err
		}
		session.System = systemPrompt
	}
	session.TraceContext = runTrace
	session.TaskID = requestedTaskID
	session.RunID = runID
	session.WorkerID = requestedWorkerID
	session.Model = model
	session.Tools = registry
	if runtimeConfig.SkillsEnabled {
		session.RequiredSkills = requiredSkills
	}
	session.ToolOutputs = toolOutputStore
	var approveTool func(context.Context, agent.AuthorizationRequest) (bool, error)
	if tui != nil {
		approveTool = tui.ApproveTool
	}
	toolPolicy := configuredToolPolicy(runtimeConfig, approveTool, authorizationAudit, interactive)
	session.BeforeTool = func(ctx context.Context, tool agent.Tool, arguments json.RawMessage) error {
		if err := toolPolicy(ctx, tool, arguments); err != nil {
			return err
		}
		request := agent.ClassifyToolAuthorization(tool.Definition.Name, arguments, runtimeConfig.AllowContainerNetwork || runtimeConfig.CommandExecutionMode == "host")
		trace, _ := tracecontext.FromContext(ctx)
		return workflowHost.BeforeTool(ctx, workflow.Event{
			Type: "before_tool", TraceID: trace.TraceID, SpanID: trace.SpanID, ParentSpanID: trace.ParentSpanID,
			TaskID: requestedTaskID, RunID: runID, WorkerID: requestedWorkerID,
			SessionID: session.ID, Tool: request.Tool, Args: string(request.Args),
		})
	}
	session.SerializeToolCalls = hasAskPermissions(runtimeConfig)
	session.Limits = agent.Limits{MaxTurns: runtimeConfig.MaxTurns, MaxToolCalls: runtimeConfig.MaxToolCalls, MaxRepeatedFailedCommands: runtimeConfig.MaxRepeatedFailedCommands, MaxToolResultBytes: runtimeConfig.MaxToolResultBytes, ToolTimeout: time.Duration(runtimeConfig.ToolTimeoutMS) * time.Millisecond}
	toolDefinitionsForBudget := agent.WithSessionSearchTool(registry.Definitions(), registry.SearchScopes())
	toolDefinitionTokens := agent.EstimateToolDefinitionTokens(toolDefinitionsForBudget)
	session.Context = agent.WindowContextManager{
		MaxTokens:                 runtimeConfig.MaxContextTokens,
		CompactionThresholdTokens: runtimeConfig.EffectiveContextCompactionThresholdTokens(),
		SummaryTokens:             runtimeConfig.SummaryTokens,
		KeepRecentTokens:          runtimeConfig.ContextKeepRecentTokens,
		ToolTokens:                toolDefinitionTokens,
	}
	session.OnEvent = eventSink
	eventSink(agent.Event{Type: "run_started"})
	workflowHost.Dispatch(workflow.Event{
		Type: "session_start", TraceID: runTrace.TraceID, SpanID: runTrace.SpanID, ParentSpanID: runTrace.ParentSpanID,
		TaskID: requestedTaskID, RunID: runID, WorkerID: requestedWorkerID, SessionID: session.ID,
	})
	ctx, cancel := signalContext()
	defer cancel()
	ctx = tracecontext.WithContext(ctx, runTrace)
	if tui != nil && tui.appContext != nil {
		linkedContext, cancelLinked := context.WithCancel(ctx)
		go func() {
			select {
			case <-tui.appContext.Done():
				cancelLinked()
			case <-linkedContext.Done():
			}
		}()
		defer cancelLinked()
		ctx = linkedContext
	}
	if requestedMessageFile != "" {
		if _, err := consumeTaskMessages(requestedMessageFile, session); err != nil {
			return fmt.Errorf("read queued task messages: %w", err)
		}
		go watchTaskMessages(ctx, requestedMessageFile, session)
	}
	var result agent.Result
	if interactive {
		var interactiveErr error
		if tui != nil {
			result, interactiveErr = interactiveTUISessionWithCheckpoints(ctx, session, workspace, task, !newSession, startingCommit, runtimeConfig, projectGuidance, workflowHost, checkpoints, tui)
		} else {
			var scanners []*bufio.Scanner
			if setupInput != nil {
				scanners = append(scanners, setupInput)
			}
			result, interactiveErr = interactiveSessionWithCheckpoints(ctx, session, workspace, task, !newSession, startingCommit, runtimeConfig, projectGuidance, workflowHost, checkpoints, scanners...)
		}
		if interactiveErr != nil {
			runErr = interactiveErr
		}
	} else if task != "" {
		result, runErr = session.Prompt(ctx, task)
	} else {
		result, runErr = session.Continue(ctx)
	}
	workflowHost.Dispatch(workflow.Event{
		Type: "session_end", TraceID: runTrace.TraceID, SpanID: runTrace.SpanID, ParentSpanID: runTrace.ParentSpanID,
		TaskID: requestedTaskID, RunID: runID, WorkerID: requestedWorkerID, SessionID: session.ID, Error: errorText(runErr),
	})
	patch := ""
	var diffErr error
	if !gitDiffAvailable && workspaceagent.HasGitCommit(workspace) {
		gitDiffAvailable = true
		if startingCommit == "" {
			if commit, commitErr := gitOutput(workspace, "rev-parse", "HEAD"); commitErr == nil {
				startingCommit = strings.TrimSpace(commit)
			}
		}
	}
	if gitDiffAvailable {
		patch, diffErr = workspaceagent.WorkspaceDiff(workspace, startingCommit)
	}
	if result.VerificationStatus == "no_changes" && strings.TrimSpace(patch) != "" {
		// A resumed session can start this invocation with a candidate patch
		// already present. The current invocation's turn history alone cannot
		// establish that those changes were verified.
		result.VerificationStatus = "incomplete"
	}
	if diffErr != nil && runErr == nil {
		runErr = fmt.Errorf("collect patch: %w", diffErr)
	}
	patchSaved := false
	if writeErr := os.WriteFile(filepath.Join(runDir, "result.patch"), []byte(patch), 0o600); writeErr != nil {
		if runErr == nil {
			runErr = writeErr
		}
	} else {
		patchSaved = true
	}
	transcript, _ := json.MarshalIndent(session.Messages(), "", "  ")
	if writeErr := os.WriteFile(filepath.Join(runDir, "transcript.json"), transcript, 0o600); writeErr != nil && runErr == nil {
		runErr = writeErr
	}
	memoryWrite := workspaceagent.MemoryWriteReport{Status: "disabled"}
	if runtimeConfig.MemoryEnabled && runtimeConfig.MemoryAutoWrite {
		switch {
		case runErr != nil:
			memoryWrite.Status = "skipped_unsuccessful_run"
		case result.VerificationStatus == "incomplete" || result.VerificationStatus == "diff_reviewed" || result.VerificationStatus == "test_failed":
			memoryWrite.Status = "skipped_unverified_run"
		default:
			memoryWrite = workspaceagent.CaptureSuccessfulRunMemoryWithProfileAndBackend(context.Background(), model, workspacePath, runtimeConfig.MemoryFile, runtimeConfig.MemoryRepositoryID, runID, task, patch, session.Messages(), runtimeConfig.MemorySearchBackend)
			event := agent.Event{At: time.Now().UTC(), Type: "memory_write_completed", Session: sessionID}
			if memoryWrite.Warning != "" {
				event.Error = memoryWrite.Warning
			}
			eventSink(event)
		}
	}
	runStatus := "completed"
	if runErr != nil {
		runStatus = "failed"
	}
	metadata, _ := json.MarshalIndent(map[string]any{
		"trace_id": runTrace.TraceID, "span_id": runTrace.SpanID, "parent_span_id": runTrace.ParentSpanID,
		"task_id": requestedTaskID, "worker_id": requestedWorkerID,
		"run_id": runID, "session_id": sessionID, "repo": workspacePath, "starting_commit": startingCommit, "model": session.Model.ModelID(), "push_branch": "",
		"verification_status":   result.VerificationStatus,
		"git_diff_available":    gitDiffAvailable,
		"candidate_patch_saved": patchSaved,
		"final_diff_collected":  diffErr == nil,
		"workspace_mode":        workspaceMode,
		"github_write_enabled":  false, "allow_container_network": runtimeConfig.AllowContainerNetwork,
		"command_execution_mode":          runtimeConfig.CommandExecutionMode,
		"command_filesystem_scope":        runtimeConfig.CommandFilesystemScope,
		"default_tool_permission":         runtimeConfig.DefaultToolPermission,
		"risk_permissions":                runtimeConfig.RiskPermissions,
		"tool_permissions":                runtimeConfig.ToolPermissions,
		"authorization_log":               authorizationLogPath,
		"github_mcp_enabled":              githubMCPEnabled,
		"configured_mcp_servers_disabled": runtimeConfig.DisableConfiguredMCPServers,
		"workflow_extensions_disabled":    runtimeConfig.DisableWorkflowExtensions,
		"model_reasoning_effort":          runtimeConfig.ModelReasoningEffort,
		"model_output_tokens":             runtimeConfig.ModelOutputTokens,
		"project_instructions_file":       projectGuidance.ExternalInstructionsPath,
		"project_instructions_sha256":     projectGuidance.ExternalInstructionsSHA256,
		"memory_file":                     runtimeConfig.MemoryFile,
		"memory_repository_id":            runtimeConfig.MemoryRepositoryID,
		"memory_source_sha256_at_start":   memorySourceHash,
		"tool_output_artifacts_dir":       filepath.Join(sessionDir, "tool_outputs"),
		"memory_write":                    memoryWrite,
		"turns":                           result.Turns, "tool_calls": result.ToolCalls, "input_tokens": result.InputTokens,
		"output_tokens": result.OutputTokens, "cache_read_input_tokens": result.CacheReadInputTokens,
		"cache_miss_input_tokens":     result.CacheMissInputTokens,
		"cache_creation_input_tokens": result.CacheCreationInputTokens, "context_compactions": result.ContextCompactions,
		"context_compaction_input_tokens":     result.ContextCompactionInputTokens,
		"context_compaction_output_tokens":    result.ContextCompactionOutputTokens,
		"max_context_tokens":                  runtimeConfig.MaxContextTokens,
		"estimated_tool_definition_tokens":    toolDefinitionTokens,
		"context_compaction_threshold_tokens": runtimeConfig.EffectiveContextCompactionThresholdTokens(),
		"context_keep_recent_tokens":          runtimeConfig.ContextKeepRecentTokens,
		"summary_tokens":                      runtimeConfig.SummaryTokens,
		"max_turns":                           runtimeConfig.MaxTurns,
		"max_tool_calls":                      runtimeConfig.MaxToolCalls,
		"max_repeated_failed_commands":        runtimeConfig.MaxRepeatedFailedCommands,
		"finished_at":                         time.Now().UTC(), "error": errorString(runErr),
	}, "", "  ")
	if writeErr := os.WriteFile(filepath.Join(runDir, "run.json"), metadata, 0o600); writeErr != nil && runErr == nil {
		runErr = writeErr
	}
	if runErr != nil {
		runStatus = "failed"
	}
	eventSink(agent.Event{Type: "run_completed", Status: runStatus, Duration: time.Since(runStarted).Milliseconds(), Error: errorText(runErr)})
	if jsonOutput {
		completion := map[string]any{
			"protocol_version": 1, "type": "run_completed", "status": runStatus, "trace_id": runTrace.TraceID, "span_id": runTrace.SpanID,
			"task_id": requestedTaskID, "worker_id": requestedWorkerID, "run_id": runID, "session_id": sessionID,
			"run_dir": runDir, "patch_path": filepath.Join(runDir, "result.patch"), "push_branch": "",
			"verification_status":   result.VerificationStatus,
			"candidate_patch_saved": patchSaved,
			"final_diff_collected":  diffErr == nil,
			"turns":                 result.Turns, "tool_calls": result.ToolCalls,
			"input_tokens": result.InputTokens, "output_tokens": result.OutputTokens,
			"cache_read_input_tokens":          result.CacheReadInputTokens,
			"cache_miss_input_tokens":          result.CacheMissInputTokens,
			"cache_creation_input_tokens":      result.CacheCreationInputTokens,
			"context_compactions":              result.ContextCompactions,
			"context_compaction_input_tokens":  result.ContextCompactionInputTokens,
			"context_compaction_output_tokens": result.ContextCompactionOutputTokens,
			"memory_write":                     memoryWrite,
		}
		if runErr != nil {
			completion["type"] = "run_failed"
			completion["status"] = "failed"
			completion["error"] = runErr.Error()
		}
		if err := json.NewEncoder(os.Stdout).Encode(completion); err != nil && runErr == nil {
			runErr = fmt.Errorf("write JSONL completion event: %w", err)
		}
	}

	if !jsonOutput && tui == nil {
		fmt.Fprintf(os.Stderr, "\n\nRun artifacts: %s\nPatch: %s\n", runDir, filepath.Join(runDir, "result.patch"))
		fmt.Fprintf(os.Stderr, "Session ID: %s\nSession snapshot: %s\n", sessionID, filepath.Join(sessionsDir, sessionID+".json"))
		fmt.Fprintf(os.Stderr, "Workspace: %s\n", workspace)
	}
	if runErr != nil {
		return runErr
	}
	return nil
}

func defaultModelSelection() (modelconfig.Selection, error) {
	selection, err := modelconfig.LoadDefaultSelection()
	if err != nil {
		return modelconfig.Selection{}, err
	}
	if selection.Provider == "" {
		modelID := strings.TrimSpace(os.Getenv("SIGMA_AGENT_MODEL"))
		if modelID == "" {
			modelID = modelconfig.DefaultModel("minimax")
		}
		selection = modelconfig.Selection{Provider: "minimax", Model: modelID}
	}
	return selection, nil
}

func parseModelCommand(value string, current agent.Model) (modelconfig.Selection, string, error) {
	currentSelection := modelconfig.Selection{Provider: "minimax", Model: modelconfig.DefaultModel("minimax")}
	if current != nil {
		modelID := current.ModelID()
		if providerText, id, ok := strings.Cut(modelID, "/"); ok {
			if provider, valid := modelconfig.NormalizeProvider(providerText); valid && id != "" {
				currentSelection = modelconfig.Selection{Provider: provider, Model: id}
			}
		} else if modelID != "" {
			currentSelection.Model = modelID
		}
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return currentSelection, "show", nil
	}
	if value == "save" {
		return currentSelection, "save", nil
	}
	providerText, modelID, ok := strings.Cut(value, "/")
	provider, valid := modelconfig.NormalizeProvider(providerText)
	if !valid || !ok || strings.TrimSpace(modelID) == "" {
		return modelconfig.Selection{}, "", errors.New("choose a model with the selector, or use /model save")
	}
	hasKey, err := modelconfig.ProviderHasAPIKey(provider)
	if err != nil {
		return modelconfig.Selection{}, "", err
	}
	if !hasKey {
		return modelconfig.Selection{}, "", fmt.Errorf("no %s API key is configured; use /login to choose a credential", provider)
	}
	return modelconfig.Selection{Provider: provider, Model: strings.TrimSpace(modelID)}, "switch", nil
}

func interactiveSession(ctx context.Context, session *agent.Session, workspace, initialPrompt string, resume bool, startingCommit string, runtimeConfig config.Runtime, projectGuidance workspaceagent.ProjectGuidance, extensions *workflow.Host, inputScanners ...*bufio.Scanner) (agent.Result, error) {
	return interactiveSessionWithCheckpoints(ctx, session, workspace, initialPrompt, resume, startingCommit, runtimeConfig, projectGuidance, extensions, nil, inputScanners...)
}

func interactiveSessionWithCheckpoints(ctx context.Context, session *agent.Session, workspace, initialPrompt string, resume bool, startingCommit string, runtimeConfig config.Runtime, projectGuidance workspaceagent.ProjectGuidance, extensions *workflow.Host, checkpoints *workspaceagent.WorkspaceCheckpoints, inputScanners ...*bufio.Scanner) (agent.Result, error) {
	type inputEvent struct {
		line string
		err  error
		eof  bool
	}
	type runOutcome struct {
		result agent.Result
		err    error
	}

	var total agent.Result
	commandNames := []string{"/help", "/model", "/context", "/memory [forget <memory-id-prefix>]", "/diff", "/tree [entry-id]", "/versions", "/restore <id> [confirm]", "/skill:<name> <task>", "/abort", "/quit"}
	for _, command := range extensions.Commands() {
		commandNames = append(commandNames, "/"+command.Name)
	}
	fmt.Fprintf(os.Stderr, "\nSigma Agent interactive session %s\nCommands: %s\nWhile the Agent is running, enter text to steer its next turn.\n", session.ID, strings.Join(commandNames, ", "))
	input := make(chan inputEvent, 1)
	var scanner *bufio.Scanner
	if len(inputScanners) > 0 {
		scanner = inputScanners[0]
	}
	if scanner == nil {
		scanner = bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 4096), 1024*1024)
	}
	go func() {
		for scanner.Scan() {
			select {
			case input <- inputEvent{line: scanner.Text()}:
			case <-ctx.Done():
				return
			}
		}
		select {
		case input <- inputEvent{err: scanner.Err(), eof: true}:
		case <-ctx.Done():
		}
	}()

	var activeDone chan runOutcome
	exitWhenDone := false
	pendingPrompt := ""
	startRun := func(prompt string, continueSession bool) {
		activeDone = make(chan runOutcome, 1)
		go func(done chan runOutcome) {
			var outcome runOutcome
			if continueSession {
				outcome.result, outcome.err = session.Continue(ctx)
			} else {
				outcome.result, outcome.err = session.Prompt(ctx, prompt)
			}
			done <- outcome
		}(activeDone)
	}
	if resume {
		messages := session.Messages()
		canContinue := len(messages) > 0 && messages[len(messages)-1].Role != "assistant"
		if canContinue {
			startRun("", true)
			pendingPrompt = strings.TrimSpace(initialPrompt)
		} else if strings.TrimSpace(initialPrompt) != "" {
			startRun(strings.TrimSpace(initialPrompt), false)
		} else {
			fmt.Fprintln(os.Stderr, "Restored a completed session; enter a new instruction to continue it.")
		}
	} else if strings.TrimSpace(initialPrompt) != "" {
		startRun(strings.TrimSpace(initialPrompt), false)
	}

	for {
		inputCh := (<-chan inputEvent)(input)
		if exitWhenDone {
			inputCh = nil
		}
		if activeDone == nil {
			fmt.Fprint(os.Stderr, "\nYou> ")
		} else {
			fmt.Fprint(os.Stderr, "\nSteer> ")
		}
		select {
		case <-ctx.Done():
			if activeDone != nil {
				<-activeDone
			}
			fmt.Fprintln(os.Stderr, "\nSession interrupted; conversation state was saved.")
			return total, nil
		case outcome := <-activeDone:
			activeDone = nil
			addResult(&total, outcome.result)
			fmt.Fprintln(os.Stderr)
			if outcome.err != nil && !errors.Is(outcome.err, context.Canceled) {
				fmt.Fprintf(os.Stderr, "[agent error] %v\n", outcome.err)
			}
			if exitWhenDone {
				fmt.Fprintln(os.Stderr, "Session saved.")
				return total, nil
			}
			if pendingPrompt != "" {
				prompt := pendingPrompt
				pendingPrompt = ""
				startRun(prompt, false)
			}
		case item := <-inputCh:
			if item.eof {
				if item.err != nil {
					return total, fmt.Errorf("read terminal input: %w", item.err)
				}
				if activeDone != nil {
					exitWhenDone = true
					fmt.Fprintln(os.Stderr, "\nEnd of input; waiting for the current turn to finish.")
					continue
				}
				fmt.Fprintln(os.Stderr, "\nEnd of input; session saved.")
				return total, nil
			}
			line := strings.TrimSpace(item.line)
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "/") {
				name, args, _ := strings.Cut(strings.TrimPrefix(line, "/"), " ")
				if handled, commandErr := extensions.RunCommand(ctx, name, strings.TrimSpace(args)); handled {
					if commandErr != nil {
						fmt.Fprintf(os.Stderr, "[extension command error] %v\n", commandErr)
					}
					continue
				}
			}
			switch {
			case line == "/quit":
				if activeDone != nil {
					exitWhenDone = true
					session.Abort()
					fmt.Fprintln(os.Stderr, "\nStopping the active turn and saving the session...")
					continue
				}
				return total, nil
			case line == "/abort":
				if activeDone == nil {
					fmt.Fprintln(os.Stderr, "No active Agent turn.")
				} else {
					session.Abort()
					fmt.Fprintln(os.Stderr, "\nAbort requested; session will remain open.")
				}
			case line == "/help":
				fmt.Fprintf(os.Stderr, "Commands: %s. Enter text to start a task; while a turn is active, plain text or /steer <text> queues guidance.\n", strings.Join(commandNames, ", "))
			case line == "/context":
				fmt.Fprintln(os.Stderr, renderContextReport(workspace, runtimeConfig, projectGuidance, session))
			case line == "/memory" || strings.HasPrefix(line, "/memory "):
				fmt.Fprintln(os.Stderr, renderMemoryCommand(workspace, runtimeConfig, strings.TrimSpace(strings.TrimPrefix(line, "/memory"))))
			case strings.HasPrefix(line, "/skill:"):
				invocation := strings.TrimPrefix(line, "/skill:")
				name, task, ok := strings.Cut(invocation, " ")
				if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(task) == "" {
					fmt.Fprintln(os.Stderr, "Usage: /skill:<name> <task>")
					continue
				}
				prompt, err := projectGuidance.ExplicitSkillPrompt(strings.TrimSpace(name), task)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Could not invoke Skill: %v\n", err)
					continue
				}
				if activeDone != nil {
					if err := session.Steer(prompt); err != nil {
						fmt.Fprintf(os.Stderr, "Could not queue Skill task: %v\n", err)
					} else {
						fmt.Fprintln(os.Stderr, "Skill task queued for the next safe turn.")
					}
				} else {
					startRun(prompt, false)
				}
			case line == "/tree" || strings.HasPrefix(line, "/tree "):
				entryID := strings.TrimSpace(strings.TrimPrefix(line, "/tree"))
				if activeDone != nil {
					fmt.Fprintln(os.Stderr, "Wait for the current turn to finish before changing session history.")
				} else if entryID == "" {
					printSessionTree(session)
				} else if err := session.BranchFrom(entryID); err != nil {
					fmt.Fprintf(os.Stderr, "Could not continue from that history entry: %v\n", err)
				} else {
					fmt.Fprintf(os.Stderr, "Continued from %s. Previous history remains available in /tree.\n", entryID)
				}
			case line == "/versions":
				output, err := listWorkspaceCheckpoints(ctx, checkpoints)
				if err != nil {
					fmt.Fprintln(os.Stderr, "Could not list code checkpoints:", err)
				} else {
					fmt.Fprintln(os.Stderr, output)
				}
			case strings.HasPrefix(line, "/restore"):
				if activeDone != nil {
					fmt.Fprintln(os.Stderr, "Wait for the current turn to finish before restoring code.")
					continue
				}
				fields := strings.Fields(line)
				if len(fields) != 2 && len(fields) != 3 {
					fmt.Fprintln(os.Stderr, "Usage: /restore <checkpoint-id> [confirm]")
					continue
				}
				if len(fields) == 3 {
					if fields[2] != "confirm" {
						fmt.Fprintln(os.Stderr, "Usage: /restore <checkpoint-id> [confirm]")
						continue
					}
					output, err := restoreWorkspaceCheckpoint(ctx, checkpoints, fields[1])
					if err != nil {
						fmt.Fprintln(os.Stderr, "Could not restore code checkpoint:", err)
					} else {
						fmt.Fprintln(os.Stderr, output)
					}
				} else {
					output, err := previewWorkspaceRestore(ctx, checkpoints, fields[1])
					if err != nil {
						fmt.Fprintln(os.Stderr, "Could not preview code restore:", err)
					} else {
						fmt.Fprintln(os.Stderr, output)
					}
				}
			case line == "/model" || strings.HasPrefix(line, "/model "):
				if activeDone != nil {
					fmt.Fprintln(os.Stderr, "Wait for the current turn to finish before changing models.")
					continue
				}
				selection, action, err := parseModelCommand(strings.TrimSpace(strings.TrimPrefix(line, "/model")), session.Model)
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					continue
				}
				switch action {
				case "show":
					printModelOptions(selection)
				case "save":
					if err := modelconfig.SaveDefaultSelection(selection); err != nil {
						fmt.Fprintf(os.Stderr, "Could not save default model: %v\n", err)
					} else {
						fmt.Fprintf(os.Stderr, "Saved default model %s/%s.\n", selection.Provider, selection.Model)
					}
				case "switch":
					model, err := modelconfig.NewConfigured(selection)
					if err != nil {
						fmt.Fprintln(os.Stderr, err)
						continue
					}
					configureModelRuntime(model, runtimeConfig)
					if err := session.SetModel(model); err != nil {
						fmt.Fprintf(os.Stderr, "Could not switch model: %v\n", err)
						continue
					}
					fmt.Fprintf(os.Stderr, "Switched to %s/%s.\n", selection.Provider, selection.Model)
				}
			case line == "/diff":
				if !workspaceagent.HasGitCommit(workspace) {
					fmt.Fprintln(os.Stderr, "Git diff is unavailable in this folder")
				} else {
					diff, err := gitOutput(workspace, "diff", "--stat", startingCommit)
					if err != nil {
						fmt.Fprintln(os.Stderr, err)
					} else if strings.TrimSpace(diff) == "" {
						fmt.Fprintln(os.Stderr, "No changes yet.")
					} else {
						fmt.Fprint(os.Stdout, diff)
					}
				}
			case strings.HasPrefix(line, "/steer "):
				message := strings.TrimSpace(strings.TrimPrefix(line, "/steer "))
				if message == "" {
					fmt.Fprintln(os.Stderr, "Usage: /steer <guidance>")
				} else if activeDone == nil {
					fmt.Fprintln(os.Stderr, "Use plain text to start a new turn; /steer is for an active Agent turn.")
				} else if err := session.Steer(message); err != nil {
					fmt.Fprintf(os.Stderr, "Could not queue steering message: %v\n", err)
				} else {
					fmt.Fprintln(os.Stderr, "Steering queued for the next safe turn.")
				}
			case strings.HasPrefix(line, "/followup "):
				message := strings.TrimSpace(strings.TrimPrefix(line, "/followup "))
				if message == "" {
					fmt.Fprintln(os.Stderr, "Usage: /followup <instruction>")
				} else if activeDone == nil {
					fmt.Fprintln(os.Stderr, "/followup is available while the Agent is running.")
				} else if err := session.FollowUp(message); err != nil {
					fmt.Fprintf(os.Stderr, "Could not queue follow-up: %v\n", err)
				} else {
					fmt.Fprintln(os.Stderr, "Follow-up queued for after the current task.")
				}
			default:
				if activeDone != nil {
					if err := session.Steer(line); err != nil {
						fmt.Fprintf(os.Stderr, "Could not queue steering message: %v\n", err)
					} else {
						fmt.Fprintln(os.Stderr, "Steering queued for the next safe turn.")
					}
				} else {
					startRun(line, false)
				}
			}
		}
	}
}

func addResult(total *agent.Result, current agent.Result) {
	total.Text += current.Text
	total.Turns += current.Turns
	total.ToolCalls += current.ToolCalls
	total.InputTokens += current.InputTokens
	total.OutputTokens += current.OutputTokens
	total.CacheReadInputTokens += current.CacheReadInputTokens
	total.CacheMissInputTokens += current.CacheMissInputTokens
	total.CacheCreationInputTokens += current.CacheCreationInputTokens
	total.ContextCompactions += current.ContextCompactions
	total.ContextCompactionInputTokens += current.ContextCompactionInputTokens
	total.ContextCompactionOutputTokens += current.ContextCompactionOutputTokens
}

func printSessionTree(session *agent.Session) {
	items := sessionTreeItems(session)
	if len(items) == 0 {
		fmt.Fprintln(os.Stderr, "This session has no conversation entries yet.")
		return
	}
	fmt.Fprintln(os.Stderr, "Session history (use /tree <entry-id> to continue from an entry):")
	for _, item := range items {
		fmt.Fprintln(os.Stderr, item.label)
	}
}

func truncateText(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + "…"
}

func configuredToolPolicy(runtimeConfig config.Runtime, approve func(context.Context, agent.AuthorizationRequest) (bool, error), audit func(agent.Event) error, interactive bool) agent.ToolPolicy {
	return func(ctx context.Context, tool agent.Tool, input json.RawMessage) error {
		request := agent.ClassifyToolAuthorization(tool.Definition.Name, input, runtimeConfig.AllowContainerNetwork || runtimeConfig.CommandExecutionMode == "host")
		request.ID = toolAuthorizationID(agent.ToolCallID(ctx), tool.Definition.Name)
		permission := runtimeConfig.DefaultToolPermission
		if classPermission, ok := runtimeConfig.RiskPermissions[request.RiskClass]; ok {
			permission = classPermission
		}
		if toolPermission, ok := runtimeConfig.ToolPermissions[tool.Definition.Name]; ok {
			permission = toolPermission
		}
		emitAuthorization := func(status, decision, actor, detail string) error {
			if audit == nil {
				return errors.New("tool authorization audit log is unavailable; operation was not executed")
			}
			event := agent.Event{
				Type: "tool_authorization", Tool: tool.Definition.Name, ToolCallID: agent.ToolCallID(ctx),
				AuthorizationID: request.ID, RiskClass: request.RiskClass, Decision: decision, ApprovedBy: actor,
				Target: request.Target, RiskReason: request.Reason, Args: request.Args, Status: status, Error: detail,
			}
			if trace, ok := tracecontext.FromContext(ctx); ok {
				event.TraceID, event.SpanID, event.ParentSpanID = trace.TraceID, trace.SpanID, trace.ParentSpanID
			}
			return audit(event)
		}
		switch permission {
		case "deny":
			err := fmt.Errorf("tool %q denied by configured %s policy", tool.Definition.Name, request.RiskClass)
			if auditErr := emitAuthorization("denied", "deny", "policy", err.Error()); auditErr != nil {
				return auditErr
			}
			return err
		case "ask":
			if auditErr := emitAuthorization("requested", "ask", "", ""); auditErr != nil {
				return auditErr
			}
			if !interactive || approve == nil {
				err := errors.New("confirmation required but this run has no interactive approver; operation was not executed")
				if auditErr := emitAuthorization("denied", "deny", "policy:noninteractive", err.Error()); auditErr != nil {
					return auditErr
				}
				return err
			}
			approved, err := approve(ctx, request)
			if err != nil {
				if auditErr := emitAuthorization("cancelled", "deny", "policy:cancelled", err.Error()); auditErr != nil {
					return auditErr
				}
				return fmt.Errorf("tool authorization cancelled: %w", err)
			}
			if !approved {
				err := errors.New("operation was denied by the user")
				if auditErr := emitAuthorization("denied", "deny", localAuthorizationActor(), err.Error()); auditErr != nil {
					return auditErr
				}
				return err
			}
			if auditErr := emitAuthorization("allowed", "allow_once", localAuthorizationActor(), "approved for this tool call only"); auditErr != nil {
				return auditErr
			}
			return nil
		default:
			if auditErr := emitAuthorization("allowed", "allow", "policy", "allowed by configured policy"); auditErr != nil {
				return auditErr
			}
			return nil
		}
	}
}

func toolAuthorizationID(callID, tool string) string {
	if strings.TrimSpace(callID) != "" {
		return callID
	}
	return tool + ":missing-call-id"
}

func localAuthorizationActor() string {
	current, err := user.Current()
	if err != nil || strings.TrimSpace(current.Username) == "" {
		return "local-user"
	}
	return current.Username
}

func hasAskPermissions(runtimeConfig config.Runtime) bool {
	if runtimeConfig.DefaultToolPermission == "ask" {
		return true
	}
	for _, permission := range runtimeConfig.ToolPermissions {
		if permission == "ask" {
			return true
		}
	}
	for _, permission := range runtimeConfig.RiskPermissions {
		if permission == "ask" {
			return true
		}
	}
	return false
}

func gitOutput(directory string, args ...string) (string, error) {
	command := exec.Command("git", args...)
	command.Dir = directory
	output, err := command.CombinedOutput()
	if err != nil {
		return string(output), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}

func filterSigmaManagedGitPaths(output string) string {
	paths := strings.Split(strings.TrimSpace(output), "\n")
	filtered := paths[:0]
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path != "" && !workspaceagent.IsSigmaManagedWorkspacePath(path) {
			filtered = append(filtered, path)
		}
	}
	return strings.Join(filtered, "\n")
}

func newRunID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	hexID := hex.EncodeToString(bytes[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", hexID[:8], hexID[8:12], hexID[12:16], hexID[16:20], hexID[20:]), nil
}

type taskMessage struct {
	ID      string `json:"id"`
	Mode    string `json:"mode"`
	Message string `json:"message"`
}

func watchTaskMessages(ctx context.Context, path string, session *agent.Session) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := consumeTaskMessages(path, session); err != nil {
				fmt.Fprintln(os.Stderr, "warning: read queued task message:", err)
			}
		}
	}
}

func consumeTaskMessages(path string, session *agent.Session) (int64, error) {
	offsetPath := path + ".offset"
	var offset int64
	if data, err := os.ReadFile(offsetPath); err == nil {
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
		if parseErr == nil && parsed >= 0 {
			offset = parsed
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return offset, nil
	}
	if err != nil {
		return offset, err
	}
	defer file.Close()
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	reader := bufio.NewReader(file)
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return offset, readErr
			}
			return offset, nil
		}
		var message taskMessage
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			return offset, fmt.Errorf("decode task message at byte %d: %w", offset, err)
		}
		if strings.TrimSpace(message.ID) == "" || strings.TrimSpace(message.Message) == "" {
			return offset, fmt.Errorf("task message at byte %d is missing an id or message", offset)
		}
		var queueErr error
		switch message.Mode {
		case "steer":
			queueErr = session.SteerWithID(message.ID, message.Message)
		case "follow_up":
			queueErr = session.FollowUpWithID(message.ID, message.Message)
		default:
			return offset, fmt.Errorf("task message at byte %d has unsupported mode %q", offset, message.Mode)
		}
		if queueErr != nil {
			return offset, queueErr
		}
		previousOffset := offset
		offset += int64(len(line))
		if err := os.WriteFile(offsetPath, []byte(strconv.FormatInt(offset, 10)), 0o600); err != nil {
			return previousOffset, err
		}
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func configureModelRuntime(model agent.Model, runtimeConfig config.Runtime) {
	if configurable, ok := model.(interface {
		ConfigureRuntime(int, int, time.Duration)
	}); ok {
		configurable.ConfigureRuntime(runtimeConfig.MaxRetries, runtimeConfig.ModelOutputTokens, time.Duration(runtimeConfig.ModelTimeoutMS)*time.Millisecond)
	}
	if configurable, ok := model.(interface{ ConfigureReasoningEffort(string) }); ok {
		configurable.ConfigureReasoningEffort(runtimeConfig.ModelReasoningEffort)
	}
	if configurable, ok := model.(interface{ ConfigureDeepSeekThinking(bool) }); ok {
		configurable.ConfigureDeepSeekThinking(runtimeConfig.DeepSeekThinkingEnabled)
	}
}
