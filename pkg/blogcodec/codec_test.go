package blogcodec

import (
	"strings"
	"testing"
)

func TestMarkdownToNaver(t *testing.T) {
	input := `---
tags: [dev, go]
---
# 제목

**볼드**와 [링크](https://example.com)

![alt](https://example.com/image.png)
`

	result, err := MarkdownToNaver(input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Title != "제목" {
		t.Fatalf("unexpected title: %q", result.Title)
	}

	assertContains(t, result.HTML, `<h1 style="font-size:2em;font-weight:bold;">제목</h1>`)
	assertContains(t, result.HTML, `<a href="https://example.com" style="color:#dc3545;text-decoration:underline;">`)
	assertContains(t, result.HTML, `<img src="https://example.com/image.png" alt="alt" style="max-width:100%;height:auto;"/>`)
	assertContains(t, result.HTML, `<p>#dev #go</p>`)
}

func TestNaverToMarkdown(t *testing.T) {
	input := `
<h1 style="font-size:2em">제목</h1>
<p><strong>볼드</strong>와 <a href="https://example.com">링크</a></p>
<ul><li>항목 1</li><li>항목 2</li></ul>
<pre><code class="language-go">fmt.Println("hello")</code></pre>
`

	output, err := NaverToMarkdown(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, output, "# 제목")
	assertContains(t, output, "**볼드**와 [링크](https://example.com)")
	assertContains(t, output, "- 항목 1")
	assertContains(t, output, "- 항목 2")
	assertContains(t, output, "```go")
	assertContains(t, output, `fmt.Println("hello")`)
}

func TestURLTransform(t *testing.T) {
	input := `# title

[x](https://site.example)
![a](https://img.example)
`

	result, err := MarkdownToNaver(input, &ConvertOptions{
		TransformURL: func(ctx URLContext) string {
			return "proxy://" + string(ctx.Kind) + "/" + ctx.Raw
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, result.HTML, `href="proxy://link/https://site.example"`)
	assertContains(t, result.HTML, `src="proxy://image/https://img.example"`)
}

func TestHeadingInlineCodeKeepsInheritedSize(t *testing.T) {
	input := "# Zero-Cost `defer` in C"
	result, err := MarkdownToNaver(input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, result.HTML, `<h1 style="font-size:2em;font-weight:bold;">`)
	assertContains(t, result.HTML, `font-size:inherit;line-height:inherit;`)
}

func TestCodeBlockLineBreaksFromHTMLArePreserved(t *testing.T) {
	input := `<pre><code class="language-c">line1<br/>line2<br/>line3</code></pre>`
	output, err := NaverToMarkdown(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, output, "```c")
	assertContains(t, output, "line1\nline2\nline3")
}

func TestMarkdownToNaverCodeBlockUsesNaverFriendlyDiv(t *testing.T) {
	input := "```c\nint main() {\n    return 0;\n}\n```"
	result, err := MarkdownToNaver(input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, result.HTML, `data-code-lang="c"`)
	assertContains(t, result.HTML, `<div>int`)
	assertContains(t, result.HTML, `return`)
	assertNotContains(t, result.HTML, "<pre")
}

func TestMarkdownToNaverCodeBlockKeepsIndentWithNBSP(t *testing.T) {
	input := "```c\nint main() {\n    return 0;\n}\n```"
	result, err := MarkdownToNaver(input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, result.HTML, "&nbsp;&nbsp;&nbsp;&nbsp;return&nbsp;0;")
}

func TestMarkdownToNaverUsesDivForBlockquote(t *testing.T) {
	input := "> **Author**: Gyeongtae Kim (김경태)"
	result, err := MarkdownToNaver(input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, result.HTML, `<blockquote style="border-left:4px solid #dc3545;padding:1em 1.5em;background-color:#f6f8fa;border-radius:4px;">`)
	assertContains(t, result.HTML, `<strong>Author</strong>`)
}

func TestFootnoteMarkdownToNaver(t *testing.T) {
	input := "본문[^1]\n\n[^1]: 각주 내용"
	result, err := MarkdownToNaver(input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, result.HTML, `<sup`)
	assertContains(t, result.HTML, `footnotes`)
}

func TestFootnoteNaverToMarkdown(t *testing.T) {
	input := `<p>본문<sup id="fnref:1"><a href="#fn:1">1</a></sup></p><section class="footnotes"><ol><li id="fn:1"><p>각주 내용 <a href="#fnref:1">↩</a></p></li></ol></section>`
	output, err := NaverToMarkdown(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, output, "본문[^1]")
	assertContains(t, output, "[^1]: 각주 내용")
}

func TestNaverEditorClipboardHtmlToMarkdown(t *testing.T) {
	input := `癤?span data-input-buffer="INPUT_BUFFER_DATA;blog.naver.com"></span><div class="se-component se-table"><div class="__se-toolbar-slot __se-cursor-unrelated">toolbar</div><table class="se-table-content"><tbody><tr><td><p><span><mark>int process() {</mark></span></p><p><span><mark>    return 0;</mark></span></p><p><span><mark>}</mark></span></p></td></tr></tbody></table><ul class="se-cell-context-menu"><li>menu</li></ul></div>`

	output, err := NaverToMarkdown(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertContains(t, output, "```")
	assertContains(t, output, "int process() {")
	assertContains(t, output, "return 0;")
	assertNotContains(t, output, "toolbar")
	assertNotContains(t, output, "menu")
	assertNotContains(t, output, "INPUT_BUFFER_DATA")
}

func assertContains(t *testing.T, content, expected string) {
	t.Helper()
	if !strings.Contains(content, expected) {
		t.Fatalf("expected content to include %q\nactual:\n%s", expected, content)
	}
}

func assertNotContains(t *testing.T, content, expected string) {
	t.Helper()
	if strings.Contains(content, expected) {
		t.Fatalf("expected content to exclude %q\nactual:\n%s", expected, content)
	}
}
