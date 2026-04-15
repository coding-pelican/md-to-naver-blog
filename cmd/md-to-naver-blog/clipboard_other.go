//go:build !windows

package main

import "fmt"

func copyHTMLToClipboard(_ string) error {
	return fmt.Errorf("copy-html is currently supported only on Windows")
}

func readHTMLFromClipboard() (string, error) {
	return "", fmt.Errorf("paste-md is currently supported only on Windows")
}
