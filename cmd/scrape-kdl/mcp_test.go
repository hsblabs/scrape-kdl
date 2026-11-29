package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPSubcommandHelpAndUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runContext(context.Background(), []string{"mcp", "--help"}, commandIO{
		stdin:  strings.NewReader(""),
		stdout: &stdout,
		stderr: &stderr,
	})
	if code != exitSuccess {
		t.Fatalf("mcp --help exit = %d, stderr=%q", code, stderr.String())
	}
	for _, want := range []string{"get_catalog", "inspect_html", "probe_selector", "verify_extractor", "--root"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("mcp --help missing %q:\n%s", want, stdout.String())
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = runContext(context.Background(), []string{"mcp", "unexpected-arg"}, commandIO{
		stdin:  strings.NewReader(""),
		stdout: &stdout,
		stderr: &stderr,
	})
	if code != exitUsage {
		t.Fatalf("mcp positional arg exit = %d, want %d", code, exitUsage)
	}
}

func TestMCPSubcommandStdioSession(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"inspect_html","arguments":{"html":"<main><h1 id=\"t\">Hello</h1></main>"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"verify_extractor","arguments":{"kdlSource":"extractor \"smoke\" version=\"2026-07-15\" language-version=\"2026-07-15\" {\n  source \"html\" { fetch mode=\"http\" url=\"https://example.invalid/\" }\n  field \"title\" type=\"string\" required=#true { select \"#t\"; value \"text\" }\n}","htmlFixtures":[{"name":"inline.html","html":"<main><h1 id=\"t\">Hello</h1></main>"}],"assertions":{"equals":{"title":"Hello"}}}}}`,
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := runContext(context.Background(), []string{"mcp"}, commandIO{
		stdin:  strings.NewReader(input),
		stdout: &stdout,
		stderr: &stderr,
	})
	if code != exitSuccess {
		t.Fatalf("mcp exit = %d, stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 JSON-RPC responses (no response for notification), got %d:\n%s", len(lines), stdout.String())
	}

	var verifyEnvelope struct {
		ID     int `json:"id"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[3]), &verifyEnvelope); err != nil {
		t.Fatalf("unmarshal verify response: %v", err)
	}
	if verifyEnvelope.ID != 4 || verifyEnvelope.Error != nil || verifyEnvelope.Result.IsError {
		t.Fatalf("unexpected verify response: %s", lines[3])
	}
	var report struct {
		OK    bool   `json:"ok"`
		Stage string `json:"stage"`
	}
	if err := json.Unmarshal([]byte(verifyEnvelope.Result.Content[0].Text), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if !report.OK || report.Stage != "passed" {
		t.Fatalf("expected passed verify report, got %+v", report)
	}
}

func TestMCPBlackBoxBinaryWithRoot(t *testing.T) {
	binary := buildCLI(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"verify_extractor","arguments":{"kdlPath":"fixtures/valid/basic-http.kdl","htmlPaths":["fixtures/html/basic-http.html"],"assertions":{"disallow_partial":true,"min_items":{"items":3}}}}}`,
	}, "\n") + "\n"

	result := runCLI(t, binary, []byte(requests), "mcp", "--root", root)
	if result.code != exitSuccess || result.stderr != "" {
		t.Fatalf("scrape-kdl mcp binary failed: code=%d stderr=%q stdout=%q", result.code, result.stderr, result.stdout)
	}
	lines := strings.Split(strings.TrimSpace(result.stdout), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSON-RPC responses, got %d:\n%s", len(lines), result.stdout)
	}
	var envelope struct {
		ID     int `json:"id"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &envelope); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if envelope.ID != 2 || envelope.Error != nil || envelope.Result.IsError {
		t.Fatalf("unexpected verify_extractor response: %s", lines[1])
	}
	var report struct {
		OK    bool   `json:"ok"`
		Stage string `json:"stage"`
	}
	if err := json.Unmarshal([]byte(envelope.Result.Content[0].Text), &report); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if !report.OK || report.Stage != "passed" {
		t.Fatalf("expected passed verify report from binary, got %+v", report)
	}
}
