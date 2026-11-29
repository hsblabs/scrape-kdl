package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hsblabs/scrape-kdl/authoring"
)

func TestCLICatalogBlackBoxContract(t *testing.T) {
	binary := buildCLI(t)
	wantCatalog, err := authoring.BuiltinCatalog("2026-07-15")
	if err != nil {
		t.Fatal(err)
	}
	wantBuiltinsJSON, err := json.Marshal(wantCatalog.Builtins)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("help", func(t *testing.T) {
		for _, args := range [][]string{{"catalog", "--help"}, {"help", "catalog"}} {
			result := runCLI(t, binary, nil, args...)
			if result.code != exitSuccess || !strings.Contains(result.stdout, "--language-version") || result.stderr != "" {
				t.Fatalf("%q: %#v", args, result)
			}
		}
	})

	t.Run("json envelope matches authoring BuiltinCatalog 100%", func(t *testing.T) {
		result := runCLI(t, binary, nil, "catalog", "--language-version", "2026-07-15", "--json")
		if result.code != exitSuccess || result.stderr != "" {
			t.Fatalf("catalog --json = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
		var envelope struct {
			OK      bool `json:"ok"`
			Catalog struct {
				LanguageVersion string          `json:"languageVersion"`
				Builtins        json.RawMessage `json:"builtins"`
				Language        struct {
					FetchModes []string `json:"fetchModes"`
				} `json:"language"`
			} `json:"catalog"`
		}
		if err := json.Unmarshal([]byte(result.stdout), &envelope); err != nil {
			t.Fatal(err)
		}
		if !envelope.OK || envelope.Catalog.LanguageVersion != "2026-07-15" || len(envelope.Catalog.Language.FetchModes) != 2 {
			t.Fatalf("envelope = %#v", envelope)
		}
		var normalizedGot, normalizedWant any
		if err := json.Unmarshal(envelope.Catalog.Builtins, &normalizedGot); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(wantBuiltinsJSON, &normalizedWant); err != nil {
			t.Fatal(err)
		}
		gotCanonical, _ := json.Marshal(normalizedGot)
		wantCanonical, _ := json.Marshal(normalizedWant)
		if string(gotCanonical) != string(wantCanonical) {
			t.Fatalf("CLI catalog builtins differ from authoring.BuiltinCatalog")
		}
	})

	t.Run("bare output and out file", func(t *testing.T) {
		outFile := filepath.Join(t.TempDir(), "catalog.json")
		result := runCLI(t, binary, nil, "catalog", "--out", outFile)
		if result.code != exitSuccess || !strings.Contains(result.stderr, "wrote:") {
			t.Fatalf("catalog --out = %#v", result)
		}
		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatal(err)
		}
		assertOneJSONDocument(t, string(data))
	})

	t.Run("unknown version fails with exit 1", func(t *testing.T) {
		result := runCLI(t, binary, nil, "catalog", "--language-version", "1999-01-01", "--json")
		if result.code != exitProcessing {
			t.Fatalf("unknown version = %#v", result)
		}
		assertOneJSONDocument(t, result.stdout)
	})

	t.Run("usage errors return exit 2", func(t *testing.T) {
		for _, args := range [][]string{
			{"catalog", "extra-arg", "--json"},
			{"catalog", "--json", "--out", filepath.Join(t.TempDir(), "x.json")},
		} {
			result := runCLI(t, binary, nil, args...)
			if result.code != exitUsage {
				t.Fatalf("%q: %#v", args, result)
			}
			assertOneJSONDocument(t, result.stdout)
		}
	})
}
