package htmlexplore

import (
	"strings"
	"testing"
)

const sampleHTML = `<!doctype html>
<html>
  <head>
    <title>Ignored Head</title>
    <style>.a { color: red; }</style>
  </head>
  <body>
    <script>window.secret = 1;</script>
    <svg><path d="M0 0"/></svg>
    <main id="app" class="container wide" style="margin:0" data-page="list">
      <h1>  Scraping   KDL   Explorer  </h1>
      <ul class="items">
        <li data-id="1"><a href="/item/1" onclick="alert(1)"><span class="label">First</span></a></li>
        <li data-id="2"><a href="/item/2"><span class="label">Second</span></a></li>
        <li data-id="3"><a href="/item/3"><span class="label">Third</span></a></li>
      </ul>
    </main>
  </body>
</html>`

func TestInspectStripsNoiseAndRespectsBounds(t *testing.T) {
	skeleton, err := Inspect(sampleHTML, InspectOptions{
		MaxDepth: -1,
		MaxNodes: -1,
		MaxText:  -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if skeleton.Truncated || len(skeleton.Roots) != 1 || skeleton.Roots[0].Tag != "body" {
		t.Fatalf("skeleton = %#v", skeleton)
	}
	text := FormatSkeletonText(skeleton)
	for _, forbidden := range []string{"script", "svg", "style=", "onclick="} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("skeleton leaked noise %q:\n%s", forbidden, text)
		}
	}
	for _, required := range []string{`main#app.container.wide [data-page="list"]`, `h1 "Scraping KDL Explorer"`, `a [href="/item/1"]`} {
		if !strings.Contains(text, required) {
			t.Fatalf("skeleton missing %q:\n%s", required, text)
		}
	}

	shallow, err := Inspect(sampleHTML, InspectOptions{MaxDepth: 1, MaxNodes: -1, MaxText: -1})
	if err != nil {
		t.Fatal(err)
	}
	if !shallow.Truncated || shallow.Roots[0].Children[0].OmittedChildren != 2 {
		t.Fatalf("shallow skeleton = %#v", shallow)
	}

	capped, err := Inspect(sampleHTML, InspectOptions{MaxDepth: -1, MaxNodes: 3, MaxText: 8})
	if err != nil {
		t.Fatal(err)
	}
	if !capped.Truncated || capped.NodeCount != 3 || capped.TotalNodes <= 3 {
		t.Fatalf("capped skeleton = %#v", capped)
	}
}

func TestInspectWithScope(t *testing.T) {
	skeleton, err := Inspect(sampleHTML, InspectOptions{
		Scope:    "ul.items",
		MaxDepth: -1,
		MaxNodes: -1,
		MaxText:  -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skeleton.Roots) != 1 || skeleton.Roots[0].Tag != "ul" || len(skeleton.Roots[0].Children) != 3 {
		t.Fatalf("scoped skeleton = %#v", skeleton)
	}
}

func TestProbeMatchesPortableSelectorAndScope(t *testing.T) {
	result, err := Probe(sampleHTML, ProbeOptions{
		Selector: "ul.items > li > a",
		Limit:    2,
		MaxText:  -1,
		MaxHTML:  -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || !result.Portable || result.MatchCount != 3 || len(result.Samples) != 2 {
		t.Fatalf("probe result = %#v", result)
	}
	if result.Samples[0].Text != "First" || result.Samples[0].Attrs["href"] != "/item/1" || !strings.Contains(result.Samples[0].HTML, "label") {
		t.Fatalf("sample[0] = %#v", result.Samples[0])
	}

	scoped, err := Probe(sampleHTML, ProbeOptions{
		Scope:    "ul.items > li",
		Selector: "a",
		Attrs:    []string{"href"},
		Limit:    10,
		MaxText:  -1,
		MaxHTML:  -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !scoped.OK || scoped.ScopeMatches == nil || *scoped.ScopeMatches != 3 || scoped.MatchCount != 3 {
		t.Fatalf("scoped probe = %#v", scoped)
	}
	if scoped.Samples[2].ScopeIndex == nil || *scoped.Samples[2].ScopeIndex != 2 || scoped.Samples[2].Attrs["href"] != "/item/3" {
		t.Fatalf("scoped sample[2] = %#v", scoped.Samples[2])
	}
}

func TestProbeReportsNonPortableSelectorViolations(t *testing.T) {
	for _, selector := range []string{"div:has(span)", "a::after", "div[unclosed"} {
		t.Run(selector, func(t *testing.T) {
			result, err := Probe(sampleHTML, ProbeOptions{
				Selector: selector,
				Limit:    -1,
				MaxText:  -1,
				MaxHTML:  -1,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.OK || result.Portable || result.SelectorError == "" {
				t.Fatalf("Probe(%q) = %#v, want portable=false with selector_error", selector, result)
			}
		})
	}

	badScope, err := Probe(sampleHTML, ProbeOptions{
		Scope:    "ul:has(li)",
		Selector: "a",
		Limit:    -1,
		MaxText:  -1,
		MaxHTML:  -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if badScope.OK || badScope.Portable || badScope.ScopeError == "" {
		t.Fatalf("badScope = %#v, want portable=false with scope_error", badScope)
	}
}
