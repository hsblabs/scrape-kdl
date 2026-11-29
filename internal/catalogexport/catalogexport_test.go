package catalogexport

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hsblabs/scrape-kdl/authoring"
)

func TestExportMatchesAuthoringBuiltinCatalogExactly(t *testing.T) {
	wantCatalog, err := authoring.BuiltinCatalog("2026-07-15")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Export("2026-07-15")
	if err != nil {
		t.Fatal(err)
	}
	if doc.LanguageVersion != wantCatalog.LanguageVersion {
		t.Fatalf("LanguageVersion = %q, want %q", doc.LanguageVersion, wantCatalog.LanguageVersion)
	}
	gotBytes, err := json.Marshal(doc.Builtins)
	if err != nil {
		t.Fatal(err)
	}
	wantBytes, err := json.Marshal(wantCatalog.Builtins)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("exported builtins differ from authoring.BuiltinCatalog:\ngot:  %s\nwant: %s", gotBytes, wantBytes)
	}

	defaultDoc, err := Export("")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(defaultDoc, doc) {
		t.Fatalf("default export does not match explicit 2026-07-15 export")
	}
	if len(doc.Language.WorkflowSteps) != 7 || len(doc.Language.PrimitiveTypes) != 16 {
		t.Fatalf("unexpected language summary: %#v", doc.Language)
	}
}

func TestExportRejectsUnsupportedLanguageVersion(t *testing.T) {
	if _, err := Export("1999-01-01"); err == nil {
		t.Fatal("expected error for unsupported language version")
	}
}
