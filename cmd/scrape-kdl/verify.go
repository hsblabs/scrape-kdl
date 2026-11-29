package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/hsblabs/scrape-kdl/internal/clisupport"
	"github.com/hsblabs/scrape-kdl/internal/verifyoracle"
)

func (cli command) runVerify(ctx context.Context, args []string) int {
	if hasHelpFlag(args) {
		cli.helpVerify(cli.io.stdout)
		return exitSuccess
	}
	path := ""
	if len(args) > 0 && (args[0] == "-" || !strings.HasPrefix(args[0], "-")) {
		path = args[0]
		args = args[1:]
	}

	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var htmlFlags, nonNullFlags, nonEmptyFlags, minItemsFlags, equalsFlags, containsFlags repeatedFlag
	var assertFile, outPath string
	var disallowPartial, disallowWarnings, jsonOutput bool
	previewItems := verifyoracle.DefaultPreviewItems
	previewChars := verifyoracle.DefaultPreviewChars

	flags.Var(&htmlFlags, "html", "decoded HTML fixture file, or - for standard input (repeatable)")
	flags.StringVar(&assertFile, "assert-file", "", "read Stage 3 assertions JSON from a file, or - for standard input")
	flags.BoolVar(&disallowPartial, "disallow-partial", false, "fail if any fixture produces a partial result")
	flags.BoolVar(&disallowWarnings, "disallow-warnings", false, "fail if any fixture emits extraction warnings")
	flags.Var(&nonNullFlags, "assert-non-null", "dotted field path that must exist and be non-null (repeatable)")
	flags.Var(&nonEmptyFlags, "assert-non-empty", "dotted field path that must be non-empty (repeatable)")
	flags.Var(&minItemsFlags, "assert-min-items", "array length lower bound as path=N (repeatable)")
	flags.Var(&equalsFlags, "assert-equals", "exact JSON value match as path=JSON (repeatable)")
	flags.Var(&containsFlags, "assert-contains", "substring or subset match as path=JSON (repeatable)")
	flags.IntVar(&previewItems, "preview-items", verifyoracle.DefaultPreviewItems, "maximum array items per preview (0 for unlimited)")
	flags.IntVar(&previewChars, "preview-chars", verifyoracle.DefaultPreviewChars, "maximum string runes per preview (0 for unlimited)")
	flags.BoolVar(&jsonOutput, "json", false, "emit one JSON verification report on standard output")
	flags.StringVar(&outPath, "out", "", "write JSON verification report to a file, or - for standard output")
	flags.StringVar(&outPath, "o", "", "write JSON verification report to a file, or - for standard output")

	if err := flags.Parse(args); err != nil {
		return cli.usageFailure(hasJSONFlag(args), "verify", err)
	}
	if path == "" {
		if flags.NArg() != 1 {
			if jsonOutput {
				return cli.usageFailure(true, "verify", errors.New("exactly one KDL source is required"))
			}
			cli.conciseVerify(cli.io.stderr)
			return exitUsage
		}
		path = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return cli.usageFailure(jsonOutput, "verify", errors.New("expected exactly one KDL source"))
	}
	if len(htmlFlags) == 0 {
		return cli.usageFailure(jsonOutput, "verify", errors.New("verify requires at least one --html fixture (use 'scrape-kdl validate' for static-only checks)"))
	}
	if jsonOutput && outPath != "" && outPath != "-" {
		return cli.usageFailure(true, "verify", errors.New("--json writes one document to stdout and cannot be combined with --out FILE"))
	}
	if previewItems < 0 {
		return cli.usageFailure(jsonOutput, "verify", errors.New("--preview-items must be non-negative"))
	}
	if previewChars < 0 {
		return cli.usageFailure(jsonOutput, "verify", errors.New("--preview-chars must be non-negative"))
	}

	stdinUsers := 0
	if path == "-" {
		stdinUsers++
	}
	if assertFile == "-" {
		stdinUsers++
	}
	for _, htmlPath := range htmlFlags {
		if htmlPath == "-" {
			stdinUsers++
		}
	}
	if stdinUsers > 1 {
		return cli.usageFailure(jsonOutput, "verify", errors.New("standard input can supply only one of KDL source, one --html -, or --assert-file -"))
	}

	assertions, err := cli.loadVerifyAssertions(assertFile, disallowPartial, disallowWarnings, nonNullFlags, nonEmptyFlags, minItemsFlags, equalsFlags, containsFlags)
	if err != nil {
		var usageErr *verifyUsageError
		if errors.As(err, &usageErr) {
			return cli.usageFailure(jsonOutput, "verify", usageErr.err)
		}
		return cli.fail(jsonOutput, err)
	}

	req := verifyoracle.Request{
		SourcePath:   displayInput(path),
		Assertions:   assertions,
		PreviewItems: previewItems,
		PreviewChars: previewChars,
	}
	if path == "-" {
		data, readErr := io.ReadAll(cli.io.stdin)
		if readErr != nil {
			return cli.fail(jsonOutput, fmt.Errorf("read KDL from standard input: %w", readErr))
		}
		req.SourceData = data
		req.Loader = func(ctx context.Context, importPath string) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return os.ReadFile(importPath)
		}
	} else {
		req.SourcePath = path
	}

	fixtures := make([]verifyoracle.Fixture, 0, len(htmlFlags))
	for _, htmlPath := range htmlFlags {
		data, readErr := cli.readInput(htmlPath, "HTML")
		if readErr != nil {
			return cli.fail(jsonOutput, readErr)
		}
		fixtures = append(fixtures, verifyoracle.Fixture{
			Name: displayInput(htmlPath),
			HTML: string(data),
		})
	}
	req.Fixtures = fixtures

	report, err := verifyoracle.Run(ctx, req)
	if err != nil {
		return cli.fail(jsonOutput, err)
	}

	if len(report.Diagnostics) > 0 {
		if err := report.Diagnostics.WriteText(cli.io.stderr); err != nil {
			return exitProcessing
		}
	}
	for _, fixture := range report.Fixtures {
		if len(fixture.Warnings) > 0 {
			warnings := make([]clisupport.Warning, len(fixture.Warnings))
			for i, w := range fixture.Warnings {
				warnings[i] = clisupport.Warning{Code: w.Code, Path: w.Path, Message: w.Message}
			}
			fmt.Fprint(cli.io.stderr, clisupport.FormatWarnings(warnings))
		}
		if fixture.ExecutionError != nil {
			loc := ""
			if fixture.ExecutionError.Path != "" {
				loc = " at " + fixture.ExecutionError.Path
			}
			fmt.Fprintf(cli.io.stderr, "%s: %s%s: %s\n", fixture.Name, fixture.ExecutionError.Code, loc, fixture.ExecutionError.Message)
		}
		for _, failure := range fixture.Assertions {
			loc := ""
			if failure.Path != "" {
				loc = " at " + failure.Path
			}
			fmt.Fprintf(cli.io.stderr, "%s: assertion %s%s: %s\n", fixture.Name, failure.Kind, loc, failure.Message)
		}
	}

	if jsonOutput {
		if err := cli.writeJSON(report); err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal verify report:", err)
			return exitProcessing
		}
		if !report.OK {
			return exitProcessing
		}
		return exitSuccess
	}

	if outPath != "" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal verify report:", err)
			return exitProcessing
		}
		writeCode := cli.writePrimary(append(data, '\n'), outPath, "verify report")
		if writeCode != exitSuccess || !report.OK {
			return exitProcessing
		}
		return exitSuccess
	}

	if !report.OK {
		return exitProcessing
	}
	fmt.Fprintf(cli.io.stdout, "verified: %s (%d fixture(s))\n", report.Source, len(report.Fixtures))
	return exitSuccess
}

type verifyUsageError struct {
	err error
}

func (e *verifyUsageError) Error() string { return e.err.Error() }
func (e *verifyUsageError) Unwrap() error { return e.err }

func (cli command) loadVerifyAssertions(
	assertFile string,
	disallowPartial, disallowWarnings bool,
	nonNullFlags, nonEmptyFlags, minItemsFlags, equalsFlags, containsFlags []string,
) (*verifyoracle.Assertions, error) {
	hasAny := assertFile != "" || disallowPartial || disallowWarnings ||
		len(nonNullFlags) > 0 || len(nonEmptyFlags) > 0 ||
		len(minItemsFlags) > 0 || len(equalsFlags) > 0 || len(containsFlags) > 0
	if !hasAny {
		return nil, nil
	}

	result := &verifyoracle.Assertions{}
	if assertFile != "" {
		data, err := cli.readInput(assertFile, "assertions file")
		if err != nil {
			return nil, err
		}
		decoded, err := verifyoracle.DecodeAssertions(data)
		if err != nil {
			return nil, &verifyUsageError{err: err}
		}
		result = decoded
	}

	if disallowPartial {
		result.DisallowPartial = true
	}
	if disallowWarnings {
		result.DisallowWarnings = true
	}
	result.NonNull = append(result.NonNull, nonNullFlags...)
	result.NonEmpty = append(result.NonEmpty, nonEmptyFlags...)

	for _, raw := range minItemsFlags {
		path, countStr, ok := strings.Cut(raw, "=")
		if !ok || strings.TrimSpace(path) == "" {
			return nil, &verifyUsageError{err: fmt.Errorf("invalid --assert-min-items %q; expected path=N", raw)}
		}
		count, err := strconv.Atoi(countStr)
		if err != nil || count < 0 {
			return nil, &verifyUsageError{err: fmt.Errorf("invalid --assert-min-items %q; N must be a non-negative integer", raw)}
		}
		if result.MinItems == nil {
			result.MinItems = make(map[string]int)
		}
		result.MinItems[path] = count
	}

	for _, raw := range equalsFlags {
		path, value, err := parseJSONAssertionFlag("--assert-equals", raw)
		if err != nil {
			return nil, &verifyUsageError{err: err}
		}
		if result.Equals == nil {
			result.Equals = make(map[string]any)
		}
		result.Equals[path] = value
	}

	for _, raw := range containsFlags {
		path, value, err := parseJSONAssertionFlag("--assert-contains", raw)
		if err != nil {
			return nil, &verifyUsageError{err: err}
		}
		if result.Contains == nil {
			result.Contains = make(map[string]any)
		}
		result.Contains[path] = value
	}

	if err := result.Validate(); err != nil {
		return nil, &verifyUsageError{err: err}
	}
	return result, nil
}

func parseJSONAssertionFlag(flagName, raw string) (string, any, error) {
	path, valueStr, ok := strings.Cut(raw, "=")
	if !ok || strings.TrimSpace(path) == "" {
		return "", nil, fmt.Errorf("invalid %s %q; expected path=JSON", flagName, raw)
	}
	decoder := json.NewDecoder(strings.NewReader(valueStr))
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return "", nil, fmt.Errorf("invalid %s %q: %w", flagName, raw, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", nil, fmt.Errorf("invalid %s %q: trailing tokens after JSON value", flagName, raw)
	}
	return path, parsed, nil
}

func (cli command) conciseVerify(writer io.Writer) {
	fmt.Fprintln(writer, "usage: scrape-kdl verify <file.kdl|-> --html <page.html|-> [options]\nRun 'scrape-kdl verify --help' for details.")
}

func (cli command) helpVerify(writer io.Writer) {
	fmt.Fprint(writer, `Run three-stage verification (static checks, snapshot execution, and assertions)
against one or more HTML fixtures without network or browser activity.

USAGE
  scrape-kdl verify <file.kdl|-> --html <page.html|-> [options]

EXAMPLES
  scrape-kdl verify extractor.kdl --html page.html --json
  scrape-kdl verify extractor.kdl --html p1.html --html p2.html --assert-min-items items=1 --disallow-partial --json
  scrape-kdl verify extractor.kdl --html page.html --assert-file assertions.json --json

OPTIONS
  --html PATH              Decoded HTML fixture; repeat for multiple fixtures; use - for stdin
  --assert-file PATH       Read Stage 3 assertions JSON from PATH; use - for stdin
  --disallow-partial       Fail if any fixture produces a partial result
  --disallow-warnings      Fail if any fixture emits extraction warnings
  --assert-non-null PATH   Dotted field path that must exist and be non-null (repeatable)
  --assert-non-empty PATH  Dotted field path that must be non-empty (repeatable)
  --assert-min-items PATH=N
                           Minimum array length at dotted path (repeatable)
  --assert-equals PATH=JSON
                           Exact JSON value match at dotted path (repeatable)
  --assert-contains PATH=JSON
                           Substring or subset JSON match at dotted path (repeatable)
  --preview-items N        Maximum array items in preview (default 20; 0 for unlimited)
  --preview-chars N        Maximum string runes in preview (default 200; 0 for unlimited)
  --json                   Emit one JSON verification report on stdout
  -o, --out PATH           Write JSON verification report to PATH; use - for stdout
  -h, --help               Show full help
`)
}
