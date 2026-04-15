package blogcodec

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	xhtml "golang.org/x/net/html"
	"gopkg.in/yaml.v3"
)

type URLKind string

const (
	URLKindLink  URLKind = "link"
	URLKindImage URLKind = "image"
)

type URLContext struct {
	Kind URLKind
	Raw  string
}

type ConvertOptions struct {
	TransformURL func(URLContext) string
}

type MarkdownToNaverResult struct {
	Title       string
	HTML        string
	Frontmatter map[string]any
}

func MarkdownToNaver(markdown string, opts *ConvertOptions) (MarkdownToNaverResult, error) {
	frontmatter, body, err := splitFrontmatter(markdown)
	if err != nil {
		return MarkdownToNaverResult{}, err
	}

	renderer := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote),
	)

	var buf bytes.Buffer
	if err := renderer.Convert([]byte(body), &buf); err != nil {
		return MarkdownToNaverResult{}, fmt.Errorf("markdown conversion failed: %w", err)
	}

	root, err := parseFragment(buf.String())
	if err != nil {
		return MarkdownToNaverResult{}, fmt.Errorf("html fragment parse failed: %w", err)
	}

	transformCodeBlocksForNaver(root)
	styleNaverTree(root, opts)

	htmlOut, err := renderChildren(root)
	if err != nil {
		return MarkdownToNaverResult{}, fmt.Errorf("html render failed: %w", err)
	}
	htmlOut = strings.ReplaceAll(htmlOut, "\u00a0", "&nbsp;")

	if tags := extractTagList(frontmatter["tags"]); len(tags) > 0 {
		htmlOut += fmt.Sprintf("<p>%s</p>", strings.Join(tags, " "))
	}

	return MarkdownToNaverResult{
		Title:       extractTitle(body),
		HTML:        strings.TrimSpace(htmlOut),
		Frontmatter: frontmatter,
	}, nil
}

func NaverToMarkdown(inputHTML string) (string, error) {
	inputHTML = normalizeNaverInputHTML(inputHTML)

	root, err := parseFragment(inputHTML)
	if err != nil {
		return "", fmt.Errorf("html fragment parse failed: %w", err)
	}
	normalizeNaverEditorTree(root)

	var b strings.Builder
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		writeBlockMarkdown(&b, child)
	}

	output := cleanupMarkdown(b.String())
	if output == "" {
		return "", nil
	}
	return output + "\n", nil
}

func splitFrontmatter(input string) (map[string]any, string, error) {
	frontmatter := map[string]any{}
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return frontmatter, input, nil
	}

	rest := normalized[len("---\n"):]
	end := strings.Index(rest, "\n---\n")
	if end == -1 {
		return frontmatter, input, nil
	}

	rawFrontmatter := rest[:end]
	body := rest[end+len("\n---\n"):]

	if err := yaml.Unmarshal([]byte(rawFrontmatter), &frontmatter); err != nil {
		return nil, "", fmt.Errorf("frontmatter parse failed: %w", err)
	}

	return frontmatter, body, nil
}

func extractTitle(markdown string) string {
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
	}
	return ""
}

func extractTagList(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return prependTagPrefix(v)
	case []any:
		tags := make([]string, 0, len(v))
		for _, item := range v {
			text := strings.TrimSpace(fmt.Sprint(item))
			if text == "" {
				continue
			}
			tags = append(tags, text)
		}
		return prependTagPrefix(tags)
	default:
		return nil
	}
}

func prependTagPrefix(tags []string) []string {
	withPrefix := make([]string, 0, len(tags))
	for _, tag := range tags {
		if strings.HasPrefix(tag, "#") {
			withPrefix = append(withPrefix, tag)
			continue
		}
		withPrefix = append(withPrefix, "#"+tag)
	}
	return withPrefix
}

func parseFragment(fragment string) (*xhtml.Node, error) {
	doc, err := xhtml.Parse(strings.NewReader("<!doctype html><html><body><div id=\"__root__\">" + fragment + "</div></body></html>"))
	if err != nil {
		return nil, err
	}

	var root *xhtml.Node
	var walk func(*xhtml.Node)
	walk = func(node *xhtml.Node) {
		if root != nil {
			return
		}
		if node.Type == xhtml.ElementNode && node.Data == "div" && attrValue(node, "id") == "__root__" {
			root = node
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	if root == nil {
		return nil, fmt.Errorf("root container missing")
	}
	return root, nil
}

func normalizeNaverInputHTML(input string) string {
	trimmed := strings.TrimPrefix(input, "\ufeff")
	trimmed = strings.TrimPrefix(trimmed, "癤?")
	if strings.HasPrefix(trimmed, "span data-input-buffer=") {
		trimmed = "<" + trimmed
	}
	return trimmed
}

func normalizeNaverEditorTree(root *xhtml.Node) {
	var walk func(*xhtml.Node)
	walk = func(parent *xhtml.Node) {
		for child := parent.FirstChild; child != nil; {
			next := child.NextSibling

			if shouldDropNaverNode(child) {
				parent.RemoveChild(child)
				child = next
				continue
			}

			walk(child)
			child = next
		}
	}
	walk(root)
}

func shouldDropNaverNode(node *xhtml.Node) bool {
	if node == nil {
		return false
	}
	if node.Type == xhtml.TextNode {
		text := strings.TrimSpace(node.Data)
		return text == "癤?"
	}
	if node.Type != xhtml.ElementNode {
		return false
	}

	switch node.Data {
	case "script", "style", "button", "input", "select", "textarea":
		return true
	}

	class := strings.ToLower(attrValue(node, "class"))
	id := strings.ToLower(attrValue(node, "id"))

	if node.Data == "span" && strings.Contains(attrValue(node, "data-input-buffer"), "INPUT_BUFFER_DATA") {
		return true
	}
	if strings.Contains(class, "__se-toolbar-slot") ||
		strings.Contains(class, "se-cell-controlbar") ||
		strings.Contains(class, "se-cell-context-menu") ||
		strings.Contains(class, "se-cell-size-controlbar") ||
		strings.Contains(class, "se-placeholder") ||
		strings.Contains(class, "se-blind") ||
		strings.Contains(class, "se-component-edge-button") ||
		strings.Contains(class, "__edge-area") {
		return true
	}
	if strings.Contains(class, "__se-cursor-unrelated") && !strings.Contains(class, "se-module-text") {
		return true
	}
	if strings.Contains(id, "se-cell") && strings.Contains(class, "control") {
		return true
	}

	return false
}

func renderChildren(parent *xhtml.Node) (string, error) {
	var b strings.Builder
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if err := xhtml.Render(&b, child); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func transformCodeBlocksForNaver(root *xhtml.Node) {
	var walk func(*xhtml.Node)
	walk = func(parent *xhtml.Node) {
		for child := parent.FirstChild; child != nil; {
			next := child.NextSibling

			if child.Type == xhtml.ElementNode && child.Data == "pre" {
				replacement := buildNaverCodeBlockNode(child)
				if replacement != nil {
					parent.InsertBefore(replacement, child)
					parent.RemoveChild(child)
				}
				child = next
				continue
			}

			walk(child)
			child = next
		}
	}
	walk(root)
}

func buildNaverCodeBlockNode(pre *xhtml.Node) *xhtml.Node {
	if pre == nil || pre.Type != xhtml.ElementNode || pre.Data != "pre" {
		return nil
	}

	codeNode := findFirstElement(pre, "code")
	lang := ""
	raw := strings.TrimRight(extractCodeText(pre), "\n")
	if codeNode != nil {
		class := attrValue(codeNode, "class")
		if strings.HasPrefix(class, "language-") {
			lang = strings.TrimPrefix(class, "language-")
		}
		raw = strings.TrimRight(extractCodeText(codeNode), "\n")
	}

	attrs := []xhtml.Attribute{
		{
			Key: "style",
			Val: "background-color:#f6f8fa;border:1px solid #ddd;border-radius:6px;padding:16px;font-family:\"Courier New\",monospace;font-size:0.9em;color:#24292e;",
		},
	}
	if lang != "" {
		attrs = append(attrs, xhtml.Attribute{Key: "data-code-lang", Val: lang})
	}

	wrapper := &xhtml.Node{
		Type: xhtml.ElementNode,
		Data: "div",
		Attr: attrs,
	}

	lines := strings.Split(raw, "\n")
	if len(lines) == 0 {
		lines = []string{""}
	}
	for _, line := range lines {
		lineNode := &xhtml.Node{
			Type: xhtml.ElementNode,
			Data: "div",
		}
		lineNode.AppendChild(&xhtml.Node{
			Type: xhtml.TextNode,
			Data: normalizeCodeLineForHTML(line),
		})
		wrapper.AppendChild(lineNode)
	}

	return wrapper
}

func normalizeCodeLineForHTML(line string) string {
	line = strings.ReplaceAll(line, "\t", "    ")
	return strings.ReplaceAll(line, " ", "\u00a0")
}

func styleNaverTree(root *xhtml.Node, opts *ConvertOptions) {
	var walk func(*xhtml.Node)
	walk = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode {
			styleNode(node, opts)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
}

func styleNode(node *xhtml.Node, opts *ConvertOptions) {
	switch node.Data {
	case "h1":
		appendStyle(node, "font-size:2em;font-weight:bold;")
	case "h2":
		appendStyle(node, "font-size:1.5em;font-weight:bold;")
	case "h3":
		appendStyle(node, "font-size:1.17em;font-weight:bold;")
	case "h4":
		appendStyle(node, "font-size:1em;font-weight:bold;")
	case "h5":
		appendStyle(node, "font-size:0.83em;font-weight:bold;")
	case "h6":
		appendStyle(node, "font-size:0.67em;font-weight:bold;")
	case "a":
		appendStyle(node, "color:#dc3545;text-decoration:underline;")
		setAttrWithTransform(node, "href", URLKindLink, opts)
	case "img":
		appendStyle(node, "max-width:100%;height:auto;")
		setAttrWithTransform(node, "src", URLKindImage, opts)
	case "pre":
		appendStyle(node, "background-color:#f6f8fa;border:1px solid #ddd;border-radius:6px;padding:16px;white-space:pre;overflow-x:auto;")
	case "code":
		if node.Parent != nil && node.Parent.Data == "pre" {
			appendStyle(node, "display:block;font-family:\"Courier New\",monospace;font-size:0.9em;color:#24292e;white-space:inherit;")
			return
		}
		appendStyle(node, "background-color:#f4f4f4;padding:2px 6px;border-radius:3px;font-family:\"Courier New\",monospace;font-size:inherit;line-height:inherit;")
	case "blockquote":
		appendStyle(node, "border-left:4px solid #dc3545;padding:1em 1.5em;background-color:#f6f8fa;border-radius:4px;")
	case "hr":
		appendStyle(node, "border:0;border-top:1px solid #ddd;")
	case "table":
		appendStyle(node, "border-collapse:collapse;width:100%;border:1px solid #ddd;")
	case "th":
		appendStyle(node, "border:1px solid #ddd;padding:8px 12px;font-weight:bold;text-align:left;")
	case "td":
		appendStyle(node, "border:1px solid #ddd;padding:8px 12px;")
	}
}

func appendStyle(node *xhtml.Node, style string) {
	for i, attr := range node.Attr {
		if attr.Key != "style" {
			continue
		}
		current := strings.TrimSpace(attr.Val)
		if current != "" && !strings.HasSuffix(current, ";") {
			current += ";"
		}
		node.Attr[i].Val = current + style
		return
	}
	node.Attr = append(node.Attr, xhtml.Attribute{Key: "style", Val: style})
}

func setAttrWithTransform(node *xhtml.Node, key string, kind URLKind, opts *ConvertOptions) {
	if opts == nil || opts.TransformURL == nil {
		return
	}

	for i, attr := range node.Attr {
		if attr.Key != key {
			continue
		}
		node.Attr[i].Val = opts.TransformURL(URLContext{
			Kind: kind,
			Raw:  attr.Val,
		})
		return
	}
}

func writeBlockMarkdown(b *strings.Builder, node *xhtml.Node) {
	if node == nil {
		return
	}

	if node.Type == xhtml.TextNode {
		text := strings.TrimSpace(node.Data)
		if text != "" {
			b.WriteString(escapeMarkdownText(text))
			b.WriteString("\n\n")
		}
		return
	}

	if node.Type != xhtml.ElementNode {
		return
	}

	switch node.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level := headingLevel(node.Data)
		title := strings.TrimSpace(renderInlineChildren(node))
		if title == "" {
			return
		}
		b.WriteString(strings.Repeat("#", level))
		b.WriteString(" ")
		b.WriteString(title)
		b.WriteString("\n\n")
	case "p":
		line := strings.TrimSpace(renderInlineChildren(node))
		if line == "" {
			b.WriteString("\n")
			return
		}
		b.WriteString(line)
		b.WriteString("\n\n")
	case "pre":
		writeCodeFence(b, node)
	case "blockquote":
		content := strings.TrimSpace(renderBlockquote(node))
		if content == "" {
			return
		}
		b.WriteString(content)
		b.WriteString("\n\n")
	case "ul":
		b.WriteString(renderList(node, 0, false))
		b.WriteString("\n")
	case "ol":
		b.WriteString(renderList(node, 0, true))
		b.WriteString("\n")
	case "table":
		if raw, lang, ok := tryRenderNaverCodeTable(node); ok {
			writeCodeFenceContent(b, lang, raw)
			return
		}
		tableMD := renderTable(node)
		if tableMD == "" {
			return
		}
		b.WriteString(tableMD)
		b.WriteString("\n\n")
	case "hr":
		b.WriteString("---\n\n")
	case "img":
		alt := attrValue(node, "alt")
		src := attrValue(node, "src")
		if src == "" {
			return
		}
		b.WriteString("![")
		b.WriteString(escapeMarkdownText(alt))
		b.WriteString("](")
		b.WriteString(src)
		b.WriteString(")\n\n")
	case "div", "section", "article":
		if isFootnoteContainer(node) {
			footnotes := renderFootnoteDefinitions(node)
			if footnotes != "" {
				b.WriteString(footnotes)
				b.WriteString("\n\n")
			}
			return
		}
		if raw, lang, ok := tryExtractStyledCodeBlock(node); ok {
			writeCodeFenceContent(b, lang, raw)
			return
		}
		before := b.Len()
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			writeBlockMarkdown(b, child)
		}
		if before != b.Len() {
			return
		}
		fallback := strings.TrimSpace(renderInlineChildren(node))
		if fallback != "" {
			b.WriteString(fallback)
			b.WriteString("\n\n")
		}
	default:
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			writeBlockMarkdown(b, child)
		}
	}
}

func headingLevel(tag string) int {
	switch tag {
	case "h1":
		return 1
	case "h2":
		return 2
	case "h3":
		return 3
	case "h4":
		return 4
	case "h5":
		return 5
	default:
		return 6
	}
}

func writeCodeFence(b *strings.Builder, pre *xhtml.Node) {
	codeNode := findFirstElement(pre, "code")
	raw := strings.TrimRight(extractCodeText(pre), "\n")
	lang := ""

	if codeNode != nil {
		class := attrValue(codeNode, "class")
		if strings.HasPrefix(class, "language-") {
			lang = strings.TrimPrefix(class, "language-")
		}
		raw = strings.TrimRight(extractCodeText(codeNode), "\n")
	}

	writeCodeFenceContent(b, lang, raw)
}

func writeCodeFenceContent(b *strings.Builder, lang, raw string) {
	b.WriteString("```")
	b.WriteString(lang)
	b.WriteString("\n")
	b.WriteString(raw)
	b.WriteString("\n```\n\n")
}

func renderBlockquote(node *xhtml.Node) string {
	var lines []string
	var section strings.Builder

	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode && child.Data == "p" {
			line := strings.TrimSpace(renderInlineChildren(child))
			if line != "" {
				lines = append(lines, line)
			}
			continue
		}

		if child.Type == xhtml.TextNode {
			line := strings.TrimSpace(escapeMarkdownText(child.Data))
			if line != "" {
				lines = append(lines, line)
			}
			continue
		}

		section.Reset()
		writeBlockMarkdown(&section, child)
		content := strings.TrimSpace(section.String())
		if content != "" {
			lines = append(lines, strings.Split(content, "\n")...)
		}
	}

	if len(lines) == 0 {
		return ""
	}

	for i, line := range lines {
		lines[i] = "> " + strings.TrimSpace(line)
	}
	return strings.Join(lines, "\n")
}

func renderList(list *xhtml.Node, depth int, ordered bool) string {
	var b strings.Builder
	index := 1
	prefix := strings.Repeat("  ", depth)

	for li := list.FirstChild; li != nil; li = li.NextSibling {
		if li.Type != xhtml.ElementNode || li.Data != "li" {
			continue
		}

		itemText, nested := renderListItem(li, depth, ordered)
		if ordered {
			b.WriteString(fmt.Sprintf("%s%d. %s\n", prefix, index, itemText))
			index++
		} else {
			b.WriteString(fmt.Sprintf("%s- %s\n", prefix, itemText))
		}
		if nested != "" {
			b.WriteString(nested)
		}
	}

	return b.String()
}

func renderListItem(li *xhtml.Node, depth int, _ bool) (string, string) {
	var inlineParts []string
	var nested strings.Builder

	for child := li.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode && (child.Data == "ul" || child.Data == "ol") {
			nested.WriteString(renderList(child, depth+1, child.Data == "ol"))
			continue
		}

		if child.Type == xhtml.ElementNode && child.Data == "p" {
			text := strings.TrimSpace(renderInlineChildren(child))
			if text != "" {
				inlineParts = append(inlineParts, text)
			}
			continue
		}

		text := strings.TrimSpace(renderInlineNode(child))
		if text != "" {
			inlineParts = append(inlineParts, text)
		}
	}

	itemText := strings.TrimSpace(strings.Join(inlineParts, " "))
	if itemText == "" {
		itemText = "-"
	}

	return itemText, nested.String()
}

func renderTable(table *xhtml.Node) string {
	rows := collectRows(table)
	if len(rows) == 0 {
		return ""
	}

	header := rows[0]
	body := rows[1:]
	if len(header) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("| ")
	b.WriteString(strings.Join(header, " | "))
	b.WriteString(" |\n| ")
	b.WriteString(strings.Join(repeat("---", len(header)), " | "))
	b.WriteString(" |\n")

	for _, row := range body {
		padded := normalizeRow(row, len(header))
		b.WriteString("| ")
		b.WriteString(strings.Join(padded, " | "))
		b.WriteString(" |\n")
	}

	return strings.TrimRight(b.String(), "\n")
}

func collectRows(table *xhtml.Node) [][]string {
	var rows [][]string
	var walk func(*xhtml.Node)

	walk = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode && node.Data == "tr" {
			var row []string
			for cell := node.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type != xhtml.ElementNode {
					continue
				}
				if cell.Data != "th" && cell.Data != "td" {
					continue
				}
				text := strings.TrimSpace(renderInlineChildren(cell))
				text = strings.ReplaceAll(text, "|", `\|`)
				row = append(row, text)
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}

	walk(table)
	return rows
}

func tryRenderNaverCodeTable(table *xhtml.Node) (raw string, lang string, ok bool) {
	if table == nil || table.Type != xhtml.ElementNode || table.Data != "table" {
		return "", "", false
	}
	class := strings.ToLower(attrValue(table, "class"))
	if !strings.Contains(class, "se-table-content") {
		return "", "", false
	}

	rows, cols := tableDimensions(table)
	if rows != 1 || cols != 1 {
		return "", "", false
	}

	lines := collectParagraphLines(table)
	if len(lines) < 3 {
		return "", "", false
	}

	joined := strings.Join(lines, "\n")
	if !looksLikeCode(joined) {
		return "", "", false
	}

	return joined, "", true
}

func tableDimensions(table *xhtml.Node) (rows int, cols int) {
	for tbody := table.FirstChild; tbody != nil; tbody = tbody.NextSibling {
		if tbody.Type != xhtml.ElementNode && tbody.Type != xhtml.DocumentNode {
			continue
		}
		for tr := tbody.FirstChild; tr != nil; tr = tr.NextSibling {
			if tr.Type != xhtml.ElementNode || tr.Data != "tr" {
				continue
			}
			rows++
			rowCols := 0
			for cell := tr.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type == xhtml.ElementNode && (cell.Data == "td" || cell.Data == "th") {
					rowCols++
				}
			}
			if rowCols > cols {
				cols = rowCols
			}
		}
	}
	return rows, cols
}

func collectParagraphLines(node *xhtml.Node) []string {
	var lines []string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "p" {
			line := strings.TrimRight(html.UnescapeString(innerText(n)), "\r\n")
			if line == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, line)
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return lines
}

func looksLikeCode(s string) bool {
	re := regexp.MustCompile(`[{}();=#]|\b(return|if|for|while|func|int|char)\b`)
	return re.MatchString(s)
}

func normalizeRow(row []string, size int) []string {
	if len(row) == size {
		return row
	}
	if len(row) > size {
		return row[:size]
	}

	out := make([]string, 0, size)
	out = append(out, row...)
	for len(out) < size {
		out = append(out, "")
	}
	return out
}

func repeat(text string, count int) []string {
	if count <= 0 {
		return nil
	}
	out := make([]string, count)
	for i := range out {
		out[i] = text
	}
	return out
}

func extractCodeText(node *xhtml.Node) string {
	if node == nil {
		return ""
	}
	if node.Type == xhtml.TextNode {
		return strings.ReplaceAll(node.Data, "\u00a0", " ")
	}
	if node.Type != xhtml.ElementNode {
		var b strings.Builder
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			b.WriteString(extractCodeText(child))
		}
		return b.String()
	}
	if node.Data == "br" {
		return "\n"
	}

	var b strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		b.WriteString(extractCodeText(child))
	}

	text := b.String()
	if isCodeLineContainerTag(node.Data) && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}

	return text
}

func isCodeLineContainerTag(tag string) bool {
	switch tag {
	case "div", "p", "li", "tr":
		return true
	default:
		return false
	}
}

func tryExtractStyledCodeBlock(node *xhtml.Node) (raw string, lang string, ok bool) {
	if node == nil || node.Type != xhtml.ElementNode {
		return "", "", false
	}
	style := strings.ToLower(attrValue(node, "style"))
	if !strings.Contains(style, "monospace") && !strings.Contains(style, "courier") {
		return "", "", false
	}
	if !strings.Contains(style, "padding") && !strings.Contains(style, "border") {
		return "", "", false
	}

	raw = strings.TrimSpace(strings.TrimRight(extractCodeText(node), "\n"))
	if raw == "" {
		return "", "", false
	}
	lang = findCodeLanguage(node)
	return raw, lang, true
}

func findCodeLanguage(node *xhtml.Node) string {
	if node == nil {
		return ""
	}
	if lang := strings.TrimSpace(attrValue(node, "data-code-lang")); lang != "" {
		return lang
	}

	var lang string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if lang != "" || n == nil {
			return
		}
		if n.Type == xhtml.ElementNode {
			class := attrValue(n, "class")
			for _, token := range strings.Fields(class) {
				if strings.HasPrefix(token, "language-") {
					lang = strings.TrimPrefix(token, "language-")
					return
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return lang
}

func isFootnoteContainer(node *xhtml.Node) bool {
	if node == nil || node.Type != xhtml.ElementNode {
		return false
	}
	class := strings.ToLower(attrValue(node, "class"))
	if strings.Contains(class, "footnotes") || strings.Contains(class, "footnote") {
		return true
	}
	id := strings.ToLower(attrValue(node, "id"))
	return strings.Contains(id, "footnote")
}

func renderFootnoteDefinitions(container *xhtml.Node) string {
	var defs []string
	var walk func(*xhtml.Node)

	walk = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode && node.Data == "li" {
			label := parseFootnoteLabel(attrValue(node, "id"))
			if label != "" {
				body := strings.TrimSpace(renderInlineChildren(node))
				if body != "" {
					defs = append(defs, fmt.Sprintf("[^%s]: %s", label, body))
				}
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}

	walk(container)
	if len(defs) == 0 {
		return ""
	}
	return strings.Join(defs, "\n")
}

func renderInlineChildren(node *xhtml.Node) string {
	var b strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		b.WriteString(renderInlineNode(child))
	}
	return cleanupInlineWhitespace(b.String())
}

func renderInlineNode(node *xhtml.Node) string {
	if node == nil {
		return ""
	}

	if node.Type == xhtml.TextNode {
		return escapeMarkdownText(node.Data)
	}

	if node.Type != xhtml.ElementNode {
		return ""
	}

	switch node.Data {
	case "br":
		return "  \n"
	case "strong", "b":
		return "**" + strings.TrimSpace(renderInlineChildren(node)) + "**"
	case "em", "i":
		return "*" + strings.TrimSpace(renderInlineChildren(node)) + "*"
	case "del", "s", "strike":
		return "~~" + strings.TrimSpace(renderInlineChildren(node)) + "~~"
	case "code":
		raw := strings.TrimSpace(innerText(node))
		if raw == "" {
			return ""
		}
		return "`" + strings.ReplaceAll(raw, "`", "\\`") + "`"
	case "sup":
		if label := extractFootnoteRefLabel(node); label != "" {
			return "[^" + label + "]"
		}
		return renderInlineChildren(node)
	case "a":
		if isFootnoteBacklink(node) {
			return ""
		}
		label := strings.TrimSpace(renderInlineChildren(node))
		href := strings.TrimSpace(attrValue(node, "href"))
		if href == "" {
			return label
		}
		if label == "" {
			label = href
		}
		return "[" + label + "](" + href + ")"
	case "img":
		alt := escapeMarkdownText(attrValue(node, "alt"))
		src := attrValue(node, "src")
		if src == "" {
			return ""
		}
		return "![" + alt + "](" + src + ")"
	default:
		return renderInlineChildren(node)
	}
}

func isFootnoteBacklink(node *xhtml.Node) bool {
	if node == nil || node.Type != xhtml.ElementNode || node.Data != "a" {
		return false
	}
	href := strings.ToLower(strings.TrimSpace(attrValue(node, "href")))
	return strings.HasPrefix(href, "#fnref:")
}

func extractFootnoteRefLabel(node *xhtml.Node) string {
	if node == nil || node.Type != xhtml.ElementNode || node.Data != "sup" {
		return ""
	}

	if label := parseFootnoteLabel(attrValue(node, "id")); label != "" {
		return label
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != xhtml.ElementNode || child.Data != "a" {
			continue
		}
		if label := parseFootnoteLabel(attrValue(child, "href")); label != "" {
			return label
		}
	}
	text := strings.TrimSpace(innerText(node))
	if text == "" {
		return ""
	}
	return text
}

func parseFootnoteLabel(raw string) string {
	cleaned := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if cleaned == "" {
		return ""
	}

	low := strings.ToLower(cleaned)
	for _, prefix := range []string{"fnref:", "fn:", "fnref-", "fn-"} {
		if strings.HasPrefix(low, prefix) {
			return cleaned[len(prefix):]
		}
	}
	if idx := strings.Index(low, "fnref:"); idx >= 0 {
		return cleaned[idx+len("fnref:"):]
	}
	if idx := strings.Index(low, "fn:"); idx >= 0 {
		return cleaned[idx+len("fn:"):]
	}
	if idx := strings.Index(low, "fnref-"); idx >= 0 {
		return cleaned[idx+len("fnref-"):]
	}
	if idx := strings.Index(low, "fn-"); idx >= 0 {
		return cleaned[idx+len("fn-"):]
	}
	return ""
}

func cleanupInlineWhitespace(input string) string {
	re := regexp.MustCompile(`[ \t]+`)
	compacted := re.ReplaceAllString(input, " ")
	return strings.TrimSpace(compacted)
}

func cleanupMarkdown(input string) string {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	normalized = regexp.MustCompile(`\n{3,}`).ReplaceAllString(normalized, "\n\n")
	return strings.TrimSpace(normalized)
}

func escapeMarkdownText(text string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`*`, `\*`,
		`_`, `\_`,
		"`", "\\`",
		`[`, `\[`,
		`]`, `\]`,
	)
	return replacer.Replace(html.UnescapeString(text))
}

func attrValue(node *xhtml.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}


func findFirstElement(node *xhtml.Node, tag string) *xhtml.Node {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == xhtml.ElementNode && child.Data == tag {
			return child
		}
	}
	return nil
}

func innerText(node *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return b.String()
}

func MarkdownToNaverReader(r io.Reader, opts *ConvertOptions) (MarkdownToNaverResult, error) {
	input, err := io.ReadAll(r)
	if err != nil {
		return MarkdownToNaverResult{}, err
	}
	return MarkdownToNaver(string(input), opts)
}

func NaverToMarkdownReader(r io.Reader) (string, error) {
	input, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return NaverToMarkdown(string(input))
}
