//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestNormalizeClipboardHTML_ExtractsFragmentMarkers(t *testing.T) {
	raw := "Version:0.9\r\nStartHTML:0000000000\r\nEndHTML:0000009999\r\nStartFragment:0000000000\r\nEndFragment:0000009999\r\n<html><body><!--StartFragment--><p>hello</p><!--EndFragment--></body></html>"
	got := normalizeClipboardHTML(raw)
	if got != "<p>hello</p>" {
		t.Fatalf("unexpected fragment: %q", got)
	}
}

func TestNormalizeClipboardHTML_StripsGarbledPrefix(t *testing.T) {
	raw := "癤?<span>hello</span>"
	got := normalizeClipboardHTML(raw)
	if got != "<span>hello</span>" {
		t.Fatalf("unexpected normalized text: %q", got)
	}
}

func TestNormalizeClipboardHTML_HandlesSpacedFragmentMarkers(t *testing.T) {
	raw := "Version:0.9\r\nStartHTML:0000000000\r\nEndHTML:0000009999\r\nStartFragment:0000000000\r\nEndFragment:0000009999\r\n<html><body><!--StartFragment --><p>hello</p><!--EndFragment --></body></html>"
	got := normalizeClipboardHTML(raw)
	if !strings.Contains(got, "<p>hello</p>") {
		t.Fatalf("unexpected fragment: %q", got)
	}
}

func TestBuildCFHTML_KeepsUTF8Fragment(t *testing.T) {
	payload := string(buildCFHTML("<p>김경태 한글</p>"))
	if !strings.Contains(payload, "StartFragment:") {
		t.Fatalf("missing CF_HTML header: %q", payload)
	}
	if !strings.Contains(payload, "<p>김경태 한글</p>") {
		t.Fatalf("missing utf-8 fragment: %q", payload)
	}
}

func TestHTMLFragmentToPlainText_DropsMarkup(t *testing.T) {
	got := htmlFragmentToPlainText(`<p>제목</p><div>    code</div>`)
	if strings.Contains(got, "<p>") {
		t.Fatalf("expected markup to be stripped: %q", got)
	}
	if !strings.Contains(got, "code") {
		t.Fatalf("expected content to remain: %q", got)
	}
}
