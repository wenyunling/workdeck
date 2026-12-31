package jiratempo

import (
	"encoding/json"
	"testing"
)

func TestMarkdownToADF(t *testing.T) {
	md := "# Title\n\nHello **world** with `code` and [link](https://example.com) and *em*.\n\n- item 1\n- item 2\n\n1. first\n2. second\n\n> quoted\n\n```go\nfmt.Println(1)\n```"
	raw := MarkdownToADF(md)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if doc["type"] != "doc" || doc["version"] != float64(1) {
		t.Fatalf("unexpected doc envelope: %#v", doc)
	}
	content, ok := doc["content"].([]any)
	if !ok || len(content) != 6 {
		t.Fatalf("expected 6 blocks, got %d (%s)", len(content), string(raw))
	}
	wantTypes := []string{"heading", "paragraph", "bulletList", "orderedList", "blockquote", "codeBlock"}
	for idx, wt := range wantTypes {
		block := content[idx].(map[string]any)
		if block["type"] != wt {
			t.Fatalf("block %d: want %s, got %v", idx, wt, block["type"])
		}
	}
	// Verify inline marks in paragraph
	para := content[1].(map[string]any)["content"].([]any)
	foundStrong, foundCode, foundLink, foundEm := false, false, false, false
	for _, n := range para {
		node := n.(map[string]any)
		if marks, ok := node["marks"].([]any); ok {
			for _, m := range marks {
				switch m.(map[string]any)["type"] {
				case "strong":
					foundStrong = true
				case "code":
					foundCode = true
				case "link":
					foundLink = true
				case "em":
					foundEm = true
				}
			}
		}
	}
	if !foundStrong || !foundCode || !foundLink || !foundEm {
		t.Fatalf("missing inline marks: strong=%v code=%v link=%v em=%v", foundStrong, foundCode, foundLink, foundEm)
	}
}
