package ir

import "slices"

// DeriveCapabilities computes the sorted capability set implied by an
// Extractor's fetch mode, workflow steps, declared transforms, and output tree.
func DeriveCapabilities(extractor *Extractor) []string {
	set := map[string]struct{}{}
	if extractor.Source.Fetch.Mode == "http" {
		set["http.fetch"] = struct{}{}
	} else if extractor.Source.Fetch.Mode == "browser" {
		set["browser.navigate"] = struct{}{}
	}
	for _, step := range extractor.Source.Workflow {
		switch step.(type) {
		case WaitForStep:
			set["browser.wait"] = struct{}{}
		case ClickStep, FillStep, PressStep:
			set["browser.input"] = struct{}{}
		case ScrollStep:
			set["browser.scroll"] = struct{}{}
		case NetworkIdleStep:
			set["browser.network-idle"] = struct{}{}
		case EvaluateJavaScriptStep:
			set["browser.evaluate-js"] = struct{}{}
		}
	}
	for _, transform := range extractor.Transforms {
		if external, ok := transform.(ExternalTransform); ok && external.Symbol != "" {
			set["transform.external:"+external.Symbol] = struct{}{}
		}
	}
	if extractor.Source.Fetch.Mode == "browser" {
		deriveOutputCapabilities(extractor.Output, set)
	}
	capabilities := make([]string, 0, len(set))
	for capability := range set {
		capabilities = append(capabilities, capability)
	}
	slices.Sort(capabilities)
	return capabilities
}

func deriveOutputCapabilities(object OutputObject, set map[string]struct{}) {
	for _, member := range object.Members {
		switch typed := member.(type) {
		case Field:
			switch source := typed.ValueSource.(type) {
			case TextValueSource:
				set["browser.query"] = struct{}{}
				set["browser.read-text"] = struct{}{}
			case HTMLValueSource:
				set["browser.query"] = struct{}{}
				set["browser.read-html"] = struct{}{}
			case AttributeValueSource:
				set["browser.query"] = struct{}{}
				set["browser.read-attr"] = struct{}{}
			case JavaScriptValueSource:
				set["browser.evaluate-js"] = struct{}{}
				if typed.Selection != nil || source.Scope == "current" {
					set["browser.query"] = struct{}{}
				}
			}
		case Collection:
			set["browser.query"] = struct{}{}
			deriveOutputCapabilities(typed.Row, set)
		}
	}
}
