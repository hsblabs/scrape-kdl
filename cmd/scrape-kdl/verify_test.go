package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsblabs/scrape-kdl/internal/verifyoracle"
)

func TestCLIVerifyBlackBoxContract(t *testing.T) {
	binary := buildCLI(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	valid := filepath.Join(root, "fixtures", "valid", "basic-http.kdl")
	invalid := filepath.Join(root, "fixtures", "invalid", "http-js.kdl")
	browserSpec := filepath.Join(root, "fixtures", "valid", "rod-browser-e2e.kdl")
	htmlPath := filepath.Join(root, "fixtures", "html", "basic-http.html")
	rodHTML := filepath.Join(root, "fixtures", "html", "rod-browser-e2e.html")
	partialSource := filepath.Join(root, "examples", "partial-result", "extractor.kdl")
	partialHTML := filepath.Join(root, "examples", "partial-result", "page.html")

	t.Run("help", func(t *testing.T) {
		for _, args := range [][]string{{"verify", "--help"}, {"verify", "-h"}, {"help", "verify"}} {
			result := runCLI(t, binary, nil, args...)
			if result.code != exitSuccess || !strings.Contains(result.stdout, "--assert-file") || result.stderr != "" {
				t.Fatalf("%q: %#v", args, result)
			}
		}
	})

	t.Run("all stages pass across multiple fixtures with inline assertions", func(t *testing.T) {
		secondHTML := filepath.Join(t.TempDir(), "second.html")
		if err := os.WriteFile(secondHTML, []byte(`<!doctype html><html><body><h1>Second KDL Page</h1><ul class="items"><li><a href="/1"><span class="value">1</span></a></li><li><a href="/2"><span class="value">2</span></a></li></ul></body></html>`), 0o600); err != nil {
			t.Fatal(err)
		}
		result := runCLI(t, binary, nil,
			"verify", valid,
			"--html", htmlPath,
			"--html", secondHTML,
			"--disallow-partial",
			"--disallow-warnings",
			"--assert-non-null", "title",
			"--assert-non-empty", "items",
			"--assert-min-items", "items=2",
			"--assert-contains", `title="KDL"`,
			"--assert-equals", `items.0.value=1`,
			"--json",
		)
		if result.code != exitSuccess {
			t.Fatalf("verify pass = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		assertNonTTYOutput(t, result.stdout, result.stderr)
		var report verifyoracle.Report
		if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
			t.Fatal(err)
		}
		if !report.OK || report.Stage != "passed" || len(report.Fixtures) != 2 {
			t.Fatalf("report = %#v", report)
		}
	})

	t.Run("stage 1 failure returns exit 1 and diagnostics", func(t *testing.T) {
		result := runCLI(t, binary, nil, "verify", invalid, "--html", htmlPath, "--json")
		if result.code != exitProcessing {
			t.Fatalf("stage 1 = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var report verifyoracle.Report
		if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
			t.Fatal(err)
		}
		if report.OK || report.Stage != "static" || !report.Diagnostics.HasErrors() || len(report.Fixtures) != 0 {
			t.Fatalf("report = %#v", report)
		}
	})

	t.Run("stage 2 rejects browser workflow with E_SNAPSHOT_UNSUPPORTED", func(t *testing.T) {
		result := runCLI(t, binary, nil, "verify", browserSpec, "--html", rodHTML, "--json")
		if result.code != exitProcessing {
			t.Fatalf("stage 2 = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var report verifyoracle.Report
		if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
			t.Fatal(err)
		}
		if report.OK || report.Stage != "snapshot" || len(report.Fixtures) != 1 || report.Fixtures[0].ExecutionError == nil || report.Fixtures[0].ExecutionError.Code != "E_SNAPSHOT_UNSUPPORTED" {
			t.Fatalf("report = %#v", report)
		}
	})

	t.Run("stage 3 assertion file failure returns exit 1", func(t *testing.T) {
		assertFile := filepath.Join(t.TempDir(), "assertions.json")
		if err := os.WriteFile(assertFile, []byte(`{"disallow_partial":true,"min_items":{"items":99}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		result := runCLI(t, binary, nil, "verify", partialSource, "--html", partialHTML, "--assert-file", assertFile, "--json")
		if result.code != exitProcessing {
			t.Fatalf("stage 3 = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var report verifyoracle.Report
		if err := json.Unmarshal([]byte(result.stdout), &report); err != nil {
			t.Fatal(err)
		}
		if report.OK || report.Stage != "assertions" || len(report.Fixtures) != 1 || len(report.Fixtures[0].Assertions) != 2 {
			t.Fatalf("report = %#v", report)
		}
	})

	t.Run("usage errors return exit 2", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			args []string
		}{
			{name: "missing html", args: []string{"verify", valid, "--json"}},
			{name: "json with out file", args: []string{"verify", valid, "--html", htmlPath, "--json", "--out", filepath.Join(t.TempDir(), "out.json")}},
			{name: "stdin conflict", args: []string{"verify", "-", "--html", "-", "--json"}},
			{name: "bad min-items", args: []string{"verify", valid, "--html", htmlPath, "--assert-min-items", "items=-1", "--json"}},
			{name: "bad equals json", args: []string{"verify", valid, "--html", htmlPath, "--assert-equals", "title=not-json", "--json"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				result := runCLI(t, binary, nil, tc.args...)
				if result.code != exitUsage {
					t.Fatalf("%s: code = %d, stdout = %q, stderr = %q", tc.name, result.code, result.stdout, result.stderr)
				}
				assertOneJSONDocument(t, result.stdout)
			})
		}
	})

	t.Run("out file writes report JSON", func(t *testing.T) {
		outFile := filepath.Join(t.TempDir(), "report.json")
		result := runCLI(t, binary, nil, "verify", valid, "--html", htmlPath, "--out", outFile)
		if result.code != exitSuccess || !strings.Contains(result.stderr, "wrote:") {
			t.Fatalf("out file = %#v", result)
		}
		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatal(err)
		}
		var report verifyoracle.Report
		if err := json.Unmarshal(data, &report); err != nil {
			t.Fatal(err)
		}
		if !report.OK || report.Stage != "passed" {
			t.Fatalf("written report = %#v", report)
		}
	})
}
