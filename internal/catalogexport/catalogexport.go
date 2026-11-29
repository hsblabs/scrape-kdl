// Package catalogexport exports the closed-world Scraping KDL built-in catalog
// and language vocabulary for a given language-version as deterministic JSON.
// Both `scrape-kdl catalog` and future authoring/MCP wrappers share this source
// of truth so LLMs never invent unsupported built-ins, arguments, or keywords.
package catalogexport

import (
	"fmt"

	"github.com/hsblabs/scrape-kdl/authoring"
	"github.com/hsblabs/scrape-kdl/internal/compatibility"
)

// LanguageSummary lists the closed-world keywords, policies, and types
// recognized by Scraping KDL for the selected language-version.
type LanguageSummary struct {
	DocumentKinds      []string `json:"documentKinds"`
	FetchModes         []string `json:"fetchModes"`
	SessionPolicies    []string `json:"sessionPolicies"`
	MatchModes         []string `json:"matchModes"`
	ValueKinds         []string `json:"valueKinds"`
	EvaluateJSScopes   []string `json:"evaluateJSScopes"`
	OnErrorPolicies    []string `json:"onErrorPolicies"`
	OnRowErrorPolicies []string `json:"onRowErrorPolicies"`
	WorkflowSteps      []string `json:"workflowSteps"`
	WaitForStates      []string `json:"waitForStates"`
	InputTypes         []string `json:"inputTypes"`
	PrimitiveTypes     []string `json:"primitiveTypes"`
}

// Document is the machine-readable closed-world catalog for one language-version.
type Document struct {
	LanguageVersion           string                        `json:"languageVersion"`
	SupportedLanguageVersions []string                      `json:"supportedLanguageVersions"`
	SupportedIRVersions       []string                      `json:"supportedIRVersions"`
	Builtins                  []authoring.BuiltinDefinition `json:"builtins"`
	Language                  LanguageSummary               `json:"language"`
}

// DefaultLanguageVersion returns the latest supported built-in catalog version.
func DefaultLanguageVersion() string {
	versions := authoring.SupportedBuiltinCatalogVersions()
	return versions[len(versions)-1]
}

// Export builds the closed-world catalog document for languageVersion. When
// languageVersion is empty, DefaultLanguageVersion() is used.
func Export(languageVersion string) (*Document, error) {
	if languageVersion == "" {
		languageVersion = DefaultLanguageVersion()
	}
	catalog, err := authoring.BuiltinCatalog(languageVersion)
	if err != nil {
		return nil, err
	}
	summary, ok := languageSummaryFor(catalog.LanguageVersion)
	if !ok {
		return nil, fmt.Errorf("catalogexport: unsupported language summary version %q", catalog.LanguageVersion)
	}
	return &Document{
		LanguageVersion:           catalog.LanguageVersion,
		SupportedLanguageVersions: compatibility.SupportedLanguageVersions(),
		SupportedIRVersions:       compatibility.SupportedIRVersions(),
		Builtins:                  catalog.Builtins,
		Language:                  summary,
	}, nil
}

func languageSummaryFor(languageVersion string) (LanguageSummary, bool) {
	if languageVersion != "2026-07-15" {
		return LanguageSummary{}, false
	}
	return LanguageSummary{
		DocumentKinds:      []string{"extractor", "transforms"},
		FetchModes:         []string{"http", "browser"},
		SessionPolicies:    []string{"none", "optional", "required"},
		MatchModes:         []string{"one", "first"},
		ValueKinds:         []string{"text", "html", "attr"},
		EvaluateJSScopes:   []string{"document", "current"},
		OnErrorPolicies:    []string{"fail", "null", "warn", "default"},
		OnRowErrorPolicies: []string{"fail", "skip"},
		WorkflowSteps: []string{
			"wait-for",
			"click",
			"fill",
			"press",
			"scroll",
			"wait-for-network-idle",
			"evaluate-js",
		},
		WaitForStates: []string{"attached", "visible", "hidden", "detached"},
		InputTypes:    []string{"string", "bool", "int", "float"},
		PrimitiveTypes: []string{
			"bool",
			"f32",
			"f64",
			"float",
			"i16",
			"i32",
			"i64",
			"i8",
			"int",
			"object",
			"string",
			"u16",
			"u32",
			"u64",
			"u8",
			"unknown",
		},
	}, true
}
