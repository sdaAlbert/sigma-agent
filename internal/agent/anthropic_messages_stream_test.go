package agent

import (
	"strings"
	"testing"
)

func TestDecodeMessagesStreamAccumulatesToolInput(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call-1","name":"read_file","input":{}}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"README.md\"}"}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
		"",
	}, "\n\n") + "\n"

	response, err := decodeMessagesStream(strings.NewReader(stream), nil)
	if err != nil {
		t.Fatalf("decodeMessagesStream() error = %v", err)
	}
	if len(response.Content) != 1 {
		t.Fatalf("content blocks = %d, want 1", len(response.Content))
	}
	block := response.Content[0]
	if block.Type != "tool_use" || block.Name != "read_file" {
		t.Fatalf("tool block = %#v", block)
	}
	if got, want := string(block.Input), `{"path":"README.md"}`; got != want {
		t.Fatalf("tool input = %s, want %s", got, want)
	}
	if response.StopReason != "tool_use" {
		t.Fatalf("stop reason = %q, want tool_use", response.StopReason)
	}
}

func TestDecodeMessagesStreamReportsNonToolBlockMetadata(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"type":"content_block_start","index":3,"content_block":{"type":"text","name":"diagnostic-only"}}`,
		`data: {"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"private query\"}"}}`,
		"",
	}, "\n\n") + "\n"

	_, err := decodeMessagesStream(strings.NewReader(stream), nil)
	if err == nil {
		t.Fatal("decodeMessagesStream() succeeded, want a non-tool block error")
	}
	message := err.Error()
	for _, want := range []string{`block 3`, `type="text"`, `name="diagnostic-only"`} {
		if !strings.Contains(message, want) {
			t.Errorf("error %q does not contain %q", message, want)
		}
	}
	if strings.Contains(message, "private query") {
		t.Fatal("error should report protocol metadata without including tool arguments")
	}
}

func TestDecodeMessagesStreamAccumulatesServerToolInputWithoutDispatch(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"server_tool_use","id":"srvtoolu-1","name":"web_search","input":{}}}`,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"official API docs\"}"}}`,
		`data: {"type":"content_block_stop","index":2}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		"",
	}, "\n\n") + "\n"

	var events []ModelEvent
	response, err := decodeMessagesStream(strings.NewReader(stream), func(event ModelEvent) {
		events = append(events, event)
	})
	if err != nil {
		t.Fatalf("decodeMessagesStream() error = %v", err)
	}
	if len(response.Content) != 1 {
		t.Fatalf("content blocks = %d, want 1", len(response.Content))
	}
	block := response.Content[0]
	if block.Type != "server_tool_use" || block.Name != "web_search" {
		t.Fatalf("server tool block = %#v", block)
	}
	if got, want := string(block.Input), `{"query":"official API docs"}`; got != want {
		t.Fatalf("server tool input = %s, want %s", got, want)
	}
	if len(events) != 0 {
		t.Fatalf("server-side tool emitted client dispatch events: %#v", events)
	}
}
