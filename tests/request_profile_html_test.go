package kranbelk

import (
	"math"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	html "golang.org/x/net/html"
)

func profileDocument(t *testing.T, markup string) *html.Node {
	t.Helper()
	if !strings.HasPrefix(markup, "<!doctype html>") || !utf8.ValidString(markup) {
		t.Fatal("report is not a complete UTF-8 HTML document")
	}
	document, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatal(err)
	}
	return document
}

func profileNodes(root *html.Node, tag string) []*html.Node {
	var result []*html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == tag {
			result = append(result, node)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return result
}

func profileText(node *html.Node) string {
	if node.Type == html.TextNode {
		return node.Data
	}
	var result strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		result.WriteString(profileText(child))
	}
	return result.String()
}

func TestProfileHTMLRequiresActiveDevelopmentCollector(t *testing.T) {
	for _, options := range []RequestProfilerOptions{defaultRequestProfilerOptions(), {Enabled: true, Environment: "production", Capacity: 1}, {Enabled: true, Environment: "development", Capacity: 0}} {
		profiler := NewRequestProfiler(options)
		if markup, err := profiler.RenderHTML(); err == nil || markup != "" {
			t.Fatal("unsafe/disabled collector rendered a report", err)
		}
	}
	profiler, _ := createRequestProfiler(profilerOptions(2))
	markup, err := profiler.RenderHTML()
	if err != nil {
		t.Fatal(err)
	}
	document := profileDocument(t, markup)
	if !strings.Contains(profileText(document), "No requests recorded") || len(profileNodes(document, "table")) != 0 {
		t.Fatal("empty state did not render")
	}
	profiler.Record(profilerEntry())
	profiler.Clear()
	markup, err = profiler.RenderHTML()
	if err != nil || !strings.Contains(markup, "No requests recorded") {
		t.Fatal(err)
	}
	profiler.Close()
	if markup, err := profiler.RenderHTML(); err == nil || markup != "" {
		t.Fatal("closed collector exported data", err)
	}
}

func TestProfileHTMLEscapesLabelsAndKeepsStaticDocumentStructure(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(8))
	entry := profilerEntry()
	entry.Method = "GE&T'"
	entry.Route = "</code><script src='https://private.example/x'>alert(1)</script>\xff日本語"
	entry.RouteName = `</code><img src=x onerror="alert(1)">&'"`
	entry.DeadlineExceeded, entry.Canceled = false, false
	profiler.Record(entry)
	entry.Route, entry.RouteName = "", ""
	entry.Status, entry.ErrorCount, entry.Canceled = 403, 0, true
	profiler.Record(entry)
	entry.Status, entry.ErrorCount, entry.DeadlineExceeded = 503, int(^uint(0)>>1), true
	entry.Duration, entry.Bytes = time.Duration(math.MaxInt64), int(^uint(0)>>1)
	profiler.Record(entry)
	entry.Status, entry.ErrorCount, entry.Canceled = 999, 0, false
	profiler.Record(entry)
	markup, err := profiler.RenderHTML()
	if err != nil {
		t.Fatal(err)
	}
	document := profileDocument(t, markup)
	for _, tag := range []string{"script", "img", "a", "link", "iframe", "svg", "form", "input", "object", "embed"} {
		if len(profileNodes(document, tag)) != 0 {
			t.Fatal("active or linked content in report", tag)
		}
	}
	var inspect func(*html.Node)
	inspect = func(node *html.Node) {
		for _, attribute := range node.Attr {
			if strings.HasPrefix(attribute.Key, "on") || attribute.Key == "src" || attribute.Key == "href" || attribute.Key == "action" {
				t.Error("dynamic/navigation attribute in report", attribute.Key)
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			inspect(child)
		}
	}
	inspect(document)
	if styles := profileNodes(document, "style"); len(styles) != 1 || strings.Contains(profileText(styles[0]), "url(") || strings.Contains(profileText(styles[0]), "@import") {
		t.Fatal("styles load external resources")
	}
	policy, referrer := false, false
	for _, meta := range profileNodes(document, "meta") {
		attributes := map[string]string{}
		for _, attribute := range meta.Attr {
			attributes[attribute.Key] = attribute.Val
		}
		if attributes["http-equiv"] == "Content-Security-Policy" && attributes["content"] == "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'" {
			policy = true
		}
		if attributes["name"] == "referrer" && attributes["content"] == "no-referrer" {
			referrer = true
		}
	}
	if !policy || !referrer {
		t.Fatal("document policies missing")
	}
	rows := profileNodes(profileNodes(document, "tbody")[0], "tr")
	if len(rows) != 4 {
		t.Fatal("history rows changed", len(rows))
	}
	first := profileNodes(rows[0], "td")
	if len(first) != 9 || profileText(first[1]) != "GE&T'" || profileText(first[2]) != strings.ToValidUTF8("</code><script src='https://private.example/x'>alert(1)</script>\xff日本語", "�") || profileText(first[3]) != `</code><img src=x onerror="alert(1)">&'"` {
		t.Fatal("labels were interpreted as markup or changed")
	}
	if profileText(first[8]) != "—" || profileText(profileNodes(rows[1], "td")[8]) != "canceled" || profileText(profileNodes(rows[2], "td")[8]) != "deadline exceeded, canceled" || profileText(profileNodes(rows[3], "td")[8]) != "deadline exceeded" {
		t.Fatal("request flags were not preserved")
	}
	if profileText(profileNodes(rows[1], "td")[2]) != "(unmatched)" || profileText(profileNodes(rows[1], "td")[3]) != "(unnamed)" {
		t.Fatal("empty labels did not render placeholders")
	}
	counts := profileNodes(document, "dd")
	if len(counts) != 3 || profileText(counts[0]) != "4" || profileText(counts[1]) != "2" || profileText(counts[2]) != time.Duration(math.MaxInt64).String() {
		t.Fatal("summary counters or maximum duration overflowed")
	}
	if strings.Contains(markup, "private-correlation") {
		t.Fatal("report leaked request ID")
	}
}

func TestProfileHTMLIsOwnedSnapshotAndBoundedAtMaximumCapacity(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(4096))
	entry := profilerEntry()
	entry.Method = strings.Repeat("&", 32)
	entry.Route = strings.Repeat("&", 512)
	entry.RouteName = strings.Repeat(`"`, 128)
	for i := 0; i < 4096; i++ {
		profiler.Record(entry)
	}
	markup, err := profiler.RenderHTML()
	if err != nil || len(markup) > 20*1024*1024 || strings.Count(markup, "<tr>") != 4097 || !utf8.ValidString(markup) {
		t.Fatal("maximum report did not respect row/size bounds", len(markup), err)
	}
	profiler.Clear()
	empty, err := profiler.RenderHTML()
	if err != nil || !strings.Contains(empty, "No requests recorded") || strings.Contains(markup, "No requests recorded") {
		t.Fatal(err)
	}
	profiler.Close()
	if !strings.HasSuffix(markup, "</html>") {
		t.Fatal("close mutated exported report")
	}
}

func TestProfileHTMLConcurrentRecordingClearAndClose(t *testing.T) {
	profiler, _ := createRequestProfiler(profilerOptions(8))
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			for j := 0; j < 12; j++ {
				if i%2 == 0 {
					profiler.Record(profilerEntry())
				} else {
					profiler.Clear()
				}
				markup, err := profiler.RenderHTML()
				if err != nil || !strings.HasSuffix(markup, "</html>") || strings.Count(markup, "<tr>") > 9 {
					t.Error("inconsistent HTML snapshot", err)
				}
			}
		}(i)
	}
	workers.Wait()
	workers.Add(1)
	go func() { defer workers.Done(); profiler.Close() }()
	for i := 0; i < 16; i++ {
		markup, err := profiler.RenderHTML()
		if (err != nil && markup != "") || (err == nil && !strings.HasSuffix(markup, "</html>")) {
			t.Fatal("partial output during close", err)
		}
	}
	workers.Wait()
	if markup, err := profiler.RenderHTML(); err == nil || markup != "" {
		t.Fatal("close did not disable reports", err)
	}
}
