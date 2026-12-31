package jiratempo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type adfDoc struct {
	Type    string    `json:"type"`
	Version int       `json:"version"`
	Content []adfNode `json:"content"`
}

type adfNode struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Text    string         `json:"text,omitempty"`
	Marks   []adfMark      `json:"marks,omitempty"`
	Content []adfNode      `json:"content,omitempty"`
}

type adfMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

var (
	headingLineRe = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	bulletLineRe  = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	orderedLineRe = regexp.MustCompile(`^\s*\d+[.)]\s+(.*)$`)
	inlineTokenRe = regexp.MustCompile("(`[^`]+`|\\[[^\\]]+\\]\\(https?://[^\\s)]+\\)|\\*\\*[^*]+\\*\\*|\\*[^*\\s][^*]*\\*)")
)

func parseInlineMarks(text string) []adfNode {
	if text == "" {
		return nil
	}
	var nodes []adfNode
	pos := 0
	matches := inlineTokenRe.FindAllStringIndex(text, -1)
	for _, m := range matches {
		if m[0] > pos {
			nodes = append(nodes, adfNode{Type: "text", Text: text[pos:m[0]]})
		}
		tok := text[m[0]:m[1]]
		switch {
		case strings.HasPrefix(tok, "`") && strings.HasSuffix(tok, "`") && len(tok) >= 2:
			nodes = append(nodes, adfNode{
				Type:  "text",
				Text:  tok[1 : len(tok)-1],
				Marks: []adfMark{{Type: "code"}},
			})
		case strings.HasPrefix(tok, "**") && strings.HasSuffix(tok, "**") && len(tok) >= 4:
			nodes = append(nodes, adfNode{
				Type:  "text",
				Text:  tok[2 : len(tok)-2],
				Marks: []adfMark{{Type: "strong"}},
			})
		case strings.HasPrefix(tok, "*") && strings.HasSuffix(tok, "*") && len(tok) >= 2:
			nodes = append(nodes, adfNode{
				Type:  "text",
				Text:  tok[1 : len(tok)-1],
				Marks: []adfMark{{Type: "em"}},
			})
		case strings.HasPrefix(tok, "[") && strings.Contains(tok, "](") && strings.HasSuffix(tok, ")"):
			idx := strings.Index(tok, "](")
			label := tok[1:idx]
			href := tok[idx+2 : len(tok)-1]
			if label == "" {
				label = href
			}
			nodes = append(nodes, adfNode{
				Type:  "text",
				Text:  label,
				Marks: []adfMark{{Type: "link", Attrs: map[string]any{"href": href}}},
			})
		default:
			nodes = append(nodes, adfNode{Type: "text", Text: tok})
		}
		pos = m[1]
	}
	if pos < len(text) {
		nodes = append(nodes, adfNode{Type: "text", Text: text[pos:]})
	}
	return nodes
}

func makeParagraph(lines []string) adfNode {
	var content []adfNode
	for i, line := range lines {
		if i > 0 {
			content = append(content, adfNode{Type: "hardBreak"})
		}
		content = append(content, parseInlineMarks(line)...)
	}
	return adfNode{Type: "paragraph", Content: content}
}

// MarkdownToADF converts common Markdown into Atlassian Document Format v1 JSON.
func MarkdownToADF(md string) json.RawMessage {
	normalized := strings.ReplaceAll(md, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	var blocks []adfNode
	var paraLines []string
	flushPara := func() {
		if len(paraLines) == 0 {
			return
		}
		blocks = append(blocks, makeParagraph(paraLines))
		paraLines = nil
	}

	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// Fenced code block
		if strings.HasPrefix(trimmed, "```") {
			flushPara()
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++ // skip closing fence
			}
			node := adfNode{Type: "codeBlock"}
			if lang != "" {
				node.Attrs = map[string]any{"language": lang}
			}
			codeText := strings.Join(codeLines, "\n")
			if codeText != "" {
				node.Content = []adfNode{{Type: "text", Text: codeText}}
			}
			blocks = append(blocks, node)
			continue
		}

		// Blank line
		if trimmed == "" {
			flushPara()
			i++
			continue
		}

		// Heading
		if m := headingLineRe.FindStringSubmatch(line); m != nil {
			flushPara()
			level := len(m[1])
			blocks = append(blocks, adfNode{
				Type:    "heading",
				Attrs:   map[string]any{"level": level},
				Content: parseInlineMarks(strings.TrimSpace(m[2])),
			})
			i++
			continue
		}

		// Blockquote
		if strings.HasPrefix(trimmed, ">") {
			flushPara()
			var quoteLines []string
			for i < len(lines) {
				qTrim := strings.TrimSpace(lines[i])
				if !strings.HasPrefix(qTrim, ">") {
					break
				}
				qText := strings.TrimPrefix(qTrim, ">")
				qText = strings.TrimPrefix(qText, " ")
				quoteLines = append(quoteLines, qText)
				i++
			}
			blocks = append(blocks, adfNode{
				Type:    "blockquote",
				Content: []adfNode{makeParagraph(quoteLines)},
			})
			continue
		}

		// Bullet list
		if bulletLineRe.MatchString(line) {
			flushPara()
			var items []adfNode
			for i < len(lines) {
				m := bulletLineRe.FindStringSubmatch(lines[i])
				if m == nil {
					break
				}
				items = append(items, adfNode{
					Type:    "listItem",
					Content: []adfNode{{Type: "paragraph", Content: parseInlineMarks(strings.TrimSpace(m[1]))}},
				})
				i++
			}
			blocks = append(blocks, adfNode{Type: "bulletList", Content: items})
			continue
		}

		// Ordered list
		if orderedLineRe.MatchString(line) {
			flushPara()
			var items []adfNode
			for i < len(lines) {
				m := orderedLineRe.FindStringSubmatch(lines[i])
				if m == nil {
					break
				}
				items = append(items, adfNode{
					Type:    "listItem",
					Content: []adfNode{{Type: "paragraph", Content: parseInlineMarks(strings.TrimSpace(m[1]))}},
				})
				i++
			}
			blocks = append(blocks, adfNode{Type: "orderedList", Content: items})
			continue
		}

		paraLines = append(paraLines, line)
		i++
	}
	flushPara()

	if len(blocks) == 0 {
		blocks = []adfNode{{Type: "paragraph", Content: []adfNode{}}}
	}
	doc := adfDoc{
		Type:    "doc",
		Version: 1,
		Content: blocks,
	}
	buf, _ := json.Marshal(doc)
	return json.RawMessage(buf)
}

// BuildADFFromText converts plain text lines into a minimal ADF v1 document.
func BuildADFFromText(text string) map[string]any {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	content := make([]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			content = append(content, map[string]any{"type": "paragraph", "content": []any{}})
			continue
		}
		content = append(content, map[string]any{
			"type": "paragraph",
			"content": []any{
				map[string]any{"type": "text", "text": line},
			},
		})
	}
	return map[string]any{
		"type":    "doc",
		"version": 1,
		"content": content,
	}
}

// ExtractADFText extracts readable Markdown-like plain text from an ADF JSON document and reports whether it contains rich formatting nodes.
func ExtractADFText(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", false
	}
	var root map[string]any
	if err := json.Unmarshal(trimmed, &root); err != nil {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			return s, false
		}
		return "", false
	}
	hasRich := false
	var walkInline func(n map[string]any, sb *strings.Builder)
	walkInline = func(n map[string]any, sb *strings.Builder) {
		nodeType, _ := n["type"].(string)
		if marks, ok := n["marks"].([]any); ok && len(marks) > 0 {
			hasRich = true
		}
		switch nodeType {
		case "text":
			if t, ok := n["text"].(string); ok {
				sb.WriteString(t)
			}
		case "hardBreak":
			sb.WriteByte('\n')
		case "mention":
			if attrs, ok := n["attrs"].(map[string]any); ok {
				if txt, ok := attrs["text"].(string); ok && txt != "" {
					sb.WriteString(txt)
				}
			}
		default:
			if children, ok := n["content"].([]any); ok {
				for _, ch := range children {
					if cm, ok := ch.(map[string]any); ok {
						walkInline(cm, sb)
					}
				}
			}
		}
	}

	var renderBlock func(n map[string]any) string
	renderBlock = func(n map[string]any) string {
		nodeType, _ := n["type"].(string)
		switch nodeType {
		case "paragraph":
			var sb strings.Builder
			if children, ok := n["content"].([]any); ok {
				for _, ch := range children {
					if cm, ok := ch.(map[string]any); ok {
						walkInline(cm, &sb)
					}
				}
			}
			return sb.String()
		case "heading":
			hasRich = true
			level := 2
			if attrs, ok := n["attrs"].(map[string]any); ok {
				if lv, ok := attrs["level"].(float64); ok && lv >= 1 && lv <= 6 {
					level = int(lv)
				}
			}
			var sb strings.Builder
			if children, ok := n["content"].([]any); ok {
				for _, ch := range children {
					if cm, ok := ch.(map[string]any); ok {
						walkInline(cm, &sb)
					}
				}
			}
			return strings.Repeat("#", level) + " " + sb.String()
		case "bulletList":
			hasRich = true
			var lines []string
			if children, ok := n["content"].([]any); ok {
				for _, ch := range children {
					item, ok := ch.(map[string]any)
					if !ok {
						continue
					}
					var parts []string
					if ic, ok := item["content"].([]any); ok {
						for _, sub := range ic {
							if sm, ok := sub.(map[string]any); ok {
								parts = append(parts, renderBlock(sm))
							}
						}
					}
					lines = append(lines, "- "+strings.Join(parts, "\n  "))
				}
			}
			return strings.Join(lines, "\n")
		case "orderedList":
			hasRich = true
			var lines []string
			if children, ok := n["content"].([]any); ok {
				for idx, ch := range children {
					item, ok := ch.(map[string]any)
					if !ok {
						continue
					}
					var parts []string
					if ic, ok := item["content"].([]any); ok {
						for _, sub := range ic {
							if sm, ok := sub.(map[string]any); ok {
								parts = append(parts, renderBlock(sm))
							}
						}
					}
					lines = append(lines, fmt.Sprintf("%d. %s", idx+1, strings.Join(parts, "\n   ")))
				}
			}
			return strings.Join(lines, "\n")
		case "codeBlock":
			hasRich = true
			lang := ""
			if attrs, ok := n["attrs"].(map[string]any); ok {
				lang, _ = attrs["language"].(string)
			}
			var sb strings.Builder
			if children, ok := n["content"].([]any); ok {
				for _, ch := range children {
					if cm, ok := ch.(map[string]any); ok {
						walkInline(cm, &sb)
					}
				}
			}
			return "```" + lang + "\n" + sb.String() + "\n```"
		case "blockquote":
			hasRich = true
			var lines []string
			if children, ok := n["content"].([]any); ok {
				for _, ch := range children {
					if cm, ok := ch.(map[string]any); ok {
						lines = append(lines, "> "+renderBlock(cm))
					}
				}
			}
			return strings.Join(lines, "\n")
		case "mediaSingle", "media", "mediaGroup":
			hasRich = true
			return "[附件/图片]"
		case "rule":
			hasRich = true
			return "---"
		case "table":
			hasRich = true
			return "[表格]"
		default:
			var sb strings.Builder
			walkInline(n, &sb)
			return sb.String()
		}
	}

	children, _ := root["content"].([]any)
	blocks := make([]string, 0, len(children))
	for _, ch := range children {
		if cm, ok := ch.(map[string]any); ok {
			blocks = append(blocks, renderBlock(cm))
		}
	}
	return strings.Join(blocks, "\n"), hasRich
}
