package slack

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestBuildPayload_FormatBlocks_Single: a single chunk with FormatBlocks
func TestBuildPayload_FormatBlocks_Single(t *testing.T) {
	chunks := []string{"hello"}
	p := buildPayload(FormatBlocks, chunks)
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal err = %v", err)
	}
	got := string(body)
	if !strings.Contains(got, `"blocks":[`) {
		t.Errorf("expected blocks array; got %s", got)
	}
	if !strings.Contains(got, `"type":"section"`) {
		t.Errorf("expected section block; got %s", got)
	}
	if !strings.Contains(got, `"type":"mrkdwn"`) {
		t.Errorf("expected mrkdwn text type; got %s", got)
	}
	if !strings.Contains(got, `"text":"hello"`) {
		t.Errorf("expected text=hello; got %s", got)
	}
}

// TestBuildPayload_FormatBlocks_Multiple: each of several chunks becomes its own block
func TestBuildPayload_FormatBlocks_Multiple(t *testing.T) {
	chunks := []string{"a", "b", "c"}
	p := buildPayload(FormatBlocks, chunks)
	pl, ok := p.(blockKitPayload)
	if !ok {
		t.Fatalf("expected blockKitPayload; got %T", p)
	}
	if len(pl.Blocks) != 3 {
		t.Errorf("expected 3 blocks; got %d", len(pl.Blocks))
	}
	for i, b := range pl.Blocks {
		if b.Type != "section" {
			t.Errorf("block %d: expected type=section; got %s", i, b.Type)
		}
		if b.Text.Type != "mrkdwn" {
			t.Errorf("block %d: expected text.type=mrkdwn; got %s", i, b.Text.Type)
		}
		if b.Text.Text != chunks[i] {
			t.Errorf("block %d: expected text=%s; got %s", i, chunks[i], b.Text.Text)
		}
	}
}

// TestBuildPayload_FormatText_Single: a single chunk with FormatText
func TestBuildPayload_FormatText_Single(t *testing.T) {
	chunks := []string{"hello"}
	p := buildPayload(FormatText, chunks)
	pl, ok := p.(textPayload)
	if !ok {
		t.Fatalf("expected textPayload; got %T", p)
	}
	if pl.Text != "hello" {
		t.Errorf("expected text=hello; got %s", pl.Text)
	}
}

// TestBuildPayload_FormatText_Multiple: multiple chunks are joined with newlines
func TestBuildPayload_FormatText_Multiple(t *testing.T) {
	chunks := []string{"a", "b", "c"}
	p := buildPayload(FormatText, chunks)
	pl := p.(textPayload)
	if pl.Text != "a\nb\nc" {
		t.Errorf("expected text=a\\nb\\nc; got %q", pl.Text)
	}
}

// TestBuildPayload_FormatText_Empty: empty chunks
func TestBuildPayload_FormatText_Empty(t *testing.T) {
	p := buildPayload(FormatText, nil)
	pl := p.(textPayload)
	if pl.Text != "" {
		t.Errorf("expected empty text; got %q", pl.Text)
	}
}

// TestJoinChunks_SingleAlloc: a single chunk short-circuits
func TestJoinChunks_SingleAlloc(t *testing.T) {
	got := joinChunks([]string{"only"})
	if got != "only" {
		t.Errorf("expected 'only'; got %q", got)
	}
}
