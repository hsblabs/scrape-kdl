package builtincontract

import (
	"strings"
	"testing"
)

func TestValidateRegexFlags(t *testing.T) {
	if got := ValidateRegexFlags("ims"); len(got) != 0 {
		t.Fatalf("valid flags returned errors: %v", got)
	}
	got := ValidateRegexFlags("gxix")
	want := []string{
		`unsupported regex flag 'g'`,
		`unsupported regex flag 'x'`,
		`unsupported regex flag 'x'`,
		`duplicate regex flag 'x'`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("got[%d] = %q, want %q", index, got[index], want[index])
		}
	}
}

func TestCompilePortableRegex(t *testing.T) {
	re, err := CompilePortableRegex(`([0-9]+)`, "im")
	if err != nil {
		t.Fatalf("CompilePortableRegex valid failed: %v", err)
	}
	if !re.MatchString("abc123") {
		t.Fatalf("compiled regex did not match expected input")
	}
	for _, tc := range []struct {
		name    string
		pattern string
		flags   string
		wantSub string
	}{
		{name: "unsupported flag", pattern: "a", flags: "g", wantSub: "unsupported regex flag"},
		{name: "duplicate flag", pattern: "a", flags: "ii", wantSub: "duplicate regex flag"},
		{name: "re2 named capture", pattern: "(?P<id>[0-9]+)", flags: "", wantSub: "named capture groups"},
		{name: "ecmascript named capture", pattern: "(?<id>[0-9]+)", flags: "", wantSub: "named capture groups"},
		{name: "invalid syntax", pattern: "[", flags: "", wantSub: "missing closing ]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompilePortableRegex(tc.pattern, tc.flags)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("CompilePortableRegex(%q, %q) error = %v, want substring %q", tc.pattern, tc.flags, err, tc.wantSub)
			}
		})
	}
}
