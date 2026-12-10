package kranbelk

import (
	"net/http"
	"strings"
	"testing"
)

func TestProfileRefreshConfigurationAndCapturedOptions(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(4))
	verify := func(*Context) (bool, error) { return true, nil }
	for _, seconds := range []int{-1, 1, 61, int(^uint(0) >> 1)} {
		if _, err := profiler.HandlerWithOptions(RequestProfileHTTPOptions{RefreshSeconds: seconds}, verify); err == nil {
			t.Fatal("invalid refresh interval accepted", seconds)
		}
	}
	for _, seconds := range []int{0, 2, 60} {
		app := createApplication()
		options := RequestProfileHTTPOptions{RefreshSeconds: seconds}
		handler, err := profiler.HandlerWithOptions(options, verify)
		if err != nil {
			t.Fatal(err)
		}
		options.RefreshSeconds = 1
		app.GetResult("/_profiler", handler)
		response := profileHTTPRequest(app, "127.0.0.1:3456", "localhost", "GET", nil, false)
		if response.Code != 200 {
			t.Fatal(response.Code)
		}
		document := profileDocument(t, response.Body.String())
		if (seconds == 0 && len(profileNodes(document, "script")) != 0) || (seconds != 0 && len(profileNodes(document, "script")) != 1) {
			t.Fatal("captured refresh options changed", seconds)
		}
	}
}

func TestProfileRefreshUsesUniqueNonceAndEscapedSnapshots(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(4))
	entry := profilerEntry()
	entry.Route = `</script><img src=x onerror="window.__xss=1">`
	entry.RouteName = `</main><script>window.__xss=2</script>`
	profiler.Record(entry)
	app := createApplication()
	app.ProfileRequests(profiler)
	calls := 0
	handler, err := profiler.HandlerWithOptions(RequestProfileHTTPOptions{RefreshSeconds: 2}, func(*Context) (bool, error) { calls++; return calls < 3, nil })
	if err != nil {
		t.Fatal(err)
	}
	app.GetResult("/_profiler", handler)
	lastNonce := ""
	for index := 0; index < 2; index++ {
		response := profileHTTPRequest(app, "127.0.0.1:3456", "localhost", "GET", http.Header{"If-None-Match": {"old"}}, false)
		if response.Code != 200 || response.Header().Get("X-Kranbelk-Profile") != "1" {
			t.Fatal(response.Code, response.Header())
		}
		policy := response.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "connect-src 'self'") || !strings.HasSuffix(policy, "sandbox allow-scripts allow-same-origin") || strings.Contains(policy, "script-src 'unsafe-inline'") || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unsafe refresh policy", policy)
		}
		document := profileDocument(t, response.Body.String())
		scripts := profileNodes(document, "script")
		if len(scripts) != 1 || profileText(scripts[0]) != requestProfileRefreshScript {
			t.Fatal("dynamic data entered refresh script")
		}
		nonce := ""
		for _, attr := range scripts[0].Attr {
			if attr.Key == "nonce" {
				nonce = attr.Val
			}
		}
		if len(nonce) < 26 || nonce == lastNonce || !strings.Contains(policy, "'nonce-"+nonce+"'") {
			t.Fatal("nonce missing/reused", nonce)
		}
		lastNonce = nonce
		for _, tag := range []string{"img", "iframe", "object", "a", "form"} {
			if len(profileNodes(document, tag)) != 0 {
				t.Fatal("label injected active content", tag)
			}
		}
		if len(profileNodes(document, "main")) != 1 || len(profileNodes(document, "tbody")) != 1 {
			t.Fatal("labels changed document structure")
		}
		if !strings.Contains(profileText(document), entry.Route) || !strings.Contains(profileText(document), entry.RouteName) {
			t.Fatal("adversarial labels lost")
		}
		metaPolicy := ""
		for _, meta := range profileNodes(document, "meta") {
			attributes := map[string]string{}
			for _, attr := range meta.Attr {
				attributes[attr.Key] = attr.Val
			}
			if attributes["http-equiv"] == "Content-Security-Policy" {
				metaPolicy = attributes["content"]
			}
		}
		if !strings.Contains(metaPolicy, "script-src 'nonce-"+nonce+"'") || !strings.Contains(metaPolicy, "connect-src 'self'") {
			t.Fatal("meta policy blocks configured script")
		}
	}
	denied := profileHTTPRequest(app, "127.0.0.1:3456", "localhost", "GET", nil, false)
	if calls != 3 || denied.Code != 404 || denied.Body.Len() != 0 || denied.Header().Get("X-Kranbelk-Profile") != "" {
		t.Fatal("polling bypassed authorization", denied.Code, calls)
	}
	assertProfilePrivateHeaders(t, denied)
	if len(profiler.Snapshot()) != 1 {
		t.Fatal("refresh displaced application samples")
	}
	profiler.Close()
	closed := profileHTTPRequest(app, "127.0.0.1:3456", "localhost", "GET", nil, false)
	if closed.Code != 404 || calls != 3 || strings.Contains(closed.Header().Get("Content-Security-Policy"), "allow-scripts") {
		t.Fatal("closed refresh exposed data")
	}
}

func TestProfileRefreshDenialRemovesInheritedResponseMarker(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(1))
	app := createApplication()
	app.Use(func(c *Context) { c.SetHeader("X-Kranbelk-Profile", "1"); c.Next() })
	handler, _ := profiler.HandlerWithOptions(RequestProfileHTTPOptions{RefreshSeconds: 2}, func(*Context) (bool, error) { return false, nil })
	app.GetResult("/_profiler", handler)
	response := profileHTTPRequest(app, "127.0.0.1:3456", "localhost", "GET", nil, false)
	if response.Code != 404 || response.Header().Get("X-Kranbelk-Profile") != "" {
		t.Fatal("denial inherited profile marker", response.Header())
	}
}
