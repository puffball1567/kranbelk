package kranbelk

import (
	"strings"
	"testing"
)

func TestSQLDialectPlaceholdersAndIdentifiers(t *testing.T) {
	cases := []struct {
		name        string
		placeholder string
		identifier  string
	}{
		{"postgres", "$2", `"notes"`},
		{"mariadb", "?", "`notes`"},
		{"mysql", "?", "`notes`"},
		{"sqlite", "?", `"notes"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dialect, err := sqlDialect(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			placeholder, err := dialect.Placeholder(2)
			if err != nil || placeholder != tc.placeholder {
				t.Fatal("placeholder", placeholder, err)
			}
			quoted, err := dialect.QuoteIdentifier("notes")
			if err != nil || quoted != tc.identifier {
				t.Fatal("identifier", quoted, err)
			}
			if _, err := dialect.Placeholder(0); err == nil {
				t.Fatal("zero placeholder accepted")
			}
			for _, unsafe := range []string{"", "1notes", "notes.title", "notes`", `notes"`, "notes;DROP", "日本語", strings.Repeat("a", 64)} {
				if _, err := dialect.QuoteIdentifier(unsafe); err == nil {
					t.Fatal("unsafe identifier accepted", unsafe)
				}
			}
			if _, err := dialect.QuoteIdentifier("_" + strings.Repeat("a", 62)); err != nil {
				t.Fatal("63-byte identifier rejected", err)
			}
		})
	}
	for _, invalid := range []string{"", "Postgres", "postgresql", " mysql"} {
		if _, err := sqlDialect(invalid); err == nil {
			t.Fatal("unsupported dialect accepted", invalid)
		}
	}
	invalid := NewSQLDialect("unsupported")
	if _, err := invalid.Placeholder(1); err == nil {
		t.Fatal("invalid dialect produced a placeholder")
	}
	if _, err := invalid.QuoteIdentifier("notes"); err == nil {
		t.Fatal("invalid dialect quoted an identifier")
	}
}

func TestSQLDialectCRUDStatements(t *testing.T) {
	cases := []struct {
		name    string
		quote   string
		markers []string
	}{
		{"postgres", `"`, []string{"$1", "$2", "$3", "$4"}},
		{"mariadb", "`", []string{"?", "?", "?", "?"}},
		{"mysql", "`", []string{"?", "?", "?", "?"}},
		{"sqlite", `"`, []string{"?", "?", "?", "?"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dialect, err := sqlDialect(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			q := func(name string) string { return tc.quote + name + tc.quote }
			insert, err := dialect.InsertStatement("notes", []string{"id", "title", "version"})
			wantInsert := "INSERT INTO " + q("notes") + " (" + q("id") + ", " + q("title") + ", " + q("version") + ") VALUES (" + strings.Join(tc.markers[:3], ", ") + ")"
			if err != nil || insert != wantInsert {
				t.Fatal("insert", insert, err)
			}
			selectSQL, err := dialect.SelectStatement("notes", []string{"title", "version"}, []string{"id"})
			wantSelect := "SELECT " + q("title") + ", " + q("version") + " FROM " + q("notes") + " WHERE " + q("id") + " = " + tc.markers[0]
			if err != nil || selectSQL != wantSelect {
				t.Fatal("select", selectSQL, err)
			}
			allSQL, err := dialect.SelectStatement("notes", []string{"id"}, nil)
			if err != nil || allSQL != "SELECT "+q("id")+" FROM "+q("notes") {
				t.Fatal("unfiltered select", allSQL, err)
			}
			countSQL, err := dialect.CountStatement("notes", []string{"version"})
			wantCount := "SELECT COUNT(*) FROM " + q("notes") + " WHERE " + q("version") + " = " + tc.markers[0]
			if err != nil || countSQL != wantCount {
				t.Fatal("count", countSQL, err)
			}
			pageSQL, err := dialect.SelectPageStatement("notes", []string{"id", "title"}, []string{"version"}, []SQLOrder{{Column: "title", Descending: true}, {Column: "id"}}, SQLPage{Limit: 20, Offset: 40})
			wantPage := "SELECT " + q("id") + ", " + q("title") + " FROM " + q("notes") + " WHERE " + q("version") + " = " + tc.markers[0] + " ORDER BY " + q("title") + " DESC, " + q("id") + " ASC LIMIT 20 OFFSET 40"
			if err != nil || pageSQL != wantPage {
				t.Fatal("page", pageSQL, err)
			}
			update, err := dialect.UpdateStatement("notes", []string{"title", "version"}, []string{"id", "version"})
			wantUpdate := "UPDATE " + q("notes") + " SET " + q("title") + " = " + tc.markers[0] + ", " + q("version") + " = " + tc.markers[1] + " WHERE " + q("id") + " = " + tc.markers[2] + " AND " + q("version") + " = " + tc.markers[3]
			if err != nil || update != wantUpdate {
				t.Fatal("update", update, err)
			}
			deleteSQL, err := dialect.DeleteStatement("notes", []string{"id"})
			wantDelete := "DELETE FROM " + q("notes") + " WHERE " + q("id") + " = " + tc.markers[0]
			if err != nil || deleteSQL != wantDelete {
				t.Fatal("delete", deleteSQL, err)
			}
		})
	}

	dialect, _ := sqlDialect("postgres")
	invalid := []struct {
		name string
		call func() (string, error)
	}{
		{"empty insert", func() (string, error) { return dialect.InsertStatement("notes", nil) }},
		{"duplicate insert", func() (string, error) { return dialect.InsertStatement("notes", []string{"id", "id"}) }},
		{"unsafe table", func() (string, error) { return dialect.InsertStatement("notes;DROP", []string{"id"}) }},
		{"unsafe column", func() (string, error) { return dialect.InsertStatement("notes", []string{"id;DROP"}) }},
		{"empty select", func() (string, error) { return dialect.SelectStatement("notes", nil, nil) }},
		{"duplicate select", func() (string, error) { return dialect.SelectStatement("notes", []string{"id", "id"}, nil) }},
		{"unsafe condition", func() (string, error) { return dialect.SelectStatement("notes", []string{"id"}, []string{"id OR 1=1"}) }},
		{"empty update", func() (string, error) { return dialect.UpdateStatement("notes", nil, []string{"id"}) }},
		{"unbounded update", func() (string, error) { return dialect.UpdateStatement("notes", []string{"title"}, nil) }},
		{"duplicate condition", func() (string, error) { return dialect.UpdateStatement("notes", []string{"title"}, []string{"id", "id"}) }},
		{"unbounded delete", func() (string, error) { return dialect.DeleteStatement("notes", nil) }},
		{"unsafe count table", func() (string, error) { return dialect.CountStatement("notes;DROP", nil) }},
		{"unsafe count condition", func() (string, error) { return dialect.CountStatement("notes", []string{"id OR 1=1"}) }},
		{"page without order", func() (string, error) { return dialect.SelectPageStatement("notes", []string{"id"}, nil, nil, SQLPage{Limit: 10}) }},
		{"zero page limit", func() (string, error) { return dialect.SelectPageStatement("notes", []string{"id"}, nil, []SQLOrder{{Column: "id"}}, SQLPage{}) }},
		{"negative page offset", func() (string, error) { return dialect.SelectPageStatement("notes", []string{"id"}, nil, []SQLOrder{{Column: "id"}}, SQLPage{Limit: 10, Offset: -1}) }},
		{"duplicate order", func() (string, error) { return dialect.SelectPageStatement("notes", []string{"id"}, nil, []SQLOrder{{Column: "id"}, {Column: "id", Descending: true}}, SQLPage{Limit: 10}) }},
		{"unsafe order", func() (string, error) { return dialect.SelectPageStatement("notes", []string{"id"}, nil, []SQLOrder{{Column: "id;DROP"}}, SQLPage{Limit: 10}) }},
	}
	for _, tc := range invalid {
		if statement, err := tc.call(); err == nil {
			t.Fatal(tc.name, "accepted", statement)
		}
	}
}
