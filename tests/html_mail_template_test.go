package kranbelk

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustHTMLMailTemplate(t *testing.T, subject, text, html string) *HTMLMailTemplate {
	t.Helper()
	value, err := createHTMLMailTemplate(subject, text, html)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func TestHTMLMailTemplateEscapesAndPreservesText(t *testing.T) {
	source := `<style>@media(min-width:1px){.note{color:red}}</style><p title="{{name}}">{{name}}</p><a href="{{url}}">Open</a><p>{{html}}</p>`
	template := mustHTMLMailTemplate(t, "Hi {{name}}", "Hello {{name}}. Open {{url}}", source)
	values := map[string]string{"name": `Alice <script>alert(1)</script> " onmouseover="bad`, "url": "https://example.test/report?a=1&b=2", "html": "<em>{{name}}</em>"}
	message, err := template.Render("sender@example.test", []string{"alice@example.test"}, values)
	if err != nil {
		t.Fatal(err)
	}
	if message.Subject != "Hi "+values["name"] || message.Text != "Hello "+values["name"]+". Open "+values["url"] {
		t.Fatal("plain alternatives were HTML escaped")
	}
	for _, required := range []string{"@media(min-width:1px){.note{color:red}}", `&lt;script&gt;alert(1)&lt;/script&gt;`, `&#34; onmouseover=&#34;bad`, `href="https://example.test/report?a=1&amp;b=2"`, `&lt;em&gt;{{name}}&lt;/em&gt;`} {
		if !strings.Contains(message.HtmlBody, required) {
			t.Fatal("missing contextual escape", required, message.HtmlBody)
		}
	}
	if strings.Contains(message.HtmlBody, "<script>") || strings.Contains(message.HtmlBody, ` onmouseover="`) || strings.Contains(message.HtmlBody, "<em>") {
		t.Fatal("data became HTML markup", message.HtmlBody)
	}
	values["name"] = "changed"
	if strings.Contains(message.HtmlBody, "changed") {
		t.Fatal("rendered mail aliases values")
	}
	fake := createFakeMailTransport()
	defer fake.Close()
	if err := sendMail(fake.Adapter(), context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if fake.Messages()[0].HtmlBody != message.HtmlBody {
		t.Fatal("rendered HTML lost in transport")
	}
	// This output uses the existing MIME encoder, not a separate mail protocol.
	certificate, roots := smtpTestCertificate(t)
	port, results := startSMTPTestServer(t, certificate, "deliver")
	smtp, err := createSMTPMailTransport("127.0.0.1", port, "", "", 3*time.Second, roots)
	if err != nil {
		t.Fatal(err)
	}
	if err := sendMail(smtp.Adapter(), context.Background(), message); err != nil {
		t.Fatal(err)
	}
	result := awaitSMTPTestResult(t, results)
	if result.err != nil {
		t.Fatal(result.err)
	}
	assertHTMLMIME(t, result.capture.data, message)
}

func TestHTMLMailTemplateContextAndMissingValues(t *testing.T) {
	link := mustHTMLMailTemplate(t, "Hi", "Text", `<a href="{{url}}">{{name}}</a>`)
	result, err := link.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"url": "javascript:alert(1)", "name": "<b>"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.HtmlBody, "javascript:") || !strings.Contains(result.HtmlBody, "#ZgotmplZ") || strings.Contains(result.HtmlBody, "<b>") {
		t.Fatal("unsafe URL/HTML passed", result.HtmlBody)
	}
	script := mustHTMLMailTemplate(t, "Hi", "Text", `<script>const value = {{value}};</script><p>Ready</p>`)
	result, err = script.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"value": "</script><img src=x onerror=alert(1)>"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.HtmlBody, "<img") || strings.Count(result.HtmlBody, "</script>") != 1 {
		t.Fatal("JavaScript context was broken", result.HtmlBody)
	}
	for _, input := range []struct{ subject, text, html string }{{"{{missing}}", "Text", "<p>Hi</p>"}, {"Hi", "{{missing}}", "<p>Hi</p>"}, {"Hi", "Text", "<p>{{missing}}</p>"}} {
		template := mustHTMLMailTemplate(t, input.subject, input.text, input.html)
		if message, err := template.Render("sender@example.test", []string{"alice@example.test"}, nil); err == nil || message != nil {
			t.Fatal("missing value returned partial mail")
		}
	}
	invalidContext := mustHTMLMailTemplate(t, "Hi", "Text", `<p>partial secret</p><a href="{{value}}`)
	if message, err := invalidContext.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"value": "private-token"}); err == nil || message != nil || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), "partial secret") {
		t.Fatal("bad context rendered/leaked partial mail", err)
	}
	constant := mustHTMLMailTemplate(t, "Hi", "Readable", "<p>Readable</p>")
	if _, err := constant.Render("sender@example.test", []string{"alice@example.test"}, nil); err != nil {
		t.Fatal("constant template needs values", err)
	}
	if _, err := constant.Render("invalid", []string{"alice@example.test"}, nil); err == nil {
		t.Fatal("template bypassed envelope validation")
	}
	header := mustHTMLMailTemplate(t, "{{subject}}", "Readable", "<p>Readable</p>")
	for _, subject := range []string{"\r\nBcc: evil@example.test", strings.Repeat("x", 513), " "} {
		if _, err := header.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"subject": subject}); err == nil {
			t.Fatal("invalid subject accepted")
		}
	}
}

func TestHTMLMailTemplateSourceAndInputBounds(t *testing.T) {
	for _, input := range [][3]string{{"", "text", "<p>x</p>"}, {"Hi", "", "<p>x</p>"}, {"Hi", "text", ""}, {strings.Repeat("x", 8193), "text", "<p>x</p>"}, {"Hi", strings.Repeat("x", 65537), "<p>x</p>"}, {"Hi", "text", strings.Repeat("x", 65537)}, {string([]byte{255}), "text", "html"}, {"Hi", string([]byte{255}), "html"}, {"Hi", "text", string([]byte{255})}, {"{{name", "text", "html"}, {"Hi", "{{.name}}", "html"}, {"Hi", "text", "{{range .}}"}, {"Hi", "text", "{{{name}}}"}, {"Hi", "text", "{{" + strings.Repeat("x", 129) + "}}"}} {
		if value, err := createHTMLMailTemplate(input[0], input[1], input[2]); err == nil || value != nil {
			t.Fatal("invalid source accepted")
		}
	}
	many := ""
	for i := 0; i < 129; i++ {
		many += fmt.Sprintf("{{v%d}}", i)
	}
	if _, err := createHTMLMailTemplate("Hi", "Readable", many); err == nil {
		t.Fatal("too many source variables")
	}
	template := mustHTMLMailTemplate(t, "Hi", "Readable", "{{value}}")
	manyValues := map[string]string{}
	for i := 0; i < 129; i++ {
		manyValues[fmt.Sprintf("v%d", i)] = "x"
	}
	for _, values := range []map[string]string{manyValues, {"bad name": "x"}, {strings.Repeat("x", 129): "x"}, {"value": string([]byte{255})}, {"value": strings.Repeat("x", 1048576)}} {
		if message, err := template.Render("sender@example.test", []string{"alice@example.test"}, values); err == nil || message != nil {
			t.Fatal("invalid input returned mail")
		}
	}
	for _, source := range []string{" ", "{{value}}{{value}}"} {
		template := mustHTMLMailTemplate(t, "Hi", "Readable", source)
		value := " "
		if source != " " {
			value = strings.Repeat("x", 600000)
		}
		if _, err := template.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"value": value}); err == nil {
			t.Fatal("blank/over-expanded HTML accepted")
		}
	}
	// Keys and values share the input bound; final HTML may exactly reach 1 MiB.
	exact := mustHTMLMailTemplate(t, "Hi", "Readable", "{{x}}!")
	message, err := exact.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"x": strings.Repeat("x", 1048575)})
	if err != nil || len(message.HtmlBody) != 1048576 {
		t.Fatal("exact output boundary refused", err)
	}
	if message, err := NewHTMLMailTemplate(nil, nil, nil, nil).Render("sender@example.test", []string{"alice@example.test"}, nil); err == nil || message != nil {
		t.Fatal("uninitialized native template returned mail")
	}
}

func TestHTMLMailTemplateEscapedOutputLimitAndParallelRenders(t *testing.T) {
	template := mustHTMLMailTemplate(t, "Hi", "Readable", "{{value}}")
	exact, err := template.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"value": strings.Repeat("<", 262144)})
	if err != nil || len(exact.HtmlBody) != 1048576 {
		t.Fatal("exact escaped output refused", err)
	}
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 8; i++ {
			message, err := template.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"value": strings.Repeat("<", 262145)})
			if err == nil || message != nil {
				done <- fmt.Errorf("escaped overflow returned partial mail")
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("overflow renderer remained blocked")
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			name := fmt.Sprintf("User%d", index)
			message, err := template.Render("sender@example.test", []string{"alice@example.test"}, map[string]string{"value": name})
			if err != nil || message.HtmlBody != name {
				t.Error("parallel render mixed values", err)
			}
		}(i)
	}
	wg.Wait()
}

func TestHTMLTemplateSecurityRuntimeFloors(t *testing.T) {
	for _, input := range []struct {
		version string
		allowed bool
	}{{"go1.25.0", false}, {"go1.26.9", false}, {"go1.26.10", false}, {"go1.26.11", false}, {"go1.26.12", true}, {"go1.27.0", false}, {"go1.27.2", false}, {"go1.27.3", false}, {"go1.27.4", false}, {"go1.27.5", true}, {"go1.28.0", true}, {"go1.28rc1", false}, {"devel go1.28", false}, {"go1.26.10 custom", false}, {"invalid", false}} {
		if secureHTMLTemplateVersion(input.version) != input.allowed || (checkHTMLTemplateVersion(input.version) == nil) != input.allowed {
			t.Fatal("wrong HTML runtime policy", input)
		}
	}
}
