package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/hsblabs/scrape-kdl/internal/catalogexport"
	"github.com/hsblabs/scrape-kdl/internal/htmlexplore"
	"github.com/hsblabs/scrape-kdl/internal/verifyoracle"
)

const (
	toolGetCatalog      = "get_catalog"
	toolInspectHTML     = "inspect_html"
	toolProbeSelector   = "probe_selector"
	toolVerifyExtractor = "verify_extractor"
)

func readOnlyAnnotations() *toolAnnotations {
	return &toolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: false,
		IdempotentHint:  true,
		OpenWorldHint:   false,
	}
}

func toolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        toolGetCatalog,
			Description: "Return the closed-world Scraping KDL built-in transforms, argument constraints, types, and language keywords for a language-version.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"languageVersion": map[string]any{
						"type":        "string",
						"description": "Scraping KDL language-version date identifier (defaults to the latest supported version, e.g. 2026-07-15).",
					},
				},
			},
		},
		{
			Name:        toolInspectHTML,
			Description: "Extract a bounded, noise-stripped DOM skeleton from local or inline HTML using scrape-kdl's own HTML parser.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"htmlPath": map[string]any{
						"type":        "string",
						"description": "Path to a local decoded HTML file. Provide exactly one of htmlPath or html.",
					},
					"html": map[string]any{
						"type":        "string",
						"description": "Inline HTML document text. Provide exactly one of htmlPath or html.",
					},
					"scope": map[string]any{
						"type":        "string",
						"description": "Optional portable CSS selector to root the skeleton.",
					},
					"maxDepth": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum tree depth (0 for unlimited; default 8).",
					},
					"maxNodes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum element nodes emitted (0 for unlimited; default 200).",
					},
					"maxText": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum runes per text or attribute sample (0 for unlimited; default 80).",
					},
				},
			},
		},
		{
			Name:        toolProbeSelector,
			Description: "Evaluate a CSS selector with scrape-kdl's portable selector engine against local or inline HTML and return portability status, match count, and sample values.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"selector"},
				"properties": map[string]any{
					"selector": map[string]any{
						"type":        "string",
						"description": "Portable CSS selector to evaluate.",
					},
					"htmlPath": map[string]any{
						"type":        "string",
						"description": "Path to a local decoded HTML file. Provide exactly one of htmlPath or html.",
					},
					"html": map[string]any{
						"type":        "string",
						"description": "Inline HTML document text. Provide exactly one of htmlPath or html.",
					},
					"scope": map[string]any{
						"type":        "string",
						"description": "Optional parent portable CSS selector (for example a collection row selector).",
					},
					"limit": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum matched samples returned (0 for unlimited; default 10).",
					},
					"maxText": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum runes per text or attribute sample (0 for unlimited; default 160).",
					},
					"maxHtml": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum runes per innerHTML sample (0 for unlimited; default 240).",
					},
					"attrs": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optional list of attribute names to include in each sample.",
					},
				},
			},
		},
		{
			Name:        toolVerifyExtractor,
			Description: "Run scrape-kdl's three-stage offline verification oracle (static validation, ExecuteSnapshot against HTML fixtures, and optional assertions) with zero network or browser activity.",
			Annotations: readOnlyAnnotations(),
			InputSchema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"kdlSource": map[string]any{
						"type":        "string",
						"description": "Inline Scraping KDL specification text. Provide exactly one of kdlSource or kdlPath.",
					},
					"kdlPath": map[string]any{
						"type":        "string",
						"description": "Path to a local .kdl specification file. Provide exactly one of kdlSource or kdlPath.",
					},
					"sourcePath": map[string]any{
						"type":        "string",
						"description": "Optional logical filename for kdlSource (defaults to extractor.kdl; also used to resolve relative imports).",
					},
					"htmlPaths": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Paths to local decoded HTML fixtures.",
					},
					"htmlFixtures": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type":                 "object",
							"additionalProperties": false,
							"required":             []string{"name", "html"},
							"properties": map[string]any{
								"name": map[string]any{"type": "string"},
								"html": map[string]any{"type": "string"},
							},
						},
						"description": "Inline named HTML fixtures.",
					},
					"assertions": map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"description":          "Optional Stage 3 property assertions checked against every fixture extraction result.",
						"properties": map[string]any{
							"disallow_partial":  map[string]any{"type": "boolean"},
							"disallow_warnings": map[string]any{"type": "boolean"},
							"non_null":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"non_empty":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"min_items":         map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer", "minimum": 0}},
							"equals":            map[string]any{"type": "object"},
							"contains":          map[string]any{"type": "object"},
						},
					},
					"previewItems": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum array items per preview (0 for unlimited; default 20).",
					},
					"previewChars": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Maximum string runes per preview (0 for unlimited; default 200).",
					},
				},
			},
		},
	}
}

type getCatalogArgs struct {
	LanguageVersion string `json:"languageVersion"`
}

type inspectHTMLArgs struct {
	HTMLPath *string `json:"htmlPath"`
	HTML     *string `json:"html"`
	Scope    string  `json:"scope"`
	MaxDepth *int    `json:"maxDepth"`
	MaxNodes *int    `json:"maxNodes"`
	MaxText  *int    `json:"maxText"`
}

type inspectHTMLResponse struct {
	OK       bool                  `json:"ok"`
	Skeleton *htmlexplore.Skeleton `json:"skeleton"`
	Outline  string                `json:"outline"`
}

type probeSelectorArgs struct {
	Selector string   `json:"selector"`
	HTMLPath *string  `json:"htmlPath"`
	HTML     *string  `json:"html"`
	Scope    string   `json:"scope"`
	Limit    *int     `json:"limit"`
	MaxText  *int     `json:"maxText"`
	MaxHTML  *int     `json:"maxHtml"`
	Attrs    []string `json:"attrs"`
}

type inlineFixtureArg struct {
	Name string `json:"name"`
	HTML string `json:"html"`
}

type verifyExtractorArgs struct {
	KDLSource    *string            `json:"kdlSource"`
	KDLPath      *string            `json:"kdlPath"`
	SourcePath   string             `json:"sourcePath"`
	HTMLPaths    []string           `json:"htmlPaths"`
	HTMLFixtures []inlineFixtureArg `json:"htmlFixtures"`
	Assertions   json.RawMessage    `json:"assertions"`
	PreviewItems *int               `json:"previewItems"`
	PreviewChars *int               `json:"previewChars"`
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) (*callToolResult, *jsonRPCError) {
	switch name {
	case toolGetCatalog:
		return s.handleGetCatalog(rawArgs), nil
	case toolInspectHTML:
		return s.handleInspectHTML(ctx, rawArgs), nil
	case toolProbeSelector:
		return s.handleProbeSelector(ctx, rawArgs), nil
	case toolVerifyExtractor:
		return s.handleVerifyExtractor(ctx, rawArgs), nil
	default:
		return nil, &jsonRPCError{
			Code:    codeInvalidParams,
			Message: fmt.Sprintf("unknown tool %q", name),
		}
	}
}

func (s *Server) handleGetCatalog(rawArgs json.RawMessage) *callToolResult {
	var args getCatalogArgs
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return toolErrorResult(err.Error())
	}
	doc, err := catalogexport.Export(args.LanguageVersion)
	if err != nil {
		return toolErrorResult(err.Error())
	}
	return s.toolJSONResult(doc)
}

func (s *Server) handleInspectHTML(ctx context.Context, rawArgs json.RawMessage) *callToolResult {
	var args inspectHTMLArgs
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return toolErrorResult(err.Error())
	}
	html, err := s.resolveSingleHTML(ctx, args.HTMLPath, args.HTML)
	if err != nil {
		return toolErrorResult(err.Error())
	}
	maxDepth, err := nonNegativeOrDefault(args.MaxDepth, htmlexplore.DefaultMaxDepth, "maxDepth")
	if err != nil {
		return toolErrorResult(err.Error())
	}
	maxNodes, err := nonNegativeOrDefault(args.MaxNodes, htmlexplore.DefaultMaxNodes, "maxNodes")
	if err != nil {
		return toolErrorResult(err.Error())
	}
	maxText, err := nonNegativeOrDefault(args.MaxText, htmlexplore.DefaultMaxText, "maxText")
	if err != nil {
		return toolErrorResult(err.Error())
	}

	skeleton, err := htmlexplore.Inspect(html, htmlexplore.InspectOptions{
		Scope:    args.Scope,
		MaxDepth: maxDepth,
		MaxNodes: maxNodes,
		MaxText:  maxText,
	})
	if err != nil {
		return toolErrorResult(err.Error())
	}
	return s.toolJSONResult(inspectHTMLResponse{
		OK:       true,
		Skeleton: skeleton,
		Outline:  htmlexplore.FormatSkeletonText(skeleton),
	})
}

func (s *Server) handleProbeSelector(ctx context.Context, rawArgs json.RawMessage) *callToolResult {
	var args probeSelectorArgs
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return toolErrorResult(err.Error())
	}
	if strings.TrimSpace(args.Selector) == "" {
		return toolErrorResult("selector is required and must be non-empty")
	}
	html, err := s.resolveSingleHTML(ctx, args.HTMLPath, args.HTML)
	if err != nil {
		return toolErrorResult(err.Error())
	}
	limit, err := nonNegativeOrDefault(args.Limit, htmlexplore.DefaultProbeLim, "limit")
	if err != nil {
		return toolErrorResult(err.Error())
	}
	maxText, err := nonNegativeOrDefault(args.MaxText, htmlexplore.DefaultProbeText, "maxText")
	if err != nil {
		return toolErrorResult(err.Error())
	}
	maxHTML, err := nonNegativeOrDefault(args.MaxHTML, htmlexplore.DefaultProbeHTML, "maxHtml")
	if err != nil {
		return toolErrorResult(err.Error())
	}

	result, err := htmlexplore.Probe(html, htmlexplore.ProbeOptions{
		Selector: args.Selector,
		Scope:    args.Scope,
		Limit:    limit,
		MaxText:  maxText,
		MaxHTML:  maxHTML,
		Attrs:    args.Attrs,
	})
	if err != nil {
		return toolErrorResult(err.Error())
	}
	return s.toolJSONResult(result)
}

func (s *Server) handleVerifyExtractor(ctx context.Context, rawArgs json.RawMessage) *callToolResult {
	var args verifyExtractorArgs
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return toolErrorResult(err.Error())
	}
	hasSource := args.KDLSource != nil
	hasPath := args.KDLPath != nil
	if hasSource == hasPath {
		return toolErrorResult("provide exactly one of kdlSource or kdlPath")
	}
	if len(args.HTMLPaths) == 0 && len(args.HTMLFixtures) == 0 {
		return toolErrorResult("verify_extractor requires at least one fixture in htmlPaths or htmlFixtures")
	}
	previewItems, err := nonNegativeOrDefault(args.PreviewItems, verifyoracle.DefaultPreviewItems, "previewItems")
	if err != nil {
		return toolErrorResult(err.Error())
	}
	previewChars, err := nonNegativeOrDefault(args.PreviewChars, verifyoracle.DefaultPreviewChars, "previewChars")
	if err != nil {
		return toolErrorResult(err.Error())
	}

	var assertions *verifyoracle.Assertions
	trimmedAssertions := bytes.TrimSpace(args.Assertions)
	if len(trimmedAssertions) > 0 && !bytes.Equal(trimmedAssertions, []byte("null")) {
		parsed, err := verifyoracle.DecodeAssertions(trimmedAssertions)
		if err != nil {
			return toolErrorResult(err.Error())
		}
		assertions = parsed
	}

	fixtures := make([]verifyoracle.Fixture, 0, len(args.HTMLPaths)+len(args.HTMLFixtures))
	for _, htmlPath := range args.HTMLPaths {
		data, readErr := s.files.readFile(ctx, htmlPath)
		if readErr != nil {
			return toolErrorResult(fmt.Sprintf("read HTML fixture %q: %v", htmlPath, readErr))
		}
		fixtures = append(fixtures, verifyoracle.Fixture{
			Name: htmlPath,
			HTML: string(data),
		})
	}
	for index, inline := range args.HTMLFixtures {
		name := strings.TrimSpace(inline.Name)
		if name == "" {
			return toolErrorResult(fmt.Sprintf("htmlFixtures[%d].name must be non-empty", index))
		}
		fixtures = append(fixtures, verifyoracle.Fixture{
			Name: name,
			HTML: inline.HTML,
		})
	}

	req := verifyoracle.Request{
		Fixtures:     fixtures,
		Assertions:   assertions,
		PreviewItems: previewItems,
		PreviewChars: previewChars,
		Loader:       s.files.readFile,
	}
	if hasSource {
		sourcePath := strings.TrimSpace(args.SourcePath)
		if sourcePath == "" {
			sourcePath = "extractor.kdl"
		}
		req.SourcePath = sourcePath
		req.SourceData = []byte(*args.KDLSource)
	} else {
		kdlPath := strings.TrimSpace(*args.KDLPath)
		if kdlPath == "" {
			return toolErrorResult("kdlPath must be non-empty")
		}
		data, readErr := s.files.readFile(ctx, kdlPath)
		if readErr != nil {
			return toolErrorResult(fmt.Sprintf("read KDL source %q: %v", kdlPath, readErr))
		}
		req.SourcePath = kdlPath
		req.SourceData = data
	}

	report, err := verifyoracle.Run(ctx, req)
	if err != nil {
		return toolErrorResult(err.Error())
	}
	return s.toolJSONResult(report)
}

func (s *Server) resolveSingleHTML(ctx context.Context, htmlPath, inlineHTML *string) (string, error) {
	hasPath := htmlPath != nil
	hasInline := inlineHTML != nil
	if hasPath == hasInline {
		return "", errors.New("provide exactly one of htmlPath or html")
	}
	if hasInline {
		return *inlineHTML, nil
	}
	data, err := s.files.readFile(ctx, *htmlPath)
	if err != nil {
		return "", fmt.Errorf("read HTML: %w", err)
	}
	return string(data), nil
}

func nonNegativeOrDefault(value *int, fallback int, name string) (int, error) {
	if value == nil {
		return fallback, nil
	}
	if *value < 0 {
		return 0, fmt.Errorf("%s must be non-negative", name)
	}
	return *value, nil
}

func decodeStrictArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("invalid arguments: trailing data")
		}
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

func (s *Server) toolJSONResult(payload any) *callToolResult {
	data, err := json.Marshal(payload)
	if err != nil {
		return toolErrorResult(fmt.Sprintf("marshal tool result: %v", err))
	}
	result := &callToolResult{
		Content: []textContent{
			{
				Type: "text",
				Text: string(data),
			},
		},
	}
	if supportsStructuredContent(s.protocolVersion) {
		result.StructuredContent = payload
	}
	return result
}

func toolErrorResult(message string) *callToolResult {
	return &callToolResult{
		Content: []textContent{
			{
				Type: "text",
				Text: message,
			},
		},
		IsError: true,
	}
}
