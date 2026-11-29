// Package verifyoracle implements the three-stage Scraping KDL verification
// oracle shared by the CLI (scrape-kdl verify) and future authoring wrappers:
//
//  1. Static verification: KDL syntax, imports, types, transforms, portable
//     CSS selectors, RE2 profiles, and execution-plan preparation.
//  2. Snapshot execution: ExecuteSnapshot across one or more supplied HTML
//     documents with zero network or browser activity.
//  3. Property assertions: optional lightweight invariants evaluated against
//     each fixture's full extraction result.
package verifyoracle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hsblabs/scrape-kdl/internal/clisupport"
	"github.com/hsblabs/scrape-kdl/internal/compiler"
	"github.com/hsblabs/scrape-kdl/internal/diagnostic"
	"github.com/hsblabs/scrape-kdl/internal/executor"
	"github.com/hsblabs/scrape-kdl/internal/ir"
)

const (
	DefaultPreviewItems = 20
	DefaultPreviewChars = 200
)

// Fixture is one decoded HTML document supplied to Stage 2.
type Fixture struct {
	Name string
	HTML string
}

// Assertions defines optional Stage 3 property checks applied to every fixture
// that succeeds in Stage 2.
type Assertions struct {
	DisallowPartial  bool           `json:"disallow_partial,omitempty"`
	DisallowWarnings bool           `json:"disallow_warnings,omitempty"`
	NonNull          []string       `json:"non_null,omitempty"`
	NonEmpty         []string       `json:"non_empty,omitempty"`
	MinItems         map[string]int `json:"min_items,omitempty"`
	Equals           map[string]any `json:"equals,omitempty"`
	Contains         map[string]any `json:"contains,omitempty"`
}

// Request configures one three-stage verification run.
type Request struct {
	SourcePath   string
	SourceData   []byte
	Loader       compiler.SourceLoader
	Fixtures     []Fixture
	Assertions   *Assertions
	PreviewItems int // < 0 uses DefaultPreviewItems; 0 means unlimited
	PreviewChars int // < 0 uses DefaultPreviewChars; 0 means unlimited
}

// AssertionFailure records one failed Stage 3 property check.
type AssertionFailure struct {
	Kind    string `json:"kind"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// FixtureReport captures the Stage 2 and Stage 3 outcome for one HTML fixture.
type FixtureReport struct {
	Name           string             `json:"name"`
	OK             bool               `json:"ok"`
	ExecutionError *clisupport.Error  `json:"execution_error,omitempty"`
	Warnings       []executor.Warning `json:"warnings"`
	Partial        bool               `json:"partial"`
	Preview        map[string]any     `json:"preview,omitempty"`
	Assertions     []AssertionFailure `json:"assertions"`
}

// Report is the deterministic machine-readable output of the verification oracle.
type Report struct {
	OK          bool            `json:"ok"`
	Stage       string          `json:"stage"`
	Source      string          `json:"source"`
	Diagnostics diagnostic.List `json:"diagnostics"`
	Fixtures    []FixtureReport `json:"fixtures"`
}

// DecodeAssertions parses one strict JSON Assertions document, rejecting
// unknown fields, trailing values, and invalid constraints.
func DecodeAssertions(data []byte) (*Assertions, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var parsed Assertions
	if err := decoder.Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode assertions JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("decode assertions JSON: multiple values")
		}
		return nil, fmt.Errorf("decode assertions JSON: %w", err)
	}
	if err := parsed.Validate(); err != nil {
		return nil, err
	}
	return &parsed, nil
}

// Validate checks assertion paths and numeric bounds before execution.
func (a *Assertions) Validate() error {
	if a == nil {
		return nil
	}
	for _, path := range a.NonNull {
		if strings.TrimSpace(path) == "" {
			return errors.New("assertions.non_null path must be non-empty")
		}
	}
	for _, path := range a.NonEmpty {
		if strings.TrimSpace(path) == "" {
			return errors.New("assertions.non_empty path must be non-empty")
		}
	}
	for path, min := range a.MinItems {
		if strings.TrimSpace(path) == "" {
			return errors.New("assertions.min_items path must be non-empty")
		}
		if min < 0 {
			return fmt.Errorf("assertions.min_items[%q] must be non-negative", path)
		}
	}
	for path := range a.Equals {
		if strings.TrimSpace(path) == "" {
			return errors.New("assertions.equals path must be non-empty")
		}
	}
	for path := range a.Contains {
		if strings.TrimSpace(path) == "" {
			return errors.New("assertions.contains path must be non-empty")
		}
	}
	return nil
}

// Run executes Stages 1, 2, and 3 and returns a deterministic Report.
// Operational failures (context cancellation, source I/O errors) are returned
// as an error; document diagnostics, snapshot execution errors, and assertion
// failures are captured in Report with OK=false.
func Run(ctx context.Context, req Request) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := req.Assertions.Validate(); err != nil {
		return nil, err
	}
	previewItems := req.PreviewItems
	if previewItems < 0 {
		previewItems = DefaultPreviewItems
	}
	previewChars := req.PreviewChars
	if previewChars < 0 {
		previewChars = DefaultPreviewChars
	}

	// Stage 1: static compilation and execution-plan preflight.
	var (
		program     *ir.Extractor
		diagnostics diagnostic.List
		err         error
	)
	if req.SourceData != nil {
		sourceName := req.SourcePath
		if sourceName == "" {
			sourceName = "<stdin>"
		}
		program, diagnostics, err = compiler.CompileSource(ctx, sourceName, req.SourceData, req.Loader)
	} else {
		program, diagnostics, err = compiler.CompileFileContext(ctx, req.SourcePath)
	}
	if err != nil {
		return nil, err
	}
	diagnostics = nonNilSortedDiagnostics(diagnostics)

	report := &Report{
		OK:          false,
		Stage:       "static",
		Source:      req.SourcePath,
		Diagnostics: diagnostics,
		Fixtures:    []FixtureReport{},
	}
	if diagnostics.HasErrors() || program == nil {
		return report, nil
	}

	prepared, err := executor.Prepare(program)
	if err != nil {
		report.Diagnostics = append(report.Diagnostics, diagnostic.Diagnostic{
			Code:     "E_IR_INVALID",
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
		}).Sorted()
		return report, nil
	}

	// Stage 2 & Stage 3: ExecuteSnapshot and property checks per fixture.
	anySnapshotError := false
	anyAssertionError := false
	fixtures := make([]FixtureReport, 0, len(req.Fixtures))
	for _, fixture := range req.Fixtures {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fr := FixtureReport{
			Name:       fixture.Name,
			OK:         true,
			Warnings:   []executor.Warning{},
			Assertions: []AssertionFailure{},
		}
		result, execErr := prepared.ExecuteSnapshot(ctx, fixture.HTML, executor.Options{})
		if execErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			fr.OK = false
			fr.ExecutionError = toCLIError(execErr)
			anySnapshotError = true
			fixtures = append(fixtures, fr)
			continue
		}
		if len(result.Warnings) > 0 {
			fr.Warnings = append([]executor.Warning(nil), result.Warnings...)
		}
		fr.Partial = result.Partial
		fr.Preview = buildPreviewMap(result.Value, previewItems, previewChars)

		failures := evaluateAssertions(result, req.Assertions)
		if len(failures) > 0 {
			fr.OK = false
			fr.Assertions = failures
			anyAssertionError = true
		}
		fixtures = append(fixtures, fr)
	}

	report.Fixtures = fixtures
	switch {
	case anySnapshotError:
		report.Stage = "snapshot"
		report.OK = false
	case anyAssertionError:
		report.Stage = "assertions"
		report.OK = false
	default:
		report.Stage = "passed"
		report.OK = true
	}
	return report, nil
}

func nonNilSortedDiagnostics(items diagnostic.List) diagnostic.List {
	if len(items) == 0 {
		return diagnostic.List{}
	}
	return items.Sorted()
}

func toCLIError(err error) *clisupport.Error {
	var execution *executor.ExecutionError
	if errors.As(err, &execution) {
		return &clisupport.Error{
			Code:    execution.Code,
			Message: execution.Message,
			Path:    execution.Path,
		}
	}
	return &clisupport.Error{Message: err.Error()}
}

func evaluateAssertions(result *executor.Result, a *Assertions) []AssertionFailure {
	if a == nil {
		return nil
	}
	var failures []AssertionFailure
	if a.DisallowPartial && result.Partial {
		failures = append(failures, AssertionFailure{
			Kind:    "disallow_partial",
			Message: "extraction returned a partial result",
		})
	}
	if a.DisallowWarnings && len(result.Warnings) > 0 {
		failures = append(failures, AssertionFailure{
			Kind:    "disallow_warnings",
			Message: fmt.Sprintf("extraction emitted %d warning(s)", len(result.Warnings)),
		})
	}

	nonNull := sortedStrings(a.NonNull)
	for _, path := range nonNull {
		value, found := resolvePath(result.Value, path)
		if !found || value == nil {
			failures = append(failures, AssertionFailure{
				Kind:    "non_null",
				Path:    path,
				Message: "expected non-null value",
			})
		}
	}

	nonEmpty := sortedStrings(a.NonEmpty)
	for _, path := range nonEmpty {
		value, found := resolvePath(result.Value, path)
		if !found || isEmptyValue(value) {
			failures = append(failures, AssertionFailure{
				Kind:    "non_empty",
				Path:    path,
				Message: "expected non-empty value",
			})
		}
	}

	for _, path := range sortedMapKeys(a.MinItems) {
		min := a.MinItems[path]
		value, found := resolvePath(result.Value, path)
		if !found {
			failures = append(failures, AssertionFailure{
				Kind:    "min_items",
				Path:    path,
				Message: fmt.Sprintf("path not found (expected at least %d item(s))", min),
			})
			continue
		}
		items, ok := asSlice(value)
		if !ok {
			failures = append(failures, AssertionFailure{
				Kind:    "min_items",
				Path:    path,
				Message: fmt.Sprintf("expected array with at least %d item(s), got %T", min, value),
			})
			continue
		}
		if len(items) < min {
			failures = append(failures, AssertionFailure{
				Kind:    "min_items",
				Path:    path,
				Message: fmt.Sprintf("got %d item(s), expected at least %d", len(items), min),
			})
		}
	}

	for _, path := range sortedMapKeys(a.Equals) {
		expected := a.Equals[path]
		value, found := resolvePath(result.Value, path)
		if !found {
			failures = append(failures, AssertionFailure{
				Kind:    "equals",
				Path:    path,
				Message: fmt.Sprintf("path not found (expected %s)", formatJSONValue(expected)),
			})
			continue
		}
		if !jsonValuesEqual(value, expected) {
			failures = append(failures, AssertionFailure{
				Kind:    "equals",
				Path:    path,
				Message: fmt.Sprintf("got %s, expected %s", formatJSONValue(value), formatJSONValue(expected)),
			})
		}
	}

	for _, path := range sortedMapKeys(a.Contains) {
		expected := a.Contains[path]
		value, found := resolvePath(result.Value, path)
		if !found {
			failures = append(failures, AssertionFailure{
				Kind:    "contains",
				Path:    path,
				Message: fmt.Sprintf("path not found (expected to contain %s)", formatJSONValue(expected)),
			})
			continue
		}
		if !jsonValueContains(value, expected) {
			failures = append(failures, AssertionFailure{
				Kind:    "contains",
				Path:    path,
				Message: fmt.Sprintf("value %s does not contain %s", formatJSONValue(value), formatJSONValue(expected)),
			})
		}
	}

	return failures
}

func resolvePath(root map[string]any, dotted string) (any, bool) {
	if root == nil {
		return nil, false
	}
	segments := strings.Split(dotted, ".")
	var current any = root
	for _, segment := range segments {
		if segment == "" {
			return nil, false
		}
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[segment]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, false
			}
			current = typed[index]
		case []map[string]any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, false
			}
			current = typed[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func isEmptyValue(value any) bool {
	if value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case []map[string]any:
		return len(typed) == 0
	case []string:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func asSlice(value any) ([]any, bool) {
	switch typed := value.(type) {
	case []any:
		return typed, true
	case []map[string]any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out, true
	case []string:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out, true
	default:
		return nil, false
	}
}

func normalizeJSONValue(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return value
	}
	return out
}

func jsonValuesEqual(actual, expected any) bool {
	return deepEqualNormalized(normalizeJSONValue(actual), normalizeJSONValue(expected))
}

func deepEqualNormalized(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch left := a.(type) {
	case bool:
		right, ok := b.(bool)
		return ok && left == right
	case float64:
		right, ok := b.(float64)
		return ok && !math.IsNaN(left) && !math.IsNaN(right) && left == right
	case string:
		right, ok := b.(string)
		return ok && left == right
	case []any:
		right, ok := b.([]any)
		if !ok || len(left) != len(right) {
			return false
		}
		for i := range left {
			if !deepEqualNormalized(left[i], right[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		right, ok := b.(map[string]any)
		if !ok || len(left) != len(right) {
			return false
		}
		for key, lv := range left {
			rv, exists := right[key]
			if !exists || !deepEqualNormalized(lv, rv) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func jsonValueContains(actual, expected any) bool {
	return containsNormalized(normalizeJSONValue(actual), normalizeJSONValue(expected))
}

func containsNormalized(actual, expected any) bool {
	if expected == nil {
		return actual == nil
	}
	switch exp := expected.(type) {
	case string:
		act, ok := actual.(string)
		return ok && strings.Contains(act, exp)
	case map[string]any:
		act, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		for key, wantVal := range exp {
			gotVal, exists := act[key]
			if !exists || !containsNormalized(gotVal, wantVal) {
				return false
			}
		}
		return true
	case []any:
		act, ok := actual.([]any)
		if !ok {
			return false
		}
		for _, wantItem := range exp {
			matched := false
			for _, gotItem := range act {
				if containsNormalized(gotItem, wantItem) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		return true
	default:
		return deepEqualNormalized(actual, expected)
	}
}

func buildPreviewMap(value map[string]any, maxItems, maxChars int) map[string]any {
	if value == nil {
		return nil
	}
	out := make(map[string]any, len(value))
	for key, v := range value {
		out[key] = buildPreviewValue(v, maxItems, maxChars)
	}
	return out
}

func buildPreviewValue(value any, maxItems, maxChars int) any {
	switch typed := value.(type) {
	case string:
		if maxChars > 0 && utf8.RuneCountInString(typed) > maxChars {
			runes := []rune(typed)
			return string(runes[:maxChars]) + "..."
		}
		return typed
	case map[string]any:
		return buildPreviewMap(typed, maxItems, maxChars)
	case []any:
		limit := len(typed)
		if maxItems > 0 && limit > maxItems {
			limit = maxItems
		}
		out := make([]any, limit)
		for i := 0; i < limit; i++ {
			out[i] = buildPreviewValue(typed[i], maxItems, maxChars)
		}
		return out
	case []map[string]any:
		limit := len(typed)
		if maxItems > 0 && limit > maxItems {
			limit = maxItems
		}
		out := make([]any, limit)
		for i := 0; i < limit; i++ {
			out[i] = buildPreviewMap(typed[i], maxItems, maxChars)
		}
		return out
	case []string:
		limit := len(typed)
		if maxItems > 0 && limit > maxItems {
			limit = maxItems
		}
		out := make([]any, limit)
		for i := 0; i < limit; i++ {
			out[i] = buildPreviewValue(typed[i], maxItems, maxChars)
		}
		return out
	default:
		return value
	}
}

func formatJSONValue(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(data)
}

func sortedStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func sortedMapKeys[V any](m map[string]V) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
