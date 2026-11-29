package clisupport

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestExtractionRenderingContract(t *testing.T) {
	result := map[string]any{"value": map[string]any{"title": "ok"}}
	bare, err := MarshalExtractionResult(result, false)
	if err != nil {
		t.Fatal(err)
	}
	var bareDocument map[string]any
	if err := json.Unmarshal(bare, &bareDocument); err != nil || bareDocument["ok"] != nil {
		t.Fatalf("bare result = %q, %v", bare, err)
	}
	envelope, err := MarshalExtractionResult(result, true)
	if err != nil {
		t.Fatal(err)
	}
	var machineDocument struct {
		OK     bool           `json:"ok"`
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(envelope, &machineDocument); err != nil || !machineDocument.OK || machineDocument.Result["value"] == nil {
		t.Fatalf("machine result = %q, %#v, %v", envelope, machineDocument, err)
	}
	if !strings.HasSuffix(string(bare), "\n") || !strings.HasSuffix(string(envelope), "\n") {
		t.Fatal("rendered documents are not newline terminated")
	}
}

func TestWarningFormattingContract(t *testing.T) {
	got := FormatWarnings([]Warning{
		{Code: "W_ONE", Message: "first"},
		{Code: "W_TWO", Path: "output.items", Message: "second"},
	})
	want := "W_ONE: first\nW_TWO at output.items: second\n"
	if got != want {
		t.Fatalf("warnings = %q, want %q", got, want)
	}
}

func TestHasJSONFlag(t *testing.T) {
	if !HasJSONFlag([]string{"--spec", "x", "--json"}) || HasJSONFlag([]string{"--spec", "x"}) {
		t.Fatal("JSON flag detection disagrees with CLI contract")
	}
}

func TestHasHelpFlag(t *testing.T) {
	if !HasHelpFlag([]string{"-h"}) || !HasHelpFlag([]string{"cmd", "--help"}) || HasHelpFlag([]string{"--json"}) {
		t.Fatal("help flag detection disagrees with CLI contract")
	}
}

func TestWriteFailureJSON(t *testing.T) {
	var out bytes.Buffer
	if err := WriteFailureJSON(&out, Error{Code: "E_TEST", Message: "boom", Path: "output.title"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "\n") {
		t.Fatalf("failure JSON is not newline terminated: %q", out.String())
	}
	var doc FailureEnvelope
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK || doc.Error.Code != "E_TEST" || doc.Error.Message != "boom" || doc.Error.Path != "output.title" {
		t.Fatalf("decoded failure = %#v", doc)
	}
}

func TestRunWithSignalChannel(t *testing.T) {
	if code := RunWithSignalChannel(make(chan os.Signal, 1), func(ctx context.Context) int {
		if ctx.Err() != nil {
			t.Fatalf("unexpected canceled context: %v", ctx.Err())
		}
		return ExitUsage
	}); code != ExitUsage {
		t.Fatalf("normal exit = %d, want %d", code, ExitUsage)
	}

	for _, tc := range []struct {
		name   string
		signal os.Signal
		want   int
	}{
		{name: "SIGINT", signal: os.Interrupt, want: ExitSIGINT},
		{name: "SIGTERM", signal: syscall.SIGTERM, want: ExitSIGTERM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			signals := make(chan os.Signal, 1)
			code := RunWithSignalChannel(signals, func(ctx context.Context) int {
				signals <- tc.signal
				<-ctx.Done()
				return ExitProcessing
			})
			if code != tc.want {
				t.Fatalf("signal exit = %d, want %d", code, tc.want)
			}
		})
	}
}
