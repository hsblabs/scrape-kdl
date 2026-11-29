package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsblabs/scrape-kdl/internal/htmlexplore"
)

func TestCLIInspectAndProbeBlackBoxContract(t *testing.T) {
	binary := buildCLI(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(root, "fixtures", "html", "basic-http.html")
	htmlBytes, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("help", func(t *testing.T) {
		for _, args := range [][]string{
			{"inspect", "--help"}, {"help", "inspect"},
			{"probe", "--help"}, {"help", "probe"},
		} {
			result := runCLI(t, binary, nil, args...)
			if result.code != exitSuccess || result.stdout == "" || result.stderr != "" {
				t.Fatalf("%q: %#v", args, result)
			}
		}
	})

	t.Run("inspect json and stdin", func(t *testing.T) {
		result := runCLI(t, binary, htmlBytes, "inspect", "-", "--max-depth", "4", "--json")
		if result.code != exitSuccess || result.stderr != "" {
			t.Fatalf("inspect = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var envelope struct {
			OK       bool                 `json:"ok"`
			Skeleton htmlexplore.Skeleton `json:"skeleton"`
		}
		if err := json.Unmarshal([]byte(result.stdout), &envelope); err != nil {
			t.Fatal(err)
		}
		if !envelope.OK || len(envelope.Skeleton.Roots) != 1 || envelope.Skeleton.Roots[0].Tag != "body" {
			t.Fatalf("envelope = %#v", envelope)
		}
	})

	t.Run("probe portable selector with scope and attr", func(t *testing.T) {
		result := runCLI(t, binary, nil,
			"probe", htmlPath,
			"--scope", "ul.items > li",
			"--selector", "a",
			"--attr", "href",
			"--limit", "2",
			"--json",
		)
		if result.code != exitSuccess || result.stderr != "" {
			t.Fatalf("probe = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var probe htmlexplore.ProbeResult
		if err := json.Unmarshal([]byte(result.stdout), &probe); err != nil {
			t.Fatal(err)
		}
		if !probe.OK || !probe.Portable || probe.MatchCount != 3 || len(probe.Samples) != 2 || probe.Samples[0].Attrs["href"] != "/1" {
			t.Fatalf("probe = %#v", probe)
		}
	})

	t.Run("probe rejects non-portable selector with exit 1", func(t *testing.T) {
		result := runCLI(t, binary, nil, "probe", htmlPath, "--selector", "li:has(span)", "--json")
		if result.code != exitProcessing {
			t.Fatalf("non-portable probe = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var probe htmlexplore.ProbeResult
		if err := json.Unmarshal([]byte(result.stdout), &probe); err != nil {
			t.Fatal(err)
		}
		if probe.OK || probe.Portable || probe.SelectorError == "" {
			t.Fatalf("probe = %#v", probe)
		}
		if !strings.Contains(result.stderr, "non-portable selector") {
			t.Fatalf("stderr = %q", result.stderr)
		}
	})

	t.Run("usage errors return exit 2", func(t *testing.T) {
		for _, args := range [][]string{
			{"inspect", "--json"},
			{"inspect", htmlPath, "--max-depth", "-1", "--json"},
			{"probe", htmlPath, "--json"},
			{"probe", htmlPath, "--selector", "h1", "--limit", "-1", "--json"},
			{"probe", htmlPath, "--selector", "h1", "--json", "--out", filepath.Join(t.TempDir(), "x.json")},
		} {
			result := runCLI(t, binary, nil, args...)
			if result.code != exitUsage {
				t.Fatalf("%q: code=%d stdout=%q stderr=%q", args, result.code, result.stdout, result.stderr)
			}
			assertOneJSONDocument(t, result.stdout)
		}
	})
}
