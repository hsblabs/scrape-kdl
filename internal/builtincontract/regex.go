package builtincontract

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ValidateRegexFlags validates portable RE2 regex flags and returns all error
// messages in deterministic flag order.
func ValidateRegexFlags(flags string) []string {
	var messages []string
	seen := make(map[rune]bool, len(flags))
	for _, flag := range flags {
		if flag != 'i' && flag != 'm' && flag != 's' {
			messages = append(messages, fmt.Sprintf("unsupported regex flag %q", flag))
		}
		if seen[flag] {
			messages = append(messages, fmt.Sprintf("duplicate regex flag %q", flag))
		}
		seen[flag] = true
	}
	return messages
}

// HasNamedCaptureGroup reports whether pattern uses named capture group syntax
// outside the portable RE2 profile.
func HasNamedCaptureGroup(pattern string) bool {
	return strings.Contains(pattern, "(?P<") || strings.Contains(pattern, "(?<")
}

// CompilePortableRegex validates flags and compiles pattern under the portable
// RE2 profile.
func CompilePortableRegex(pattern, flags string) (*regexp.Regexp, error) {
	if messages := ValidateRegexFlags(flags); len(messages) > 0 {
		return nil, errors.New(messages[0])
	}
	return CompilePortableRegexPattern(pattern, flags)
}

// CompilePortableRegexPattern checks portable RE2 pattern restrictions and
// compiles pattern with optional flags.
func CompilePortableRegexPattern(pattern, flags string) (*regexp.Regexp, error) {
	if HasNamedCaptureGroup(pattern) {
		return nil, errors.New("named capture groups are outside the portable RE2 profile")
	}
	if flags != "" {
		pattern = "(?" + flags + ")" + pattern
	}
	return regexp.Compile(pattern)
}
