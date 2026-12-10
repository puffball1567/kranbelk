package kranbelk

import (
	"strings"
	"sync"
	"testing"
)

func testCatalog(t *testing.T) *MessageCatalog {
	t.Helper()
	catalog, err := createMessageCatalog("en")
	if err != nil { t.Fatal(err) }
	for _, item := range []struct{ locale, key, message string }{
		{"en", "validation.required", "{field} is required"},
		{"ja", "validation.required", "{field}は必須です"},
		{"fr", "validation.required", "{field} est obligatoire"},
	} {
		if err := catalog.Add(item.locale, item.key, item.message); err != nil { t.Fatal(err) }
	}
	if err := catalog.AddPlural("en", "items", "{count} item", "{count} items"); err != nil { t.Fatal(err) }
	if err := catalog.AddPlural("fr", "items", "{count} élément", "{count} éléments"); err != nil { t.Fatal(err) }
	if err := catalog.AddPlural("ja", "items", "{count}件", "{count}件"); err != nil { t.Fatal(err) }
	return catalog
}

func TestMessageCatalogTranslationAndPluralRules(t *testing.T) {
	catalog := testCatalog(t)
	for _, tc := range []struct{ locale, key string; count int; values map[string]string; want string }{
		{"en", "items", 1, nil, "1 item"},
		{"en-US", "items", 0, nil, "0 items"},
		{"fr-CA", "items", 0, nil, "0 élément"},
		{"fr", "items", 2, nil, "2 éléments"},
		{"ja-JP", "items", 1, nil, "1件"},
		{"de", "items", 2, nil, "2 items"},
		{"ja", "validation.required", 0, map[string]string{"field": "名前"}, "名前は必須です"},
		{"de", "validation.required", 0, map[string]string{"field": "Name"}, "Name is required"},
		{"en", "validation.required", 0, nil, "{field} is required"},
	} {
		got, err := catalog.Translate(tc.locale, tc.key, tc.count, tc.values)
		if err != nil || got != tc.want { t.Fatalf("%+v: got %q, %v", tc, got, err) }
	}
	if _, err := catalog.Translate("en", "missing", 1, nil); err == nil { t.Fatal("unknown key accepted") }
	if _, err := catalog.Translate("bad tag", "items", 1, nil); err == nil { t.Fatal("bad locale accepted") }
	if _, err := catalog.Translate("en", "bad key", 1, nil); err == nil { t.Fatal("bad key accepted") }
	if _, err := catalog.Translate("en", "items", 1, map[string]string{"bad key": "value"}); err == nil { t.Fatal("bad parameter accepted") }
	if _, err := catalog.Translate("en", "items", 1, map[string]string{"count": "spoof"}); err == nil { t.Fatal("count override accepted") }
}

func TestMessageCatalogRequestLocaleAndValidationMessages(t *testing.T) {
	catalog := testCatalog(t)
	ctx, _ := sessionContext("")
	for _, tc := range []struct{ header, want string }{
		{"", "en"},
		{"ja-JP, en;q=0.5", "ja"},
		{"ja;q=0.2, fr-CA;q=0.9", "fr"},
		{"de, fr;q=0.4", "fr"},
		{"ja;q=0, fr;q=0.6", "fr"},
		{"ja;q=oops, en;q=0.5", "en"},
		{"ja;foo=bar, fr;q=0.5", "fr"},
		{"ja;q=2, fr;q=0.5", "fr"},
		{"fr-CA;q=0.8", "fr"},
		{"*, de;q=0.8", "en"},
	} {
		ctx.Native().Request.Header.Set("Accept-Language", tc.header)
		got, err := catalog.Locale(ctx)
		if err != nil || got != tc.want { t.Fatalf("%q: got %q, %v; want %q", tc.header, got, err, tc.want) }
		message, err := catalog.ForRequest(ctx, "validation.required", 0, map[string]string{"field": "Title"})
		if err != nil || message == "" { t.Fatalf("message for %q: %q, %v", tc.header, message, err) }
	}
	if _, err := catalog.Locale(nil); err == nil { t.Fatal("nil request accepted") }
	if _, err := catalog.ForRequest(nil, "items", 1, nil); err == nil { t.Fatal("nil request accepted") }
}

func TestMessageCatalogRejectsInvalidEntriesAndSupportsConcurrentReads(t *testing.T) {
	if _, err := createMessageCatalog(""); err == nil { t.Fatal("empty default locale accepted") }
	catalog := testCatalog(t)
	for _, tc := range []struct{ locale, key, one, other string; plural bool }{
		{"bad tag", "title", "text", "", false},
		{"en", "bad key", "text", "", false},
		{"en", "title", "", "", false},
		{"en", "title", "one", "", true},
	} {
		var err error
		if tc.plural { err = catalog.AddPlural(tc.locale, tc.key, tc.one, tc.other) } else { err = catalog.Add(tc.locale, tc.key, tc.one) }
		if err == nil { t.Fatalf("invalid entry accepted: %+v", tc) }
	}
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			for j := 0; j < 100; j++ {
				if index%2 == 0 {
					if err := catalog.Add("ja", "notice", "保存しました"); err != nil { t.Error(err) }
				} else {
					text, err := catalog.Translate("ja", "items", j, nil)
					if err != nil || !strings.HasSuffix(text, "件") { t.Errorf("concurrent read: %q, %v", text, err) }
				}
			}
		}(i)
	}
	workers.Wait()
}
