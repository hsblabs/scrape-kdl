package verifyoracle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoPath(t *testing.T, parts ...string) string {
	t.Helper()
	all := append([]string{"..", ".."}, parts...)
	path, err := filepath.Abs(filepath.Join(all...))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunStage1StaticFailureStopsBeforeSnapshot(t *testing.T) {
	report, err := Run(context.Background(), Request{
		SourcePath: repoPath(t, "fixtures", "invalid", "http-js.kdl"),
		Fixtures: []Fixture{
			{Name: "page.html", HTML: "<html><body><h1>ignored</h1></body></html>"},
		},
		PreviewItems: -1,
		PreviewChars: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.Stage != "static" {
		t.Fatalf("report = %#v, want ok=false stage=static", report)
	}
	if !report.Diagnostics.HasErrors() {
		t.Fatalf("expected error diagnostics, got %#v", report.Diagnostics)
	}
	if len(report.Fixtures) != 0 {
		t.Fatalf("Stage 2 ran despite Stage 1 failure: %#v", report.Fixtures)
	}
}

func TestRunStage2RejectsNonPortableBrowserWorkflow(t *testing.T) {
	htmlBytes, err := os.ReadFile(repoPath(t, "fixtures", "html", "rod-browser-e2e.html"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Run(context.Background(), Request{
		SourcePath: repoPath(t, "fixtures", "valid", "rod-browser-e2e.kdl"),
		Fixtures: []Fixture{
			{Name: "rod-browser-e2e.html", HTML: string(htmlBytes)},
		},
		PreviewItems: -1,
		PreviewChars: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.Stage != "snapshot" {
		t.Fatalf("report = %#v, want ok=false stage=snapshot", report)
	}
	if len(report.Fixtures) != 1 || report.Fixtures[0].OK || report.Fixtures[0].ExecutionError == nil {
		t.Fatalf("fixture = %#v", report.Fixtures)
	}
	if report.Fixtures[0].ExecutionError.Code != "E_SNAPSHOT_UNSUPPORTED" {
		t.Fatalf("error code = %q, want E_SNAPSHOT_UNSUPPORTED", report.Fixtures[0].ExecutionError.Code)
	}
}

func TestRunAllThreeStagesAcrossMultipleFixtures(t *testing.T) {
	htmlBytes, err := os.ReadFile(repoPath(t, "fixtures", "html", "basic-http.html"))
	if err != nil {
		t.Fatal(err)
	}
	secondHTML := `<!doctype html><html><body><h1>Second   Page</h1><ul class="items"><li><a href="/10"><span class="value">10</span></a></li><li><a href="/20"><span class="value">20</span></a></li></ul></body></html>`

	report, err := Run(context.Background(), Request{
		SourcePath: repoPath(t, "fixtures", "valid", "basic-http.kdl"),
		Fixtures: []Fixture{
			{Name: "basic-http.html", HTML: string(htmlBytes)},
			{Name: "second.html", HTML: secondHTML},
		},
		Assertions: &Assertions{
			DisallowPartial:  true,
			DisallowWarnings: true,
			NonNull:          []string{"title", "items.0.href"},
			NonEmpty:         []string{"title", "items"},
			MinItems:         map[string]int{"items": 2},
		},
		PreviewItems: -1,
		PreviewChars: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Stage != "passed" {
		t.Fatalf("report = %#v, want ok=true stage=passed", report)
	}
	if len(report.Fixtures) != 2 || !report.Fixtures[0].OK || !report.Fixtures[1].OK {
		t.Fatalf("fixtures = %#v", report.Fixtures)
	}
}

func TestRunStage3AssertionsSupportNumericEqualityPartialContainsAndUntruncatedChecks(t *testing.T) {
	longTitle := strings.Repeat("A", 50) + "MARKER" + strings.Repeat("B", 50)
	html := `<!doctype html><html><body><h1>` + longTitle + `</h1><ul class="items">
		<li><a href="/1"><span class="value">1</span></a></li>
		<li><a href="/2"><span class="value">2</span></a></li>
		<li><a href="/3"><span class="value">3</span></a></li>
	</ul></body></html>`

	passReport, err := Run(context.Background(), Request{
		SourcePath: repoPath(t, "fixtures", "valid", "basic-http.kdl"),
		Fixtures:   []Fixture{{Name: "long.html", HTML: html}},
		Assertions: &Assertions{
			MinItems: map[string]int{"items": 3},
			Equals:   map[string]any{"items.0.value": float64(1), "items.2.href": "/3"},
			Contains: map[string]any{
				"title":   "MARKER",
				"items.1": map[string]any{"href": "/2"},
				"items":   []any{map[string]any{"value": float64(3)}},
			},
		},
		PreviewItems: 1,
		PreviewChars: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !passReport.OK || passReport.Stage != "passed" {
		t.Fatalf("expected full assertions to pass despite truncated preview: %#v", passReport)
	}
	previewTitle, _ := passReport.Fixtures[0].Preview["title"].(string)
	if !strings.HasSuffix(previewTitle, "...") || len([]rune(previewTitle)) != 13 {
		t.Fatalf("preview title not truncated as configured: %q", previewTitle)
	}
	previewItems, _ := passReport.Fixtures[0].Preview["items"].([]any)
	if len(previewItems) != 1 {
		t.Fatalf("preview items len = %d, want 1", len(previewItems))
	}

	failReport, err := Run(context.Background(), Request{
		SourcePath: repoPath(t, "fixtures", "valid", "basic-http.kdl"),
		Fixtures:   []Fixture{{Name: "long.html", HTML: html}},
		Assertions: &Assertions{
			MinItems: map[string]int{"items": 4},
			Equals:   map[string]any{"items.0.value": float64(99)},
			Contains: map[string]any{"title": "ABSENT"},
			NonNull:  []string{"missing_field"},
		},
		PreviewItems: -1,
		PreviewChars: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if failReport.OK || failReport.Stage != "assertions" {
		t.Fatalf("failReport = %#v, want ok=false stage=assertions", failReport)
	}
	if got := len(failReport.Fixtures[0].Assertions); got != 4 {
		t.Fatalf("assertion failures = %d (%#v), want 4", got, failReport.Fixtures[0].Assertions)
	}
}

func TestRunStage3DisallowPartialAndWarnings(t *testing.T) {
	htmlBytes, err := os.ReadFile(repoPath(t, "examples", "partial-result", "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Run(context.Background(), Request{
		SourcePath: repoPath(t, "examples", "partial-result", "extractor.kdl"),
		Fixtures:   []Fixture{{Name: "page.html", HTML: string(htmlBytes)}},
		Assertions: &Assertions{
			DisallowPartial:  true,
			DisallowWarnings: true,
		},
		PreviewItems: -1,
		PreviewChars: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.Stage != "assertions" {
		t.Fatalf("report = %#v, want ok=false stage=assertions", report)
	}
	if !report.Fixtures[0].Partial || len(report.Fixtures[0].Warnings) == 0 {
		t.Fatalf("expected partial and warnings on fixture: %#v", report.Fixtures[0])
	}
	if len(report.Fixtures[0].Assertions) != 2 {
		t.Fatalf("expected 2 assertion failures, got %#v", report.Fixtures[0].Assertions)
	}
}

func TestDecodeAssertionsStrictValidation(t *testing.T) {
	parsed, err := DecodeAssertions([]byte(`{"disallow_partial":true,"min_items":{"items":1},"equals":{"title":"ok"}}`))
	if err != nil || !parsed.DisallowPartial || parsed.MinItems["items"] != 1 {
		t.Fatalf("DecodeAssertions valid = %#v, %v", parsed, err)
	}
	for _, invalid := range []string{
		`{"unknown_field":true}`,
		`{"min_items":{"items":-1}}`,
		`{"non_null":[""]}`,
		`{}{}`,
	} {
		if _, err := DecodeAssertions([]byte(invalid)); err == nil {
			t.Fatalf("DecodeAssertions(%q) unexpectedly succeeded", invalid)
		}
	}
}
