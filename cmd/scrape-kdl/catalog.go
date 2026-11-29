package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/hsblabs/scrape-kdl/internal/catalogexport"
)

func (cli command) runCatalog(args []string) int {
	if hasHelpFlag(args) {
		cli.helpCatalog(cli.io.stdout)
		return exitSuccess
	}

	flags := flag.NewFlagSet("catalog", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var languageVersion, outPath string
	var jsonOutput bool
	flags.StringVar(&languageVersion, "language-version", "", "language version to export (default "+catalogexport.DefaultLanguageVersion()+")")
	flags.BoolVar(&jsonOutput, "json", false, "emit one JSON result document on standard output")
	flags.StringVar(&outPath, "out", "", "write bare catalog JSON to a file, or - for standard output")
	flags.StringVar(&outPath, "o", "", "write bare catalog JSON to a file, or - for standard output")

	if err := flags.Parse(args); err != nil {
		return cli.usageFailure(hasJSONFlag(args), "catalog", err)
	}
	if flags.NArg() != 0 {
		return cli.usageFailure(jsonOutput || hasJSONFlag(args), "catalog", errors.New("catalog does not accept positional arguments"))
	}
	if jsonOutput && outPath != "" && outPath != "-" {
		return cli.usageFailure(true, "catalog", errors.New("--json writes one document to stdout and cannot be combined with --out FILE"))
	}

	doc, err := catalogexport.Export(languageVersion)
	if err != nil {
		return cli.fail(jsonOutput, err)
	}

	if jsonOutput {
		if err := cli.writeJSON(struct {
			OK      bool                    `json:"ok"`
			Catalog *catalogexport.Document `json:"catalog"`
		}{OK: true, Catalog: doc}); err != nil {
			fmt.Fprintln(cli.io.stderr, "marshal catalog:", err)
			return exitProcessing
		}
		return exitSuccess
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		fmt.Fprintln(cli.io.stderr, "marshal catalog:", err)
		return exitProcessing
	}
	return cli.writePrimary(append(data, '\n'), outPath, "catalog")
}

func (cli command) helpCatalog(writer io.Writer) {
	fmt.Fprintf(writer, `Export the closed-world built-in transform catalog and language vocabulary as JSON.

USAGE
  scrape-kdl catalog [options]

EXAMPLES
  scrape-kdl catalog
  scrape-kdl catalog --language-version %s --json
  scrape-kdl catalog --out catalog.json

OPTIONS
  --language-version VERSION  Target language-version (default %s)
  --json                      Emit one JSON result document on stdout
  -o, --out PATH              Write bare catalog JSON to PATH; use - for stdout
  -h, --help                  Show full help
`, catalogexport.DefaultLanguageVersion(), catalogexport.DefaultLanguageVersion())
}
