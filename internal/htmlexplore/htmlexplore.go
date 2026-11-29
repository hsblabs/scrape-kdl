// Package htmlexplore provides noise-stripped DOM skeleton extraction and
// portable CSS selector probing backed by scrape-kdl's own DOM and selector
// engine. Both `scrape-kdl inspect`/`probe` and future MCP wrappers share it.
package htmlexplore

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/hsblabs/scrape-kdl/internal/dom"
)

const (
	DefaultMaxDepth  = 8
	DefaultMaxNodes  = 200
	DefaultMaxText   = 80
	DefaultProbeLim  = 10
	DefaultProbeText = 160
	DefaultProbeHTML = 240
)

var noiseElements = map[string]struct{}{
	"script":   {},
	"style":    {},
	"svg":      {},
	"noscript": {},
	"template": {},
}

var keptAttributes = map[string]struct{}{
	"href":       {},
	"src":        {},
	"name":       {},
	"type":       {},
	"role":       {},
	"aria-label": {},
	"title":      {},
	"alt":        {},
	"value":      {},
	"action":     {},
	"method":     {},
	"rel":        {},
	"lang":       {},
	"datetime":   {},
}

// InspectOptions configures DOM skeleton extraction.
type InspectOptions struct {
	Scope    string
	MaxDepth int // < 0 uses DefaultMaxDepth; 0 means unlimited
	MaxNodes int // < 0 uses DefaultMaxNodes; 0 means unlimited
	MaxText  int // < 0 uses DefaultMaxText; 0 means unlimited
}

// SkeletonNode is one lightweight element in a DOM skeleton tree.
type SkeletonNode struct {
	Tag             string            `json:"tag"`
	ID              string            `json:"id,omitempty"`
	Classes         []string          `json:"classes,omitempty"`
	Attrs           map[string]string `json:"attrs,omitempty"`
	Text            string            `json:"text,omitempty"`
	Children        []SkeletonNode    `json:"children,omitempty"`
	OmittedChildren int               `json:"omitted_children,omitempty"`
}

// Skeleton is the deterministic output of Inspect.
type Skeleton struct {
	Scope      string         `json:"scope,omitempty"`
	NodeCount  int            `json:"node_count"`
	TotalNodes int            `json:"total_nodes"`
	Truncated  bool           `json:"truncated"`
	Roots      []SkeletonNode `json:"roots"`
}

// Inspect parses html with scrape-kdl's portable DOM parser and returns a
// bounded, noise-stripped skeleton tree.
func Inspect(html string, opts InspectOptions) (*Skeleton, error) {
	maxDepth := opts.MaxDepth
	if maxDepth < 0 {
		maxDepth = DefaultMaxDepth
	}
	maxNodes := opts.MaxNodes
	if maxNodes < 0 {
		maxNodes = DefaultMaxNodes
	}
	maxText := opts.MaxText
	if maxText < 0 {
		maxText = DefaultMaxText
	}

	doc, err := dom.ParseHTML(strings.NewReader(html))
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}

	var startNodes []*dom.Node
	if opts.Scope != "" {
		sel, selErr := dom.ParseSelector(opts.Scope)
		if selErr != nil {
			return nil, fmt.Errorf("invalid --scope selector %q: %w", opts.Scope, selErr)
		}
		matched := dom.QueryLimit(doc, sel, 1)
		if len(matched) == 0 {
			return &Skeleton{
				Scope: opts.Scope,
				Roots: []SkeletonNode{},
			}, nil
		}
		startNodes = matched
	} else {
		bodySel, _ := dom.ParseSelector("body")
		if bodies := dom.QueryLimit(doc, bodySel, 1); len(bodies) == 1 {
			startNodes = bodies
		} else {
			startNodes = doc.ElementChildren()
		}
	}

	state := &inspectState{
		maxDepth: maxDepth,
		maxNodes: maxNodes,
		maxText:  maxText,
	}
	for _, n := range startNodes {
		state.countTotal(n)
	}

	roots := make([]SkeletonNode, 0, len(startNodes))
	for _, n := range startNodes {
		if isNoiseElement(n) {
			continue
		}
		node, ok := state.build(n, 0)
		if !ok {
			break
		}
		roots = append(roots, node)
	}

	return &Skeleton{
		Scope:      opts.Scope,
		NodeCount:  state.emitted,
		TotalNodes: state.total,
		Truncated:  state.truncated,
		Roots:      roots,
	}, nil
}

type inspectState struct {
	maxDepth  int
	maxNodes  int
	maxText   int
	emitted   int
	total     int
	truncated bool
}

func (s *inspectState) countTotal(n *dom.Node) {
	if n == nil || n.Type != dom.ElementNode || isNoiseElement(n) {
		return
	}
	s.total++
	for _, child := range n.Children {
		s.countTotal(child)
	}
}

func (s *inspectState) build(n *dom.Node, depth int) (SkeletonNode, bool) {
	if n == nil || n.Type != dom.ElementNode || isNoiseElement(n) {
		return SkeletonNode{}, false
	}
	if s.maxNodes > 0 && s.emitted >= s.maxNodes {
		s.truncated = true
		return SkeletonNode{}, false
	}
	s.emitted++

	out := SkeletonNode{
		Tag:     n.Tag,
		ID:      attrOrEmpty(n, "id"),
		Classes: splitClasses(attrOrEmpty(n, "class")),
		Attrs:   extractKeyAttrs(n, s.maxText),
		Text:    directTextSample(n, s.maxText),
	}

	var elementChildren []*dom.Node
	for _, child := range n.Children {
		if child.Type == dom.ElementNode && !isNoiseElement(child) {
			elementChildren = append(elementChildren, child)
		}
	}
	if len(elementChildren) == 0 {
		return out, true
	}

	if s.maxDepth > 0 && depth >= s.maxDepth {
		out.OmittedChildren = len(elementChildren)
		s.truncated = true
		return out, true
	}

	for index, child := range elementChildren {
		built, ok := s.build(child, depth+1)
		if !ok {
			out.OmittedChildren = len(elementChildren) - index
			break
		}
		out.Children = append(out.Children, built)
	}
	return out, true
}

// FormatSkeletonText renders a compact human-readable outline of s.
func FormatSkeletonText(s *Skeleton) string {
	var b strings.Builder
	var writeNode func(SkeletonNode, int)
	writeNode = func(n SkeletonNode, indent int) {
		b.WriteString(strings.Repeat("  ", indent))
		b.WriteString(n.Tag)
		if n.ID != "" {
			b.WriteByte('#')
			b.WriteString(n.ID)
		}
		for _, cls := range n.Classes {
			b.WriteByte('.')
			b.WriteString(cls)
		}
		if len(n.Attrs) > 0 {
			keys := make([]string, 0, len(n.Attrs))
			for k := range n.Attrs {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteString(" [")
			for i, k := range keys {
				if i > 0 {
					b.WriteByte(' ')
				}
				fmt.Fprintf(&b, "%s=%q", k, n.Attrs[k])
			}
			b.WriteByte(']')
		}
		if n.Text != "" {
			fmt.Fprintf(&b, " %q", n.Text)
		}
		b.WriteByte('\n')
		for _, child := range n.Children {
			writeNode(child, indent+1)
		}
		if n.OmittedChildren > 0 {
			b.WriteString(strings.Repeat("  ", indent+1))
			fmt.Fprintf(&b, "... (%d omitted)\n", n.OmittedChildren)
		}
	}
	for _, root := range s.Roots {
		writeNode(root, 0)
	}
	return b.String()
}

// ProbeOptions configures portable CSS selector probing against HTML.
type ProbeOptions struct {
	Selector string
	Scope    string
	Limit    int // < 0 uses DefaultProbeLim; 0 means unlimited
	MaxText  int // < 0 uses DefaultProbeText; 0 means unlimited
	MaxHTML  int // < 0 uses DefaultProbeHTML; 0 means unlimited
	Attrs    []string
}

// ProbeSample represents one matched element from Probe.
type ProbeSample struct {
	Index      int               `json:"index"`
	ScopeIndex *int              `json:"scope_index,omitempty"`
	Tag        string            `json:"tag"`
	ID         string            `json:"id,omitempty"`
	Classes    []string          `json:"classes,omitempty"`
	Text       string            `json:"text"`
	Attrs      map[string]string `json:"attrs,omitempty"`
	HTML       string            `json:"html"`
}

// ProbeResult is the deterministic output of Probe.
type ProbeResult struct {
	OK            bool          `json:"ok"`
	Selector      string        `json:"selector"`
	Scope         string        `json:"scope,omitempty"`
	Portable      bool          `json:"portable"`
	SelectorError string        `json:"selector_error,omitempty"`
	ScopeError    string        `json:"scope_error,omitempty"`
	ScopeMatches  *int          `json:"scope_matches,omitempty"`
	MatchCount    int           `json:"match_count"`
	Samples       []ProbeSample `json:"samples"`
}

// Probe parses html and evaluates opts.Selector (optionally scoped under
// opts.Scope) using scrape-kdl's portable CSS selector engine. Portable
// selector violations are reported in ProbeResult with Portable=false and
// OK=false rather than as an operational error.
func Probe(html string, opts ProbeOptions) (*ProbeResult, error) {
	limit := opts.Limit
	if limit < 0 {
		limit = DefaultProbeLim
	}
	maxText := opts.MaxText
	if maxText < 0 {
		maxText = DefaultProbeText
	}
	maxHTML := opts.MaxHTML
	if maxHTML < 0 {
		maxHTML = DefaultProbeHTML
	}

	result := &ProbeResult{
		OK:       false,
		Selector: opts.Selector,
		Scope:    opts.Scope,
		Portable: true,
		Samples:  []ProbeSample{},
	}

	var scopeSel dom.Selector
	if opts.Scope != "" {
		parsed, err := dom.ParseSelector(opts.Scope)
		if err != nil {
			result.Portable = false
			result.ScopeError = err.Error()
		} else {
			scopeSel = parsed
		}
	}

	sel, selErr := dom.ParseSelector(opts.Selector)
	if selErr != nil {
		result.Portable = false
		result.SelectorError = selErr.Error()
	}
	if !result.Portable {
		return result, nil
	}

	doc, err := dom.ParseHTML(strings.NewReader(html))
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}

	type matchedEntry struct {
		node       *dom.Node
		scopeIndex *int
	}
	var entries []matchedEntry
	if opts.Scope != "" {
		scopes := dom.QueryAll(doc, scopeSel)
		scopeCount := len(scopes)
		result.ScopeMatches = &scopeCount
		for idx, scopeNode := range scopes {
			scopeIdx := idx
			for _, matched := range dom.QueryAll(scopeNode, sel) {
				entries = append(entries, matchedEntry{node: matched, scopeIndex: &scopeIdx})
			}
		}
	} else {
		for _, matched := range dom.QueryAll(doc, sel) {
			entries = append(entries, matchedEntry{node: matched})
		}
	}

	result.OK = true
	result.MatchCount = len(entries)

	sampleCount := len(entries)
	if limit > 0 && sampleCount > limit {
		sampleCount = limit
	}
	samples := make([]ProbeSample, 0, sampleCount)
	for i := 0; i < sampleCount; i++ {
		entry := entries[i]
		samples = append(samples, ProbeSample{
			Index:      i,
			ScopeIndex: entry.scopeIndex,
			Tag:        entry.node.Tag,
			ID:         attrOrEmpty(entry.node, "id"),
			Classes:    splitClasses(attrOrEmpty(entry.node, "class")),
			Text:       truncateRunes(normalizeWhitespace(entry.node.TextContent()), maxText),
			Attrs:      extractProbeAttrs(entry.node, opts.Attrs, maxText),
			HTML:       truncateRunes(entry.node.InnerHTML(), maxHTML),
		})
	}
	result.Samples = samples
	return result, nil
}

func isNoiseElement(n *dom.Node) bool {
	if n == nil || n.Type != dom.ElementNode {
		return false
	}
	_, noise := noiseElements[n.Tag]
	return noise
}

func attrOrEmpty(n *dom.Node, name string) string {
	v, _ := n.Attr(name)
	return strings.TrimSpace(v)
}

func splitClasses(raw string) []string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func extractKeyAttrs(n *dom.Node, maxText int) map[string]string {
	if len(n.Attrs) == 0 {
		return nil
	}
	out := make(map[string]string)
	for name, value := range n.Attrs {
		if name == "id" || name == "class" {
			continue
		}
		_, keep := keptAttributes[name]
		if !keep && !strings.HasPrefix(name, "data-") {
			continue
		}
		out[name] = truncateRunes(strings.TrimSpace(value), maxText)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractProbeAttrs(n *dom.Node, requested []string, maxText int) map[string]string {
	if len(requested) > 0 {
		out := make(map[string]string, len(requested))
		for _, name := range requested {
			key := strings.ToLower(strings.TrimSpace(name))
			if key == "" {
				continue
			}
			if value, ok := n.Attr(key); ok {
				out[key] = truncateRunes(value, maxText)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return extractKeyAttrs(n, maxText)
}

func directTextSample(n *dom.Node, maxText int) string {
	var b strings.Builder
	for _, child := range n.Children {
		if child.Type == dom.TextNode {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(child.Data)
		}
	}
	return truncateRunes(normalizeWhitespace(b.String()), maxText)
}

func normalizeWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "..."
}
