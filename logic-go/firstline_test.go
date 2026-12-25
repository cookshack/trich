package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFirstLineModeMetadata(t *testing.T) {
	buf := &Buffer{
		Name: "script",
		Text: "#!/usr/bin/env python\nprint(1)\n",
	}
	legacy := makeViewBufferMode(buf, false)
	lb, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy buffer: %v", err)
	}
	if strings.Contains(string(lb), "first_line") {
		t.Fatalf("legacy view buffer unexpectedly emitted first_line: %s", lb)
	}
	if !strings.Contains(string(lb), `"text":"#!/usr/bin/env python\nprint(1)\n"`) {
		t.Fatalf("legacy view buffer lost full text: %s", lb)
	}
	windowed := makeViewBufferMode(buf, true)
	wb, err := json.Marshal(windowed)
	if err != nil {
		t.Fatalf("marshal windowed buffer: %v", err)
	}
	if !strings.Contains(string(wb), `"first_line":"#!/usr/bin/env python"`) {
		t.Fatalf("windowed view buffer missing first_line metadata: %s", wb)
	}
	if strings.Contains(string(wb), `"text"`) {
		t.Fatalf("windowed view buffer leaked full text: %s", wb)
	}

	// Empty/plain first lines are still emitted in windowed metadata so the
	// host can distinguish a known empty first line from absent metadata.
	if got := makeViewBufferMode(&Buffer{Name: "empty.txt"}, true).FirstLine; got != "" {
		t.Fatalf("empty buffer first_line = %q, want empty", got)
	}

	// Bounded to viewWindowMaxLineBytes without splitting a UTF-8 sequence.
	long := &Buffer{Name: "long.txt", Text: strings.Repeat("a", 5000) + "\n"}
	if got := bufferFirstLineForMode(long); len(got) != viewWindowMaxLineBytes {
		t.Fatalf("long first_line bytes = %d, want %d", len(got), viewWindowMaxLineBytes)
	}
	split := &Buffer{
		Name: "split.txt",
		Text: strings.Repeat("a", viewWindowMaxLineBytes-1) + "é\n",
	}
	got := bufferFirstLineForMode(split)
	if len(got) != viewWindowMaxLineBytes-1 {
		t.Fatalf("UTF-8 split first_line bytes = %d, want %d", len(got), viewWindowMaxLineBytes-1)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("truncated first_line is not valid UTF-8: %q", got)
	}

	// Top-level legacy vs windowed view buffer projection.
	core := &SliceCore{
		Cols:    80,
		Rows:    24,
		Current: 0,
		NextID:  2,
		Buffers: []*Buffer{buf},
	}
	bufferObj := func(v View) map[string]any {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal view: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal view: %v", err)
		}
		bm, _ := m["buffer"].(map[string]any)
		if bm == nil {
			t.Fatalf("view missing buffer object: %s", raw)
		}
		return bm
	}
	legacyTop := bufferObj(buildViewMode(core, 1, false))
	if _, ok := legacyTop["first_line"]; ok {
		t.Fatalf("legacy top buffer unexpectedly has first_line: %v", legacyTop)
	}
	if legacyTop["text"] != buf.Text {
		t.Fatalf("legacy top buffer text mismatch: %v", legacyTop["text"])
	}
	winTop := bufferObj(buildViewMode(core, 2, true))
	if winTop["first_line"] != "#!/usr/bin/env python" {
		t.Fatalf("windowed top buffer first_line = %v", winTop["first_line"])
	}
	if _, ok := winTop["text"]; ok {
		t.Fatalf("windowed top buffer leaked text: %v", winTop)
	}
}
