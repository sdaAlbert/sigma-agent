package rsi

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var taskIDPattern = regexp.MustCompile(`(?:django__django-\d+|sphinx-doc__sphinx-\d+)`)

type TraceFile struct {
	Path            string         `json:"path"`
	SHA256          string         `json:"sha256"`
	TaskID          string         `json:"task_id,omitempty"`
	Format          string         `json:"format"`
	Records         int            `json:"records"`
	ToolCalls       int            `json:"tool_calls"`
	ToolCounts      map[string]int `json:"tool_counts,omitempty"`
	ToolResults     int            `json:"tool_results,omitempty"`
	ToolErrors      int            `json:"tool_errors,omitempty"`
	ToolErrorCounts map[string]int `json:"tool_error_counts,omitempty"`
	EventToolStarts int            `json:"event_tool_starts,omitempty"`
	EventToolEnds   int            `json:"event_tool_ends,omitempty"`
	EventToolErrors int            `json:"event_tool_errors,omitempty"`
	ToolDurationMS  int64          `json:"tool_duration_ms,omitempty"`
	ToolOutputBytes int64          `json:"tool_output_bytes,omitempty"`
	Errors          int            `json:"errors,omitempty"`
	LastSignals     []string       `json:"last_signals,omitempty"`
}

type Corpus struct {
	Files                 []TraceFile    `json:"files"`
	TaskCount             int            `json:"task_count"`
	FileCount             int            `json:"file_count"`
	TranscriptFiles       int            `json:"transcript_files"`
	EventFiles            int            `json:"event_files"`
	RecordCount           int            `json:"record_count"`
	TranscriptToolCalls   int            `json:"transcript_tool_calls"`
	TranscriptToolResults int            `json:"transcript_tool_results"`
	TranscriptToolErrors  int            `json:"transcript_tool_errors"`
	EventToolObservations int            `json:"event_tool_observations"`
	EventToolStarts       int            `json:"event_tool_starts"`
	EventToolErrors       int            `json:"event_tool_errors"`
	ToolCounts            map[string]int `json:"tool_counts"`
	ToolErrorCounts       map[string]int `json:"transcript_tool_error_counts"`
	EventToolErrorCounts  map[string]int `json:"event_tool_error_counts"`
	Errors                []string       `json:"errors,omitempty"`
}

// IngestTraceRoots reads transcript JSON and event/trace JSONL without
// executing or replaying any recorded tool call.
func IngestTraceRoots(roots []string, taskFilter string) (Corpus, error) {
	corpus := Corpus{ToolCounts: map[string]int{}, ToolErrorCounts: map[string]int{}, EventToolErrorCounts: map[string]int{}}
	taskIDs := map[string]bool{}
	paths := make([]string, 0, 256)
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err != nil {
			return corpus, fmt.Errorf("resolve trace root %q: %w", root, err)
		}
		if err := filepath.WalkDir(abs, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				corpus.Errors = append(corpus.Errors, fmt.Sprintf("%s: %v", path, walkErr))
				return nil
			}
			if entry.IsDir() {
				if path != abs && (entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == ".sigma") {
					return filepath.SkipDir
				}
				return nil
			}
			name := strings.ToLower(entry.Name())
			if strings.HasSuffix(name, ".json") && strings.Contains(name, "transcript") ||
				strings.HasSuffix(name, ".jsonl") && (strings.Contains(name, "event") || strings.Contains(name, "trace")) {
				paths = append(paths, path)
			}
			return nil
		}); err != nil {
			return corpus, err
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		id := taskIDPattern.FindString(path)
		if taskFilter != "" && id != taskFilter {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			corpus.Errors = append(corpus.Errors, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		sum := sha256.Sum256(data)
		file := TraceFile{Path: path, SHA256: hex.EncodeToString(sum[:]), TaskID: id, ToolCounts: map[string]int{}, ToolErrorCounts: map[string]int{}}
		if strings.HasSuffix(strings.ToLower(path), ".jsonl") {
			file.Format = "jsonl"
			err = scanJSONL(data, &file)
		} else {
			file.Format = "transcript-json"
			err = scanTranscript(data, &file)
		}
		if err != nil {
			corpus.Errors = append(corpus.Errors, fmt.Sprintf("%s: %v", path, err))
			file.Errors++
		}
		corpus.RecordCount += file.Records
		if file.Format == "transcript-json" {
			corpus.TranscriptFiles++
			corpus.TranscriptToolCalls += file.ToolCalls
			corpus.TranscriptToolResults += file.ToolResults
			corpus.TranscriptToolErrors += file.ToolErrors
			for name, count := range file.ToolCounts {
				corpus.ToolCounts[name] += count
			}
			for name, count := range file.ToolErrorCounts {
				corpus.ToolErrorCounts[name] += count
			}
		} else {
			corpus.EventFiles++
			corpus.EventToolStarts += file.EventToolStarts
			corpus.EventToolObservations += file.EventToolEnds
			corpus.EventToolErrors += file.EventToolErrors
			for name, count := range file.ToolErrorCounts {
				corpus.EventToolErrorCounts[name] += count
			}
		}
		corpus.Files = append(corpus.Files, file)
		if id != "" {
			taskIDs[id] = true
		}
	}
	corpus.TaskCount = len(taskIDs)
	corpus.FileCount = len(corpus.Files)
	if corpus.FileCount == 0 {
		return corpus, fmt.Errorf("no transcript/event trace files found under the configured roots")
	}
	return corpus, nil
}

func scanTranscript(data []byte, file *TraceFile) error {
	var records []json.RawMessage
	if err := json.Unmarshal(data, &records); err != nil {
		var envelope map[string]json.RawMessage
		if nestedErr := json.Unmarshal(data, &envelope); nestedErr != nil {
			return err
		}
		for _, key := range []string{"messages", "transcript", "entries"} {
			if raw := envelope[key]; len(raw) > 0 && json.Unmarshal(raw, &records) == nil {
				break
			}
		}
	}
	file.Records = len(records)
	file.ToolCounts = map[string]int{}
	file.ToolErrorCounts = map[string]int{}
	toolNamesByID := make(map[string]string)
	for _, raw := range records {
		var item map[string]any
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		collectTools(item, file)
		content, _ := item["content"].([]any)
		for _, rawBlock := range content {
			block, _ := rawBlock.(map[string]any)
			if stringValue(block["type"]) == "tool_use" {
				if id := stringValue(block["id"]); id != "" {
					toolNamesByID[id] = stringValue(block["name"])
				}
			}
		}
		role := stringValue(item["role"])
		if role == "assistant" {
			appendSignal(file, "assistant turn")
		}
		if role == "tool" || role == "function" {
			appendSignal(file, "tool result")
		}
	}
	for _, raw := range records {
		var item map[string]any
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		content, _ := item["content"].([]any)
		for _, rawBlock := range content {
			block, _ := rawBlock.(map[string]any)
			if stringValue(block["type"]) != "tool_result" {
				continue
			}
			file.ToolResults++
			name := toolNamesByID[stringValue(block["tool_use_id"])]
			if name == "" {
				name = "unknown"
			}
			if isError, ok := block["is_error"].(bool); ok && isError {
				file.ToolErrors++
				file.ToolErrorCounts[name]++
				appendSignal(file, "tool error: "+name)
			}
			file.ToolOutputBytes += resultBytes(block["content"])
		}
	}
	return nil
}

func scanJSONL(data []byte, file *TraceFile) error {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			file.Errors++
			continue
		}
		file.Records++
		event := item
		if nested, ok := item["event"].(map[string]any); ok {
			event = nested
		}
		collectTools(event, file)
		typeName := stringValue(event["type"])
		if typeName == "tool_execution_start" {
			file.EventToolStarts++
			if name := stringValue(event["tool"]); name != "" {
				file.ToolCalls++
				file.ToolCounts[name]++
			}
		}
		if typeName == "tool_execution_end" {
			file.EventToolEnds++
			file.ToolDurationMS += int64(numberValue(event["duration_ms"]))
			file.ToolOutputBytes += int64(numberValue(event["bytes"]))
			if errorText := stringValue(event["error"]); errorText != "" {
				file.EventToolErrors++
				file.ToolErrors++
				name := stringValue(event["tool"])
				if name == "" {
					name = "unknown"
				}
				file.ToolErrorCounts[name]++
				appendSignal(file, "tool error: "+name)
			}
		}
		if typeName != "" && (typeName == "tool_execution_start" || typeName == "tool_execution_end" || typeName == "turn_limit_reached" || typeName == "context_compacted" || typeName == "run_failed" || typeName == "run_completed") {
			if tool := stringValue(event["tool"]); tool != "" {
				appendSignal(file, "event: "+typeName+" tool: "+tool)
			} else {
				appendSignal(file, "event: "+typeName)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan JSONL after line %d: %w", lineNo, err)
	}
	return nil
}

func collectTools(item map[string]any, file *TraceFile) {
	if content, ok := item["content"].([]any); ok {
		for _, raw := range content {
			block, _ := raw.(map[string]any)
			if stringValue(block["type"]) == "tool_use" {
				if name := stringValue(block["name"]); name != "" {
					file.ToolCounts[name]++
					file.ToolCalls++
					appendSignal(file, "tool call: "+name)
				}
			}
		}
	}
	for _, key := range []string{"tool_calls", "toolCalls"} {
		calls, ok := item[key].([]any)
		if !ok {
			continue
		}
		for _, raw := range calls {
			call, _ := raw.(map[string]any)
			name := stringValue(call["name"])
			if fn, ok := call["function"].(map[string]any); ok {
				name = stringValue(fn["name"])
			}
			if name != "" {
				file.ToolCounts[name]++
				file.ToolCalls++
				appendSignal(file, "tool call: "+name)
			}
		}
	}
	if tool := stringValue(item["tool_name"]); tool != "" {
		file.ToolCounts[tool]++
		file.ToolCalls++
		appendSignal(file, "tool call: "+tool)
	}
	if tool := stringValue(item["name"]); tool != "" && (item["arguments"] != nil || item["input"] != nil) {
		file.ToolCounts[tool]++
		file.ToolCalls++
		appendSignal(file, "tool call: "+tool)
	}
}

func resultBytes(value any) int64 {
	switch content := value.(type) {
	case string:
		return int64(len(content))
	case []any:
		var total int64
		for _, item := range content {
			if block, ok := item.(map[string]any); ok {
				total += resultBytes(block["text"])
			}
		}
		return total
	default:
		return 0
	}
}

func numberValue(value any) float64 {
	number, _ := value.(float64)
	return number
}

func appendSignal(file *TraceFile, signal string) {
	signal = redactAndClip(signal, 240)
	if signal == "" {
		return
	}
	if len(file.LastSignals) == 120 {
		copy(file.LastSignals, file.LastSignals[1:])
		file.LastSignals = file.LastSignals[:len(file.LastSignals)-1]
	}
	file.LastSignals = append(file.LastSignals, signal)
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func redactAndClip(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > limit {
		value = value[:limit] + "…"
	}
	return value
}

func (c Corpus) Evidence(taskID string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Historical Sigma trace evidence\n\nTranscript files: %d; event files: %d; linked tasks: %d; records: %d. Transcript tool calls/results/errors: %d/%d/%d. Event tool starts/ends/errors: %d/%d/%d (transcript and event counts are kept separate).\n\n",
		c.TranscriptFiles, c.EventFiles, c.TaskCount, c.RecordCount, c.TranscriptToolCalls, c.TranscriptToolResults, c.TranscriptToolErrors, c.EventToolStarts, c.EventToolObservations, c.EventToolErrors)
	fmt.Fprintln(&b, "## Tool totals and observed failures")
	names := make([]string, 0, len(c.ToolCounts))
	for name := range c.ToolCounts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "- `%s`: %d transcript calls; %d transcript errors; %d event errors\n", name, c.ToolCounts[name], c.ToolErrorCounts[name], c.EventToolErrorCounts[name])
	}
	fmt.Fprintln(&b, "\n## Selected task attempts (behavioral excerpts; code-edit bodies omitted)")
	selected := 0
	for _, file := range c.Files {
		if taskID != "" && file.TaskID != taskID {
			continue
		}
		selected++
		fmt.Fprintf(&b, "\n### %s\nPath: `%s`; sha256: `%s`; format: %s; records: %d; tool calls: %d; tool results/errors: %d/%d; event starts/ends/errors: %d/%d/%d; observed tool duration/output bytes: %d/%d; parse errors: %d\n",
			file.TaskID, file.Path, file.SHA256, file.Format, file.Records, file.ToolCalls, file.ToolResults, file.ToolErrors, file.EventToolStarts, file.EventToolEnds, file.EventToolErrors, file.ToolDurationMS, file.ToolOutputBytes, file.Errors)
		for _, signal := range file.LastSignals {
			if strings.Contains(signal, "tool call: edit_file") || strings.Contains(signal, "tool call: apply_patch") || strings.Contains(signal, "tool call: create_file") {
				fmt.Fprintln(&b, "- tool call: code edit [body omitted]")
				continue
			}
			fmt.Fprintf(&b, "- %s\n", signal)
		}
	}
	if selected == 0 {
		fmt.Fprintln(&b, "No trace file matched the selected task ID.")
	}
	if len(c.Errors) > 0 {
		fmt.Fprintf(&b, "\nFiles with ingestion errors: %d (see corpus.json).\n", len(c.Errors))
	}
	return b.String()
}

// GeneralEvidence returns cross-task aggregates for RSI candidate generation.
// It intentionally omits task identifiers, individual file paths, hashes, and
// per-task signals so the optimizer cannot specialize to the confirmation task.
func (c Corpus) GeneralEvidence() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Cross-task Sigma trace summary\n\nLinked tasks: %d; transcript files: %d; event files: %d; records: %d. Transcript tool calls/results/errors: %d/%d/%d. Event tool starts/ends/errors: %d/%d/%d. Counts from transcripts and event logs are kept separate because they may overlap.\n\n",
		c.TaskCount, c.TranscriptFiles, c.EventFiles, c.RecordCount, c.TranscriptToolCalls, c.TranscriptToolResults, c.TranscriptToolErrors, c.EventToolStarts, c.EventToolObservations, c.EventToolErrors)
	fmt.Fprintln(&b, "## Aggregate tool outcomes")
	names := make([]string, 0, len(c.ToolCounts))
	for name := range c.ToolCounts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "- `%s`: %d transcript calls; %d transcript errors; %d event errors\n", name, c.ToolCounts[name], c.ToolErrorCounts[name], c.EventToolErrorCounts[name])
	}
	if len(c.Errors) > 0 {
		fmt.Fprintf(&b, "\nTrace ingestion skipped or could not parse %d files; raw paths and contents are withheld.\n", len(c.Errors))
	}
	return b.String()
}
