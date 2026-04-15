//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func copyHTMLToClipboard(content string) error {
	fragment := strings.TrimSpace(content)
	if fragment == "" {
		return fmt.Errorf("input html is empty")
	}
	if extracted := clipByMarkers(fragment, "<!--StartFragment-->", "<!--EndFragment-->"); extracted != "" {
		fragment = extracted
	}
	if extracted := clipByMarkers(fragment, "<!--StartFragment -->", "<!--EndFragment -->"); extracted != "" {
		fragment = extracted
	}

	cfHTML := buildCFHTML(fragment)
	plain := htmlFragmentToPlainText(fragment)
	if plain == "" {
		plain = strings.TrimSpace(fragment)
	}

	if err := writeClipboardData(cfHTML, plain); err != nil {
		return fmt.Errorf("failed to copy html to clipboard: %w", err)
	}
	return nil
}

func readHTMLFromClipboard() (string, error) {
	htmlFormat, err := clipboardFormatID("HTML Format")
	if err != nil {
		return "", err
	}

	if err := openClipboardWithRetry(); err != nil {
		return "", err
	}
	defer closeClipboardProc.Call()

	if raw, err := readClipboardBytes(htmlFormat); err == nil && len(raw) > 0 {
		return normalizeClipboardHTML(string(raw)), nil
	}

	if text, err := readClipboardUnicodeText(); err == nil {
		normalized := normalizeClipboardHTML(text)
		if strings.Contains(normalized, "<") && strings.Contains(normalized, ">") {
			return normalized, nil
		}
	}

	return "", fmt.Errorf("clipboard does not contain HTML")
}

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

var (
	user32                     = syscall.NewLazyDLL("user32.dll")
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	openClipboardProc          = user32.NewProc("OpenClipboard")
	closeClipboardProc         = user32.NewProc("CloseClipboard")
	emptyClipboardProc         = user32.NewProc("EmptyClipboard")
	setClipboardDataProc       = user32.NewProc("SetClipboardData")
	getClipboardDataProc       = user32.NewProc("GetClipboardData")
	registerClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")
	isClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	globalAllocProc            = kernel32.NewProc("GlobalAlloc")
	globalLockProc             = kernel32.NewProc("GlobalLock")
	globalSizeProc             = kernel32.NewProc("GlobalSize")
	globalUnlockProc           = kernel32.NewProc("GlobalUnlock")
	globalFreeProc             = kernel32.NewProc("GlobalFree")
)

func buildCFHTML(fragment string) []byte {
	const (
		lineSep       = "\r\n"
		contextPrefix = "<!DOCTYPE html><html><head><meta charset='utf-8'></head><body><!--StartFragment-->"
		contextSuffix = "<!--EndFragment--></body></html>"
	)

	contextHTML := contextPrefix + fragment + contextSuffix
	headerTemplate := "Version:0.9" + lineSep +
		"StartHTML:%010d" + lineSep +
		"EndHTML:%010d" + lineSep +
		"StartFragment:%010d" + lineSep +
		"EndFragment:%010d" + lineSep

	headerDummy := fmt.Sprintf(headerTemplate, 0, 0, 0, 0)
	startHTML := len([]byte(headerDummy))
	startFragment := startHTML + len([]byte(contextPrefix))
	endFragment := startFragment + len([]byte(fragment))
	endHTML := startHTML + len([]byte(contextHTML))
	header := fmt.Sprintf(headerTemplate, startHTML, endHTML, startFragment, endFragment)

	return []byte(header + contextHTML)
}

func htmlFragmentToPlainText(fragment string) string {
	replacer := strings.NewReplacer(
		"<br>", "\n",
		"<br/>", "\n",
		"<br />", "\n",
		"</p>", "\n\n",
		"</div>", "\n",
	)
	plain := replacer.Replace(fragment)
	plain = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(plain, "")
	plain = html.UnescapeString(plain)
	plain = strings.ReplaceAll(plain, "\u00a0", " ")
	plain = strings.ReplaceAll(plain, "\r\n", "\n")
	plain = regexp.MustCompile(`\n{3,}`).ReplaceAllString(plain, "\n\n")
	return strings.TrimSpace(plain)
}

func writeClipboardData(cfHTML []byte, plain string) error {
	htmlFormat, err := clipboardFormatID("HTML Format")
	if err != nil {
		return err
	}

	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer closeClipboardProc.Call()

	if r1, _, callErr := emptyClipboardProc.Call(); r1 == 0 {
		return syscallError("EmptyClipboard", callErr)
	}

	htmlHandle, err := globalAllocBytes(append(cfHTML, 0))
	if err != nil {
		return err
	}
	if r1, _, callErr := setClipboardDataProc.Call(uintptr(htmlFormat), htmlHandle); r1 == 0 {
		globalFreeProc.Call(htmlHandle)
		return syscallError("SetClipboardData(HTML Format)", callErr)
	}

	textHandle, err := globalAllocUTF16(plain)
	if err != nil {
		return err
	}
	if r1, _, callErr := setClipboardDataProc.Call(cfUnicodeText, textHandle); r1 == 0 {
		globalFreeProc.Call(textHandle)
		return syscallError("SetClipboardData(CF_UNICODETEXT)", callErr)
	}

	return nil
}

func clipboardFormatID(name string) (uint32, error) {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r1, _, callErr := registerClipboardFormatW.Call(uintptr(unsafe.Pointer(ptr)))
	if r1 == 0 {
		return 0, syscallError("RegisterClipboardFormatW", callErr)
	}
	return uint32(r1), nil
}

func openClipboardWithRetry() error {
	var lastErr error
	for i := 0; i < 10; i++ {
		if r1, _, callErr := openClipboardProc.Call(0); r1 != 0 {
			return nil
		} else {
			lastErr = syscallError("OpenClipboard", callErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return lastErr
}

func globalAllocUTF16(text string) (uintptr, error) {
	utf16Data, err := syscall.UTF16FromString(text)
	if err != nil {
		return 0, err
	}
	buf := make([]byte, len(utf16Data)*2)
	for i, r := range utf16Data {
		binary.LittleEndian.PutUint16(buf[i*2:], r)
	}
	return globalAllocBytes(buf)
}

func globalAllocBytes(data []byte) (uintptr, error) {
	if len(data) == 0 {
		data = []byte{0}
	}
	handle, _, callErr := globalAllocProc.Call(gmemMoveable, uintptr(len(data)))
	if handle == 0 {
		return 0, syscallError("GlobalAlloc", callErr)
	}

	ptr, _, callErr := globalLockProc.Call(handle)
	if ptr == 0 {
		globalFreeProc.Call(handle)
		return 0, syscallError("GlobalLock", callErr)
	}

	//nolint:unsafeptr // GlobalLock returns a stable Win32 memory pointer for this handle.
	dst := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data))
	copy(dst, data)
	globalUnlockProc.Call(handle)

	return handle, nil
}

func readClipboardBytes(format uint32) ([]byte, error) {
	if r1, _, _ := isClipboardFormatAvailable.Call(uintptr(format)); r1 == 0 {
		return nil, fmt.Errorf("clipboard format %d is unavailable", format)
	}

	handle, _, callErr := getClipboardDataProc.Call(uintptr(format))
	if handle == 0 {
		return nil, syscallError("GetClipboardData", callErr)
	}

	size, _, callErr := globalSizeProc.Call(handle)
	if size == 0 {
		return nil, syscallError("GlobalSize", callErr)
	}

	ptr, _, callErr := globalLockProc.Call(handle)
	if ptr == 0 {
		return nil, syscallError("GlobalLock", callErr)
	}
	defer globalUnlockProc.Call(handle)

	raw := make([]byte, int(size))
	//nolint:unsafeptr // GlobalLock returns a stable Win32 memory pointer for this handle.
	copy(raw, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(size)))
	return bytes.TrimRight(raw, "\x00"), nil
}

func readClipboardUnicodeText() (string, error) {
	raw, err := readClipboardBytes(cfUnicodeText)
	if err != nil {
		return "", err
	}
	if len(raw)%2 != 0 {
		raw = raw[:len(raw)-1]
	}

	utf16Data := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		v := binary.LittleEndian.Uint16(raw[i:])
		if v == 0 {
			break
		}
		utf16Data = append(utf16Data, v)
	}

	return syscall.UTF16ToString(utf16Data), nil
}

func syscallError(name string, err error) error {
	if err != nil && err != syscall.Errno(0) {
		return fmt.Errorf("%s: %w", name, err)
	}
	return fmt.Errorf("%s failed", name)
}

var (
	startHTMLRe     = regexp.MustCompile(`(?mi)^StartHTML:(\d+)\s*$`)
	endHTMLRe       = regexp.MustCompile(`(?mi)^EndHTML:(\d+)\s*$`)
	startFragmentRe = regexp.MustCompile(`(?mi)^StartFragment:(\d+)\s*$`)
	endFragmentRe   = regexp.MustCompile(`(?mi)^EndFragment:(\d+)\s*$`)
)

func normalizeClipboardHTML(raw string) string {
	trimmed := strings.TrimPrefix(raw, "\ufeff")
	trimmed = strings.TrimPrefix(trimmed, "癤?")

	if fragment := clipByMarkers(trimmed, "<!--StartFragment-->", "<!--EndFragment-->"); fragment != "" {
		return fragment
	}
	if fragment := clipByMarkers(trimmed, "<!--StartFragment -->", "<!--EndFragment -->"); fragment != "" {
		return fragment
	}
	if !strings.HasPrefix(strings.TrimSpace(trimmed), "Version:") {
		return trimmed
	}

	buf := []byte(trimmed)
	if fragment := clipByMarkers(trimmed, "<!--StartFragment-->", "<!--EndFragment-->"); fragment != "" {
		return fragment
	}
	if fragment := clipByMarkers(trimmed, "<!--StartFragment -->", "<!--EndFragment -->"); fragment != "" {
		return fragment
	}
	if fragment := clipByOffsets(buf, startFragmentRe, endFragmentRe); fragment != "" {
		return fragment
	}
	if html := clipByOffsets(buf, startHTMLRe, endHTMLRe); html != "" {
		return html
	}

	return trimmed
}

func clipByOffsets(buf []byte, startRe, endRe *regexp.Regexp) string {
	startMatch := startRe.FindSubmatch(buf)
	endMatch := endRe.FindSubmatch(buf)
	if len(startMatch) < 2 || len(endMatch) < 2 {
		return ""
	}

	start, err := strconv.Atoi(string(startMatch[1]))
	if err != nil {
		return ""
	}
	end, err := strconv.Atoi(string(endMatch[1]))
	if err != nil {
		return ""
	}

	if start < 0 || end < 0 || end <= start || end > len(buf) {
		return ""
	}

	return strings.TrimSpace(string(buf[start:end]))
}

func clipByMarkers(raw, startMarker, endMarker string) string {
	start := strings.Index(raw, startMarker)
	if start == -1 {
		return ""
	}
	start += len(startMarker)
	end := strings.Index(raw[start:], endMarker)
	if end == -1 {
		return ""
	}
	end += start
	if end <= start {
		return ""
	}
	return strings.TrimSpace(raw[start:end])
}
