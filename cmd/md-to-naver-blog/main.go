package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/coding-pelican/md-to-naver-blog/pkg/blogcodec"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "convert":
		cfg, err := parseConvertArgs(os.Args[2:])
		if err != nil {
			exitErr(err)
		}

		input, err := readInput(cfg.inputPath)
		if err != nil {
			exitErr(err)
		}

		switch cfg.target {
		case "naver":
			result, err := blogcodec.MarkdownToNaver(string(input), nil)
			if err != nil {
				exitErr(err)
			}
			if err := writeOutput(cfg.outputPath, []byte(result.HTML)); err != nil {
				exitErr(err)
			}
		case "md":
			output, err := blogcodec.NaverToMarkdown(string(input))
			if err != nil {
				exitErr(err)
			}
			if err := writeOutput(cfg.outputPath, []byte(output)); err != nil {
				exitErr(err)
			}
		}
	case "copy-html":
		cfg, err := parseCopyHTMLArgs(os.Args[2:])
		if err != nil {
			exitErr(err)
		}

		input, err := readInput(cfg.inputPath)
		if err != nil {
			exitErr(err)
		}

		if err := copyHTMLToClipboard(string(input)); err != nil {
			exitErr(err)
		}
	case "copy-md":
		cfg, err := parseCopyMDArgs(os.Args[2:])
		if err != nil {
			exitErr(err)
		}

		input, err := readInput(cfg.inputPath)
		if err != nil {
			exitErr(err)
		}

		result, err := blogcodec.MarkdownToNaver(string(input), nil)
		if err != nil {
			exitErr(err)
		}
		if err := copyHTMLToClipboard(result.HTML); err != nil {
			exitErr(err)
		}
	case "paste-md":
		cfg, err := parsePasteMDArgs(os.Args[2:])
		if err != nil {
			exitErr(err)
		}

		clipboardHTML, err := readHTMLFromClipboard()
		if err != nil {
			exitErr(err)
		}

		output, err := blogcodec.NaverToMarkdown(clipboardHTML)
		if err != nil {
			exitErr(err)
		}

		if err := writeOutput(cfg.outputPath, []byte(output)); err != nil {
			exitErr(err)
		}
	case "paste-html":
		cfg, err := parsePasteHTMLArgs(os.Args[2:])
		if err != nil {
			exitErr(err)
		}

		clipboardHTML, err := readHTMLFromClipboard()
		if err != nil {
			exitErr(err)
		}

		if err := writeOutput(cfg.outputPath, []byte(clipboardHTML)); err != nil {
			exitErr(err)
		}
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog convert -i <input|-> -o <output|-> --to <naver|md>")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog copy-html -i <input.html|->")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog copy-md -i <input.md|->")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog paste-html -o <output.html|->")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog paste-md -o <output.md|->")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "Examples:")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog convert -i ./post.md -o ./post.html --to naver")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog convert -i ./post.html -o ./post.md --to md")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog copy-html -i ./post.html")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog copy-md -i ./post.md")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog paste-html -o ./post.html")
	fmt.Fprintln(os.Stderr, "  md-to-naver-blog paste-md -o ./post.md")
}

func readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func writeOutput(path string, data []byte) error {
	if path == "" || path == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func exitErr(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

type convertConfig struct {
	inputPath  string
	outputPath string
	target     string
}

type copyHTMLConfig struct {
	inputPath string
}

type copyMDConfig struct {
	inputPath string
}

type pasteMDConfig struct {
	outputPath string
}

type pasteHTMLConfig struct {
	outputPath string
}

func parseConvertArgs(args []string) (convertConfig, error) {
	cfg := convertConfig{}

	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.inputPath, "i", "", "input path (or - for stdin)")
	fs.StringVar(&cfg.inputPath, "input", "", "input path (or - for stdin)")
	fs.StringVar(&cfg.outputPath, "o", "-", "output path (or - for stdout)")
	fs.StringVar(&cfg.outputPath, "output", "-", "output path (or - for stdout)")
	fs.StringVar(&cfg.target, "to", "", "target format: naver|md")

	if err := fs.Parse(args); err != nil {
		return convertConfig{}, fmt.Errorf("failed to parse flags: %w", err)
	}
	if fs.NArg() > 0 {
		return convertConfig{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if cfg.inputPath == "" {
		return convertConfig{}, fmt.Errorf("missing required -i/--input")
	}
	if cfg.target != "naver" && cfg.target != "md" {
		return convertConfig{}, fmt.Errorf(`invalid --to value %q (expected "naver" or "md")`, cfg.target)
	}

	return cfg, nil
}

func parseCopyHTMLArgs(args []string) (copyHTMLConfig, error) {
	base, err := parseInputOnlyArgs("copy-html", args)
	if err != nil {
		return copyHTMLConfig{}, err
	}
	return copyHTMLConfig{inputPath: base.inputPath}, nil
}

func parseCopyMDArgs(args []string) (copyMDConfig, error) {
	base, err := parseInputOnlyArgs("copy-md", args)
	if err != nil {
		return copyMDConfig{}, err
	}
	return copyMDConfig{inputPath: base.inputPath}, nil
}

func parseInputOnlyArgs(command string, args []string) (copyHTMLConfig, error) {
	cfg := copyHTMLConfig{}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.inputPath, "i", "", "input path (or - for stdin)")
	fs.StringVar(&cfg.inputPath, "input", "", "input path (or - for stdin)")

	if err := fs.Parse(args); err != nil {
		return copyHTMLConfig{}, fmt.Errorf("failed to parse flags: %w", err)
	}
	if fs.NArg() > 0 {
		return copyHTMLConfig{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if cfg.inputPath == "" {
		return copyHTMLConfig{}, fmt.Errorf("missing required -i/--input")
	}

	return cfg, nil
}

func parsePasteMDArgs(args []string) (pasteMDConfig, error) {
	base, err := parseOutputOnlyArgs("paste-md", args)
	if err != nil {
		return pasteMDConfig{}, err
	}
	return pasteMDConfig{outputPath: base.outputPath}, nil
}

func parsePasteHTMLArgs(args []string) (pasteHTMLConfig, error) {
	base, err := parseOutputOnlyArgs("paste-html", args)
	if err != nil {
		return pasteHTMLConfig{}, err
	}
	return pasteHTMLConfig{outputPath: base.outputPath}, nil
}

func parseOutputOnlyArgs(command string, args []string) (pasteMDConfig, error) {
	cfg := pasteMDConfig{}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.outputPath, "o", "-", "output path (or - for stdout)")
	fs.StringVar(&cfg.outputPath, "output", "-", "output path (or - for stdout)")

	if err := fs.Parse(args); err != nil {
		return pasteMDConfig{}, fmt.Errorf("failed to parse flags: %w", err)
	}
	if fs.NArg() > 0 {
		return pasteMDConfig{}, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	return cfg, nil
}
