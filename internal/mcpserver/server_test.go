package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rpcWireResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *jsonRPCError   `json:"error"`
}

type toolResultWire struct {
	Content           []textContent   `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

func startPipeServer(t *testing.T, opts Options) (send func(any), recv func() rpcWireResponse, closeAll func()) {
	t.Helper()
	server, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(context.Background(), inR, outW)
		_ = outW.Close()
	}()
	reader := bufio.NewReader(outR)

	send = func(msg any) {
		t.Helper()
		data, err := json.Marshal(msg)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		if _, err := inW.Write(append(data, '\n')); err != nil {
			t.Fatalf("write request: %v", err)
		}
	}
	recv = func() rpcWireResponse {
		t.Helper()
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read response: %v", err)
		}
		var resp rpcWireResponse
		if err := json.Unmarshal(line, &resp); err != nil {
			t.Fatalf("unmarshal response %q: %v", string(line), err)
		}
		return resp
	}
	closeAll = func() {
		t.Helper()
		_ = inW.Close()
		if err := <-done; err != nil {
			t.Fatalf("server.Serve returned error: %v", err)
		}
		if err := server.Close(); err != nil {
			t.Fatalf("server.Close returned error: %v", err)
		}
	}
	return send, recv, closeAll
}

func TestProtocolLifecycleAndErrors(t *testing.T) {
	server, err := New(Options{Version: "1.2.0-test", MaxMessageBytes: 256})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	// 1. Initialize negotiates supported protocol versions and advertises tools.
	resp, ok := server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"test-client","version":"1.0"}}}`))
	if !ok || resp.Error != nil {
		t.Fatalf("initialize failed: ok=%v resp=%+v", ok, resp)
	}
	initResult, isInit := resp.Result.(initializeResult)
	if !isInit || initResult.ProtocolVersion != "2025-06-18" || initResult.ServerInfo.Name != "scrape-kdl" || initResult.ServerInfo.Version != "1.2.0-test" {
		t.Fatalf("unexpected initialize result: %+v", resp.Result)
	}

	// 2. notifications/initialized emits no response.
	if _, shouldRespond := server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); shouldRespond {
		t.Fatal("notifications/initialized must not emit a response")
	}

	// 3. ping preserves string IDs.
	resp, ok = server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":"ping-1","method":"ping"}`))
	if !ok || resp.Error != nil || string(resp.ID) != `"ping-1"` {
		t.Fatalf("unexpected ping response: ok=%v resp=%+v", ok, resp)
	}

	// 4. tools/list returns the four minimal tools in deterministic order.
	resp, ok = server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	if !ok || resp.Error != nil {
		t.Fatalf("tools/list failed: %+v", resp)
	}
	listed := resp.Result.(listToolsResult)
	wantNames := []string{toolGetCatalog, toolInspectHTML, toolProbeSelector, toolVerifyExtractor}
	if len(listed.Tools) != len(wantNames) {
		t.Fatalf("got %d tools, want %d", len(listed.Tools), len(wantNames))
	}
	for i, want := range wantNames {
		if listed.Tools[i].Name != want {
			t.Fatalf("tools[%d].Name = %q, want %q", i, listed.Tools[i].Name, want)
		}
		if listed.Tools[i].Annotations == nil || !listed.Tools[i].Annotations.ReadOnlyHint || listed.Tools[i].Annotations.OpenWorldHint {
			t.Fatalf("tools[%d] annotations should mark read-only closed-world tool: %+v", i, listed.Tools[i].Annotations)
		}
	}

	// 5. Protocol error codes.
	for _, tc := range []struct {
		name     string
		raw      string
		wantCode int
	}{
		{name: "parse error", raw: `{not-json`, wantCode: codeParseError},
		{name: "wrong jsonrpc version", raw: `{"jsonrpc":"1.0","id":3,"method":"ping"}`, wantCode: codeInvalidRequest},
		{name: "unknown method", raw: `{"jsonrpc":"2.0","id":4,"method":"resources/list"}`, wantCode: codeMethodNotFound},
		{name: "unknown tool", raw: `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"does_not_exist"}}`, wantCode: codeInvalidParams},
		{name: "missing tool name", raw: `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{}}`, wantCode: codeInvalidParams},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, responded := server.HandleMessage(context.Background(), []byte(tc.raw))
			if !responded || got.Error == nil || got.Error.Code != tc.wantCode {
				t.Fatalf("HandleMessage(%s) = responded:%v err:%+v, want code %d", tc.raw, responded, got.Error, tc.wantCode)
			}
		})
	}

	// 6. Oversized message over stdio returns Invalid Request without crashing.
	var out bytes.Buffer
	oversized := `{"jsonrpc":"2.0","id":7,"method":"ping","params":{"pad":"` + strings.Repeat("a", 512) + `"}}` + "\n"
	if err := server.Serve(context.Background(), strings.NewReader(oversized), &out); err != nil {
		t.Fatalf("Serve oversized returned error: %v", err)
	}
	var wire rpcWireResponse
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &wire); err != nil {
		t.Fatalf("unmarshal oversized response: %v", err)
	}
	if wire.Error == nil || wire.Error.Code != codeInvalidRequest {
		t.Fatalf("expected invalid request error for oversized line, got %+v", wire)
	}
}

func TestLegacyProtocolOmitsStructuredContent(t *testing.T) {
	server, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	resp, ok := server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`))
	if !ok || resp.Error != nil {
		t.Fatalf("initialize 2024-11-05 failed: %+v", resp)
	}
	if got := resp.Result.(initializeResult).ProtocolVersion; got != "2024-11-05" {
		t.Fatalf("negotiated version = %q, want 2024-11-05", got)
	}

	resp, ok = server.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_catalog"}}`))
	if !ok || resp.Error != nil {
		t.Fatalf("get_catalog failed: %+v", resp)
	}
	result := resp.Result.(*callToolResult)
	if result.IsError || result.StructuredContent != nil || len(result.Content) != 1 {
		t.Fatalf("2024-11-05 tool result should omit structuredContent: %+v", result)
	}
}

func TestSelfHealingLoopEndToEndOverStdio(t *testing.T) {
	dir := t.TempDir()
	htmlPath := filepath.Join(dir, "catalog.html")
	htmlDoc := `<!doctype html>
<html>
  <head><script>var secret = "noise";</script><style>.x{}</style></head>
  <body>
    <main>
      <h1 class="heading">  Spring   Catalog  </h1>
      <ul class="items">
        <li class="item"><a href="/a">Alpha</a><span class="price"> 100 </span></li>
        <li class="item"><a href="/b">Beta</a><span class="price"> 250 </span></li>
      </ul>
    </main>
  </body>
</html>`
	if err := os.WriteFile(htmlPath, []byte(htmlDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	send, recv, closeAll := startPipeServer(t, Options{Version: "test", RootDir: dir})
	defer closeAll()

	// Step 1: MCP initialize + notifications/initialized.
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": "2025-06-18"},
	})
	initResp := recv()
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})

	// Step 2: get_catalog confirms closed-world built-ins and keywords.
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": toolGetCatalog, "arguments": map[string]any{"languageVersion": "2026-07-15"}},
	})
	catalogResp := recv()
	if catalogResp.Error != nil {
		t.Fatalf("get_catalog error: %+v", catalogResp.Error)
	}
	var catalogTool toolResultWire
	if err := json.Unmarshal(catalogResp.Result, &catalogTool); err != nil {
		t.Fatal(err)
	}
	if catalogTool.IsError || len(catalogTool.StructuredContent) == 0 {
		t.Fatalf("unexpected get_catalog result: %+v", catalogTool)
	}
	var catalogDoc struct {
		LanguageVersion string `json:"languageVersion"`
		Builtins        []struct {
			Name string `json:"name"`
		} `json:"builtins"`
	}
	if err := json.Unmarshal([]byte(catalogTool.Content[0].Text), &catalogDoc); err != nil {
		t.Fatal(err)
	}
	if catalogDoc.LanguageVersion != "2026-07-15" || len(catalogDoc.Builtins) < 20 {
		t.Fatalf("unexpected catalog content: %+v", catalogDoc)
	}

	// Step 3: inspect_html strips script/style noise and surfaces structure.
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": toolInspectHTML,
			"arguments": map[string]any{
				"htmlPath": "catalog.html",
				"scope":    "main",
			},
		},
	})
	inspectResp := recv()
	var inspectTool toolResultWire
	if err := json.Unmarshal(inspectResp.Result, &inspectTool); err != nil {
		t.Fatal(err)
	}
	if inspectTool.IsError {
		t.Fatalf("inspect_html returned tool error: %s", inspectTool.Content[0].Text)
	}
	var inspectPayload struct {
		OK      bool   `json:"ok"`
		Outline string `json:"outline"`
	}
	if err := json.Unmarshal([]byte(inspectTool.Content[0].Text), &inspectPayload); err != nil {
		t.Fatal(err)
	}
	if !inspectPayload.OK || strings.Contains(inspectPayload.Outline, "script") || !strings.Contains(inspectPayload.Outline, "ul.items") {
		t.Fatalf("unexpected inspect outline:\n%s", inspectPayload.Outline)
	}

	// Step 4a: probe_selector catches non-portable :has() selector.
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": toolProbeSelector,
			"arguments": map[string]any{
				"htmlPath": htmlPath,
				"selector": "li:has(a)",
			},
		},
	})
	badProbeResp := recv()
	var badProbeTool toolResultWire
	if err := json.Unmarshal(badProbeResp.Result, &badProbeTool); err != nil {
		t.Fatal(err)
	}
	if badProbeTool.IsError {
		t.Fatalf("non-portable probe should return structured report with isError=false, got error: %s", badProbeTool.Content[0].Text)
	}
	var badProbe struct {
		OK       bool   `json:"ok"`
		Portable bool   `json:"portable"`
		Err      string `json:"selector_error"`
	}
	if err := json.Unmarshal([]byte(badProbeTool.Content[0].Text), &badProbe); err != nil {
		t.Fatal(err)
	}
	if badProbe.OK || badProbe.Portable || badProbe.Err == "" {
		t.Fatalf("expected non-portable selector report, got %+v", badProbe)
	}

	// Step 4b: probe_selector succeeds on portable scoped selector.
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name": toolProbeSelector,
			"arguments": map[string]any{
				"htmlPath": "catalog.html",
				"scope":    "ul.items > li.item",
				"selector": "a",
				"attrs":    []string{"href"},
			},
		},
	})
	goodProbeResp := recv()
	var goodProbeTool toolResultWire
	if err := json.Unmarshal(goodProbeResp.Result, &goodProbeTool); err != nil {
		t.Fatal(err)
	}
	var goodProbe struct {
		OK         bool `json:"ok"`
		Portable   bool `json:"portable"`
		MatchCount int  `json:"match_count"`
	}
	if err := json.Unmarshal([]byte(goodProbeTool.Content[0].Text), &goodProbe); err != nil {
		t.Fatal(err)
	}
	if !goodProbe.OK || !goodProbe.Portable || goodProbe.MatchCount != 2 {
		t.Fatalf("expected 2 portable matches, got %+v", goodProbe)
	}

	// Step 5a: verify_extractor fails in Stage 1 (static error: unknown built-in).
	brokenStaticKDL := `extractor "catalog" version="2026-07-15" language-version="2026-07-15" {
  source "html" { fetch mode="http" url="https://example.invalid/catalog" }
  field "title" type="string" required=#true {
    select "h1.heading"
    value "text"
    apply "nonexistent-builtin"
  }
}`
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "tools/call",
		"params": map[string]any{
			"name": toolVerifyExtractor,
			"arguments": map[string]any{
				"kdlSource": brokenStaticKDL,
				"htmlPaths": []string{"catalog.html"},
			},
		},
	})
	staticFailResp := recv()
	var staticFailTool toolResultWire
	if err := json.Unmarshal(staticFailResp.Result, &staticFailTool); err != nil {
		t.Fatal(err)
	}
	if staticFailTool.IsError {
		t.Fatalf("static verify failure should return structured report (isError=false), got %s", staticFailTool.Content[0].Text)
	}
	var staticReport struct {
		OK          bool   `json:"ok"`
		Stage       string `json:"stage"`
		Diagnostics []struct {
			Code string `json:"code"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(staticFailTool.Content[0].Text), &staticReport); err != nil {
		t.Fatal(err)
	}
	if staticReport.OK || staticReport.Stage != "static" || len(staticReport.Diagnostics) == 0 {
		t.Fatalf("expected static stage failure with diagnostics, got %+v", staticReport)
	}

	// Step 5b: verify_extractor fails in Stage 2 (snapshot execution error: cardinality).
	brokenSnapshotKDL := `extractor "catalog" version="2026-07-15" language-version="2026-07-15" {
  source "html" { fetch mode="http" url="https://example.invalid/catalog" }
  field "title" type="string" required=#true {
    select "li.item" match="one"
    value "text"
  }
}`
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params": map[string]any{
			"name": toolVerifyExtractor,
			"arguments": map[string]any{
				"kdlSource": brokenSnapshotKDL,
				"htmlPaths": []string{"catalog.html"},
			},
		},
	})
	snapFailResp := recv()
	var snapFailTool toolResultWire
	if err := json.Unmarshal(snapFailResp.Result, &snapFailTool); err != nil {
		t.Fatal(err)
	}
	var snapReport struct {
		OK       bool   `json:"ok"`
		Stage    string `json:"stage"`
		Fixtures []struct {
			ExecutionError *struct {
				Code string `json:"code"`
			} `json:"execution_error"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal([]byte(snapFailTool.Content[0].Text), &snapReport); err != nil {
		t.Fatal(err)
	}
	if snapReport.OK || snapReport.Stage != "snapshot" || len(snapReport.Fixtures) != 1 || snapReport.Fixtures[0].ExecutionError == nil || snapReport.Fixtures[0].ExecutionError.Code != "E_SELECTOR_CARDINALITY" {
		t.Fatalf("expected snapshot E_SELECTOR_CARDINALITY failure, got %+v", snapReport)
	}

	// Step 5c: Self-repaired KDL passes all 3 stages including assertions!
	repairedKDL := `extractor "catalog" version="2026-07-15" language-version="2026-07-15" {
  source "html" { fetch mode="http" url="https://example.invalid/catalog" }
  field "title" type="string" required=#true {
    select "h1.heading"
    value "text"
    apply "normalize-whitespace"
  }
  collection "items" required=#true {
    select "ul.items > li.item"
    field "name" type="string" required=#true {
      select "a"
      value "text"
      apply "trim"
    }
    field "href" type="string" required=#true {
      select "a"
      value "attr" name="href"
    }
    field "price" type="int" required=#true {
      select ".price"
      value "text"
      apply "trim"
      apply "parse-int" as="int"
    }
  }
}`
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      8,
		"method":  "tools/call",
		"params": map[string]any{
			"name": toolVerifyExtractor,
			"arguments": map[string]any{
				"kdlSource": repairedKDL,
				"htmlPaths": []string{"catalog.html"},
				"assertions": map[string]any{
					"disallow_partial":  true,
					"disallow_warnings": true,
					"non_empty":         []string{"title"},
					"min_items":         map[string]any{"items": 2},
					"equals": map[string]any{
						"title":         "Spring Catalog",
						"items.0.name":  "Alpha",
						"items.1.price": 250,
					},
				},
			},
		},
	})
	passResp := recv()
	var passTool toolResultWire
	if err := json.Unmarshal(passResp.Result, &passTool); err != nil {
		t.Fatal(err)
	}
	if passTool.IsError {
		t.Fatalf("repaired KDL verify error: %s", passTool.Content[0].Text)
	}
	var passReport struct {
		OK       bool   `json:"ok"`
		Stage    string `json:"stage"`
		Fixtures []struct {
			OK      bool           `json:"ok"`
			Partial bool           `json:"partial"`
			Preview map[string]any `json:"preview"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal([]byte(passTool.Content[0].Text), &passReport); err != nil {
		t.Fatal(err)
	}
	if !passReport.OK || passReport.Stage != "passed" || len(passReport.Fixtures) != 1 || !passReport.Fixtures[0].OK || passReport.Fixtures[0].Partial {
		t.Fatalf("expected full pass report, got %+v", passReport)
	}
	if passReport.Fixtures[0].Preview["title"] != "Spring Catalog" {
		t.Fatalf("unexpected preview: %+v", passReport.Fixtures[0].Preview)
	}
}

func TestRootContainmentAndFileSizeLimit(t *testing.T) {
	outsideDir := t.TempDir()
	outsideHTML := filepath.Join(outsideDir, "secret.html")
	if err := os.WriteFile(outsideHTML, []byte(`<p>outside</p>`), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideModule := filepath.Join(outsideDir, "outside.kdl")
	if err := os.WriteFile(outsideModule, []byte(`module "outside" version="2026-07-15" language-version="2026-07-15" {}`), 0o644); err != nil {
		t.Fatal(err)
	}

	rootDir := t.TempDir()
	bigHTML := filepath.Join(rootDir, "big.html")
	if err := os.WriteFile(bigHTML, bytes.Repeat([]byte("a"), 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkEscape := filepath.Join(rootDir, "link.html")
	if err := os.Symlink(outsideHTML, symlinkEscape); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	server, err := New(Options{RootDir: rootDir, MaxFileBytes: 512})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	call := func(name string, args map[string]any) *callToolResult {
		t.Helper()
		rawArgs, _ := json.Marshal(args)
		res, rpcErr := server.callTool(context.Background(), name, rawArgs)
		if rpcErr != nil {
			t.Fatalf("unexpected rpc error: %+v", rpcErr)
		}
		return res
	}

	// 1. Absolute path outside --root is rejected.
	res := call(toolInspectHTML, map[string]any{"htmlPath": outsideHTML})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "escapes configured root") {
		t.Fatalf("expected root escape error, got %+v", res)
	}

	// 2. Relative traversal outside --root is rejected.
	res = call(toolInspectHTML, map[string]any{"htmlPath": "../secret.html"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "escapes configured root") {
		t.Fatalf("expected traversal error, got %+v", res)
	}

	// 3. Symlink escaping --root is rejected by os.Root.
	res = call(toolInspectHTML, map[string]any{"htmlPath": "link.html"})
	if !res.IsError {
		t.Fatalf("expected symlink escape to be rejected, got %+v", res)
	}

	// 4. Oversized file inside --root is rejected.
	res = call(toolInspectHTML, map[string]any{"htmlPath": "big.html"})
	if !res.IsError || !strings.Contains(res.Content[0].Text, "exceeds maximum size") {
		t.Fatalf("expected max file size error, got %+v", res)
	}

	// 5. KDL import escaping --root is rejected.
	relEscape, err := filepath.Rel(rootDir, outsideModule)
	if err == nil {
		kdl := `import "` + filepath.ToSlash(relEscape) + `" as="outside"
extractor "escape" version="2026-07-15" language-version="2026-07-15" {
  source "html" { fetch mode="http" url="https://example.invalid/" }
  field "x" type="string" { select "p"; value "text" }
}`
		res = call(toolVerifyExtractor, map[string]any{
			"kdlSource":    kdl,
			"htmlFixtures": []map[string]any{{"name": "inline", "html": "<p>ok</p>"}},
		})
		if !res.IsError || !strings.Contains(res.Content[0].Text, "escapes configured root") {
			t.Fatalf("expected KDL import escape error, got %+v", res)
		}
	}
}
