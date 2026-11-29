package rodadapter

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
	scrapekdl "github.com/hsblabs/scrape-kdl"
)

func TestAdapterSatisfiesBrowserAdapter(t *testing.T) {
	var _ scrapekdl.BrowserAdapter = (*Adapter)(nil)
}

func TestResolveKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want input.Key
	}{
		{name: "named", key: "Enter", want: input.Enter},
		{name: "generic modifier", key: "Control", want: input.ControlLeft},
		{name: "printable", key: "a", want: input.Key('a')},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveKey(tt.key)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("resolveKey(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}

	if _, err := resolveKey("NotAKey"); err == nil {
		t.Fatal("resolveKey accepted an unsupported key")
	}
}

func TestSessionValuesPreserveDeterministicOrder(t *testing.T) {
	headers := http.Header{
		"x-order": []string{"lower-one", "lower-two"},
		"X-Order": []string{"upper"},
	}
	wantHeaders := []string{"X-Order", "upper", "x-order", "lower-one", "x-order", "lower-two"}
	for range 100 {
		if got := flattenHeaders(headers); !reflect.DeepEqual(got, wantHeaders) {
			t.Fatalf("flattened headers = %v", got)
		}
	}

	params, err := cookieParams("https://example.invalid/path", []*http.Cookie{
		nil,
		{Name: "duplicate", Value: "first"},
		{Name: "duplicate", Value: "second"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(params) != 2 || params[0].Name != "duplicate" || params[0].Value != "first" || params[1].Name != "duplicate" || params[1].Value != "second" {
		t.Fatalf("cookie parameter order = %#v", params)
	}
	if _, err := cookieParams("://invalid", []*http.Cookie{{Name: "value"}}); err == nil {
		t.Fatal("cookieParams accepted an invalid target URL")
	}
}

func TestCookieParamsKeepsHostWhenPathHasNoSlash(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		path     string
		wantHost string
		wantPort string
		wantPath string
	}{
		{
			name:     "relative",
			target:   "https://example.invalid:8443/base",
			path:     "session",
			wantHost: "example.invalid",
			wantPort: "8443",
			wantPath: "/session",
		},
		{
			name:     "absolute",
			target:   "https://example.invalid/base",
			path:     "/already",
			wantHost: "example.invalid",
			wantPath: "/already",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := cookieParams(tt.target, []*http.Cookie{{
				Name:  "sid",
				Value: "secret",
				Path:  tt.path,
			}})
			if err != nil {
				t.Fatal(err)
			}
			if len(params) != 1 {
				t.Fatalf("params = %#v", params)
			}
			parsed, err := url.Parse(params[0].URL)
			if err != nil {
				t.Fatalf("cookie URL %q: %v", params[0].URL, err)
			}
			if parsed.Hostname() != tt.wantHost || parsed.Port() != tt.wantPort || parsed.Path != tt.wantPath {
				t.Fatalf("cookie URL = %q", params[0].URL)
			}
			if params[0].Path != tt.wantPath {
				t.Fatalf("cookie path = %q", params[0].Path)
			}
		})
	}
}

func TestCurrentScopeSourceSurvivesTrailingLineComment(t *testing.T) {
	source := "() => \"//\" // tail"
	wrapped := currentScopeSource(source)
	if !strings.Contains(wrapped, source) {
		t.Fatalf("wrapper dropped the script: %q", wrapped)
	}
	if !codeContains(wrapped, ")(this)") {
		t.Fatalf("trailing line comment hides the current-scope call: %q", wrapped)
	}
}

func TestNavigateReleasesHeadersAfterFailedStep(t *testing.T) {
	session := &scrapekdl.Session{
		Headers: http.Header{"X-Test": []string{"1"}},
		Cookies: []*http.Cookie{{Name: "sid", Value: "secret", Path: "/"}},
	}
	cases := []struct {
		name string
		page *fakeNavPage
		want error
	}{
		{name: "cookies", page: &fakeNavPage{cookiesErr: errNavCookies}, want: errNavCookies},
		{name: "navigate", page: &fakeNavPage{navigateErr: errNavNavigate}, want: errNavNavigate},
		{name: "wait load", page: &fakeNavPage{waitErr: errNavWait}, want: errNavWait},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			adapter := newAdapter(&rod.Page{}, false, nil)
			err := adapter.navigate(tt.page, "https://example.invalid/start", scrapekdl.BrowserNavigateOptions{Session: session})
			if !errors.Is(err, tt.want) {
				t.Fatalf("navigate error = %v, want %v", err, tt.want)
			}
			if tt.page.cleanups != 1 {
				t.Fatalf("header cleanups = %d, want 1", tt.page.cleanups)
			}
		})
	}

	t.Run("cookie target", func(t *testing.T) {
		page := &fakeNavPage{}
		adapter := newAdapter(&rod.Page{}, false, nil)
		err := adapter.navigate(page, "://bad", scrapekdl.BrowserNavigateOptions{Session: session})
		if err == nil {
			t.Fatal("expected a cookie target error")
		}
		if page.cleanups != 1 {
			t.Fatalf("header cleanups = %d, want 1", page.cleanups)
		}
	})

	t.Run("success", func(t *testing.T) {
		page := &fakeNavPage{}
		adapter := newAdapter(&rod.Page{}, false, nil)
		if err := adapter.navigate(page, "https://example.invalid/start", scrapekdl.BrowserNavigateOptions{Session: session}); err != nil {
			t.Fatal(err)
		}
		if page.cleanups != 0 {
			t.Fatalf("header cleanups = %d, want 0", page.cleanups)
		}
	})
}

type fakeNavPage struct {
	cookiesErr  error
	navigateErr error
	waitErr     error
	cleanups    int
}

func (p *fakeNavPage) SetUserAgent(*proto.NetworkSetUserAgentOverride) error { return nil }
func (p *fakeNavPage) SetExtraHeaders([]string) (func(), error) {
	return func() { p.cleanups++ }, nil
}
func (p *fakeNavPage) SetCookies([]*proto.NetworkCookieParam) error { return p.cookiesErr }
func (p *fakeNavPage) Navigate(string) error                        { return p.navigateErr }
func (p *fakeNavPage) WaitLoad() error                              { return p.waitErr }

var (
	errNavCookies  = errors.New("set cookies")
	errNavNavigate = errors.New("navigate")
	errNavWait     = errors.New("wait load")
)

func codeContains(js, needle string) bool {
	var b strings.Builder
	inLine := false
	inBlock := false
	var inStr byte
	escaped := false
	for i := 0; i < len(js); i++ {
		c := js[i]
		if inLine {
			if c == '\n' {
				inLine = false
				b.WriteByte('\n')
			}
			continue
		}
		if inBlock {
			if c == '*' && i+1 < len(js) && js[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inStr != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' && inStr != '`' {
				escaped = true
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '/' && i+1 < len(js) {
			if js[i+1] == '/' {
				inLine = true
				i++
				continue
			}
			if js[i+1] == '*' {
				inBlock = true
				i++
				continue
			}
		}
		if c == '\'' || c == '"' || c == '`' {
			inStr = c
			continue
		}
		b.WriteByte(c)
	}
	return strings.Contains(b.String(), needle)
}

func TestAcquireSerializesAndReleaseIsIdempotent(t *testing.T) {
	adapter := newAdapter(&rod.Page{}, false, nil)
	release, err := adapter.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := adapter.Acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquire error = %v", err)
	}

	release()
	release()

	releaseAgain, err := adapter.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	releaseAgain()
}

func TestContextPageAndCloseSynchronizePageField(t *testing.T) {
	adapter := newAdapter(&rod.Page{}, false, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			_, _ = adapter.contextPage(context.Background(), 0)
		}
	}()
	if err := adapter.Close(); err != nil {
		t.Fatal(err)
	}
	<-done
	if _, err := adapter.contextPage(context.Background(), 0); err == nil {
		t.Fatal("expected error from contextPage after Close")
	}
}

func TestQueryLimitZeroReturnsEmptyWithoutTouchingPage(t *testing.T) {
	adapter := newAdapter(&rod.Page{}, false, nil)
	elements, err := adapter.QueryLimit(context.Background(), nil, "li", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(elements) != 0 {
		t.Fatalf("QueryLimit(0) = %d elements, want 0", len(elements))
	}
}
