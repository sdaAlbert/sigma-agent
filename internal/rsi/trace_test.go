package rsi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIngestTraceRootsProducesAnswerFreeBehaviorEvidence(t *testing.T) {
	root := t.TempDir()
	tracePath := filepath.Join(root, "sphinx-doc__sphinx-8035", "transcript.json")
	if err := os.MkdirAll(filepath.Dir(tracePath), 0o700); err != nil {
		t.Fatal(err)
	}
	data := `[
{"role":"assistant","content":[{"type":"text","text":"Try this hidden solution implementation"},{"type":"tool_use","id":"call-1","name":"read_file","input":{"path":"file.go"}}]},
{"role":"tool","content":[{"type":"tool_result","tool_use_id":"call-1","is_error":false,"content":"secret source code must not appear"}]},
{"role":"assistant","content":[{"type":"tool_use","id":"call-2","name":"edit_file","input":{"replacement":"private code"}}]},
{"role":"tool","content":[{"type":"tool_result","tool_use_id":"call-2","is_error":true,"content":"secret tool error"}]}
]`
	if err := os.WriteFile(tracePath, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	corpus, err := IngestTraceRoots([]string{root}, "")
	if err != nil {
		t.Fatal(err)
	}
	if corpus.FileCount != 1 || corpus.TaskCount != 1 || corpus.TranscriptToolCalls != 2 {
		t.Fatalf("unexpected corpus totals: %+v", corpus)
	}
	if corpus.ToolCounts["read_file"] != 1 || corpus.ToolCounts["edit_file"] != 1 {
		t.Fatalf("tool counts = %#v", corpus.ToolCounts)
	}
	if corpus.TranscriptToolResults != 2 || corpus.TranscriptToolErrors != 1 || corpus.ToolErrorCounts["edit_file"] != 1 {
		t.Fatalf("unexpected transcript outcomes: results=%d errors=%d by-tool=%#v", corpus.TranscriptToolResults, corpus.TranscriptToolErrors, corpus.ToolErrorCounts)
	}
	evidence := corpus.Evidence("sphinx-doc__sphinx-8035")
	for _, secret := range []string{"hidden solution implementation", "secret source code", "private code", "secret tool error"} {
		if strings.Contains(evidence, secret) {
			t.Fatalf("evidence leaked trace content %q", secret)
		}
	}
	if !strings.Contains(evidence, "tool call: code edit [body omitted]") {
		t.Fatalf("evidence did not preserve edit behavior: %s", evidence)
	}
	if !strings.Contains(evidence, "tool error: edit_file") {
		t.Fatalf("evidence omitted tool failure classification: %s", evidence)
	}
}

func TestIngestNestedEventToolOutcomesWithoutEventPayloads(t *testing.T) {
	root := t.TempDir()
	tracePath := filepath.Join(root, "sphinx-doc__sphinx-8035", "events.jsonl")
	if err := os.MkdirAll(filepath.Dir(tracePath), 0o700); err != nil {
		t.Fatal(err)
	}
	data := "{\"event\":{\"type\":\"tool_execution_start\",\"tool\":\"run_command\"},\"type\":\"agent_event\"}\n" +
		"{\"event\":{\"type\":\"tool_execution_end\",\"tool\":\"run_command\",\"duration_ms\":19,\"bytes\":123,\"error\":\"private exception text\"},\"type\":\"agent_event\"}\n"
	if err := os.WriteFile(tracePath, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	corpus, err := IngestTraceRoots([]string{root}, "")
	if err != nil {
		t.Fatal(err)
	}
	if corpus.EventToolStarts != 1 || corpus.EventToolObservations != 1 || corpus.EventToolErrors != 1 || corpus.EventToolErrorCounts["run_command"] != 1 {
		t.Fatalf("unexpected event outcomes: %+v", corpus)
	}
	file := corpus.Files[0]
	if file.ToolDurationMS != 19 || file.ToolOutputBytes != 123 {
		t.Fatalf("duration/output bytes = %d/%d, want 19/123", file.ToolDurationMS, file.ToolOutputBytes)
	}
	evidence := corpus.Evidence("sphinx-doc__sphinx-8035")
	if strings.Contains(evidence, "private exception text") {
		t.Fatalf("evidence leaked tool error payload: %s", evidence)
	}
}

func TestGeneralEvidenceAggregatesWithoutTaskIdentifiersOrPaths(t *testing.T) {
	root := t.TempDir()
	tracePath := filepath.Join(root, "sphinx-doc__sphinx-8035", "transcript.json")
	if err := os.MkdirAll(filepath.Dir(tracePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracePath, []byte(`[{"role":"assistant","content":[{"type":"tool_use","id":"call-1","name":"read_file","input":{"path":"README.md"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-1","content":"private-result-payload"}]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	corpus, err := IngestTraceRoots([]string{root}, "")
	if err != nil {
		t.Fatal(err)
	}
	evidence := corpus.GeneralEvidence()
	for _, withheld := range []string{"sphinx-doc__sphinx-8035", tracePath, "sha256", "README.md", "private-result-payload"} {
		if strings.Contains(evidence, withheld) {
			t.Errorf("general evidence leaked %q: %s", withheld, evidence)
		}
	}
	if !strings.Contains(evidence, "read_file") || !strings.Contains(evidence, "1 transcript calls") {
		t.Fatalf("general evidence omitted aggregate tool behavior: %s", evidence)
	}
}
