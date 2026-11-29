package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/hsblabs/scrape-kdl/internal/htmlexplore"
)

func (cli command) runInspect(args []string) int {
	if hasHelpFlag(args) {
		cli.helpInspect(cli.io.stdout)
		return exitSuccess
	}
	path := ""
	if len(args) > 0 && (args[0] == "-" || !strings.HasPrefix(args[0], "-")) {
		path = args[0]
		args = args[1:]
	}

	flags := flag.NewFlagSet("inspect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var scope, outPath string
	var jsonOutput bool
	maxDepth := htmlexplore.DefaultMaxDepth
	maxNodes := htmlexplore.DefaultMaxNodes
	maxText := htmlexplore.DefaultMaxText
	flags.StringVar(&scope, "scope", "", "optional portable CSS selector to root the skeleton")
	flags.IntVar(&maxDepth, "max-depth", htmlexplore.DefaultMaxDepth, "maximum tree depth (0 for unlimited)")
	flags.IntVar(&maxNodes, "max-nodes", htmlexplore.DefaultMaxNodes, "maximum element nodes (0 for unlimited)")
	flags.IntVar(&maxText, "max-text", htmlexplore.DefaultMaxText, "maximum runes per text or attribute sample (0 for unlimited)")
	flags.BoolVar(&jsonOutput, "json", false, "emit one JSON result document on standard output")
	flags.StringVar(&outPath, "out", "", "write output to a file, or - for standard output")
	flags.StringVar(&outPath, "o", "", "write output to a file, or - for standard output")

	if err := flags.Parse(args); err != nil {
		return cli.usageFailure(hasJSONFlag(args), "inspect", err)
	}
	wantJSON := jsonOutput || hasJSONFlag(args)
	if path == "" {
		if flags.NArg() != 1 {
			if wantJSON {
				return cli.usageFailure(true, "inspect", errors.New("exactly one HTML path or - is required"))
			}
			cli.conciseInspect(cli.io.stderr)
			return exitUsage
		}
		path = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return cli.usageFailure(wantJSON, "inspect", errors.New("expected exactly one HTML path or -"))
	}
	if jsonOutput && outPath != "" && outPath != "-" {
		return cli.usageFailure(true, "inspect", errors.New("--json writes one document to stdout and cannot be combined with --out FILE"))
	}
	if maxDepth < 0 || maxNodes < 0 || maxText < 0 {
		return cli.usageFailure(wantJSON, "inspect", errors.New("--max-depth, --max-nodes, and --max-text must be non-negative"))
	}

	htmlBytes, err := cli.readInput(path, "HTML")
	if err != nil {
		return cli.fail(jsonOutput, err)
	}
	skeleton, err := htmlexplore.Inspect(string(htmlBytes), htmlexplore.InspectOptions{
		Scope:    scope,
		MaxDepth: maxDepth,
		MaxNodes: maxNodes,
		MaxText:  maxText,
	})
	if err != nil {
		return cli.fail(jsonOutput, err)
	}

	if jsonOutput {
		if err := cli.writeJSON(struct {
			OK       bool                  `json:"ok"`
			Skeleton *htmlexplore.Skeleton `json:"skeleton"`
		}{OK: true, Skeleton: skeleton}); err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal skeleton:", err)
			return exitProcessing
		}
		return exitSuccess
	}

	if outPath != "" && outPath != "-" {
		data, err := json.MarshalIndent(skeleton, "", "  ")
		if err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal skeleton:", err)
			return exitProcessing
		}
		return cli.writePrimary(append(data, '\n'), outPath, "skeleton")
	}

	return cli.writePrimary([]byte(htmlexplore.FormatSkeletonText(skeleton)), outPath, "skeleton")
}

func (cli command) runProbe(args []string) int {
	if hasHelpFlag(args) {
		cli.helpProbe(cli.io.stdout)
		return exitSuccess
	}
	path := ""
	if len(args) > 0 && (args[0] == "-" || !strings.HasPrefix(args[0], "-")) {
		path = args[0]
		args = args[1:]
	}

	flags := flag.NewFlagSet("probe", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var selector, scope, outPath string
	var attrFlags repeatedFlag
	var jsonOutput bool
	limit := htmlexplore.DefaultProbeLim
	maxText := htmlexplore.DefaultProbeText
	maxHTML := htmlexplore.DefaultProbeHTML
	flags.StringVar(&selector, "selector", "", "portable CSS selector to evaluate")
	flags.StringVar(&scope, "scope", "", "optional parent portable CSS selector")
	flags.Var(&attrFlags, "attr", "attribute name to extract for each sample (repeatable)")
	flags.IntVar(&limit, "limit", htmlexplore.DefaultProbeLim, "maximum sample elements to return (0 for unlimited)")
	flags.IntVar(&maxText, "max-text", htmlexplore.DefaultProbeText, "maximum runes per sample text (0 for unlimited)")
	flags.IntVar(&maxHTML, "max-html", htmlexplore.DefaultProbeHTML, "maximum runes per sample HTML snippet (0 for unlimited)")
	flags.BoolVar(&jsonOutput, "json", false, "emit one JSON result document on standard output")
	flags.StringVar(&outPath, "out", "", "write JSON probe result to a file, or - for standard output")
	flags.StringVar(&outPath, "o", "", "write JSON probe result to a file, or - for standard output")

	if err := flags.Parse(args); err != nil {
		return cli.usageFailure(hasJSONFlag(args), "probe", err)
	}
	wantJSON := jsonOutput || hasJSONFlag(args)
	positional := flags.Args()
	if path == "" && len(positional) > 0 {
		path = positional[0]
		positional = positional[1:]
	}
	if selector == "" && len(positional) > 0 {
		selector = positional[0]
		positional = positional[1:]
	}
	if path == "" || selector == "" || len(positional) != 0 {
		if wantJSON {
			return cli.usageFailure(true, "probe", errors.New("probe requires an HTML path (or -) and --selector SELECTOR"))
		}
		cli.conciseProbe(cli.io.stderr)
		return exitUsage
	}
	if jsonOutput && outPath != "" && outPath != "-" {
		return cli.usageFailure(true, "probe", errors.New("--json writes one document to stdout and cannot be combined with --out FILE"))
	}
	if limit < 0 || maxText < 0 || maxHTML < 0 {
		return cli.usageFailure(wantJSON, "probe", errors.New("--limit, --max-text, and --max-html must be non-negative"))
	}

	htmlBytes, err := cli.readInput(path, "HTML")
	if err != nil {
		return cli.fail(jsonOutput, err)
	}
	result, err := htmlexplore.Probe(string(htmlBytes), htmlexplore.ProbeOptions{
		Selector: selector,
		Scope:    scope,
		Limit:    limit,
		MaxText:  maxText,
		MaxHTML:  maxHTML,
		Attrs:    attrFlags,
	})
	if err != nil {
		return cli.fail(jsonOutput, err)
	}

	if !result.Portable {
		if result.ScopeError != "" {
			fmt.Fprintf(cli.io.stderr, "non-portable scope selector %q: %s\n", result.Scope, result.ScopeError)
		}
		if result.SelectorError != "" {
			fmt.Fprintf(cli.io.stderr, "non-portable selector %q: %s\n", result.Selector, result.SelectorError)
		}
	}

	if jsonOutput {
		if err := cli.writeJSON(result); err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal probe result:", err)
			return exitProcessing
		}
		if !result.OK {
			return exitProcessing
		}
		return exitSuccess
	}

	if outPath != "" {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal probe result:", err)
			return exitProcessing
		}
		writeCode := cli.writePrimary(append(data, '\n'), outPath, "probe result")
		if writeCode != exitSuccess || !result.OK {
			return exitProcessing
		}
		return exitSuccess
	}

	if !result.OK {
		return exitProcessing
	}
	fmt.Fprintf(cli.io.stdout, "matches: %d (portable=true)\n", result.MatchCount)
	for _, sample := range result.Samples {
		fmt.Fprintf(cli.io.stdout, "  [%d] <%s> %q\n", sample.Index, sample.Tag, sample.Text)
	}
	return exitSuccess
}

func (cli command) conciseInspect(writer io.Writer) {
	fmt.Fprintln(writer, "usage: scrape-kdl inspect <page.html|-> [options]\nRun 'scrape-kdl inspect --help' for details.")
}

func (cli command) helpInspect(writer io.Writer) {
	fmt.Fprint(writer, `Extract a lightweight, noise-stripped DOM skeleton from saved HTML.

USAGE
  scrape-kdl inspect <page.html|-> [options]

EXAMPLES
  scrape-kdl inspect page.html
  scrape-kdl inspect page.html --max-depth 5 --max-nodes 100 --json
  cat page.html | scrape-kdl inspect - --scope "main" --json

OPTIONS
  --scope SELECTOR   Root the skeleton at the first match of SELECTOR
  --max-depth N      Maximum tree depth (default 8; 0 for unlimited)
  --max-nodes N      Maximum element nodes (default 200; 0 for unlimited)
  --max-text N       Maximum runes per text or attribute sample (default 80; 0 for unlimited)
  --json             Emit one JSON result document on stdout
  -o, --out PATH     Write JSON skeleton to PATH; use - for stdout
  -h, --help         Show full help
`)
}

func (cli command) conciseProbe(writer io.Writer) {
	fmt.Fprintln(writer, "usage: scrape-kdl probe <page.html|-> --selector SELECTOR [options]\nRun 'scrape-kdl probe --help' for details.")
}

func (cli command) helpProbe(writer io.Writer) {
	fmt.Fprint(writer, `Evaluate a portable CSS selector against saved HTML using scrape-kdl's DOM engine.

USAGE
  scrape-kdl probe <page.html|-> --selector SELECTOR [options]
  scrape-kdl probe <page.html|-> SELECTOR [options]

EXAMPLES
  scrape-kdl probe page.html --selector "ul.items > li > a" --json
  scrape-kdl probe page.html --scope "ul.items > li" --selector "a" --attr href --json
  cat page.html | scrape-kdl probe - --selector "h1" --json

OPTIONS
  --selector SELECTOR  Portable CSS selector to evaluate
  --scope SELECTOR     Optional parent portable CSS selector
  --attr NAME          Attribute to include for each sample (repeatable)
  --limit N            Maximum sample elements to return (default 10; 0 for unlimited)
  --max-text N         Maximum runes per sample text (default 160; 0 for unlimited)
  --max-html N         Maximum runes per sample HTML snippet (default 240; 0 for unlimited)
  --json               Emit one JSON probe result on stdout
  -o, --out PATH       Write JSON probe result to PATH; use - for stdout
  -h, --help           Show full help
`)
}
