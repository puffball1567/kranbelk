package kranbelkcli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequestGenerationNamesAndTypes(t *testing.T) {
	for _, name := range []string{"Admin/CreateReport", `Admin\CreateReportRequest`} {
		file, err := generateRequest(name, " title:string,first_name:string,count:int,total:int64,id:uint64,score:float64,active:bool,enabled:boolean ")
		if err != nil {
			t.Fatal(err)
		}
		if file.Path != filepath.Join("app", "requests", "admin", "create_report_request.km") {
			t.Fatal("unexpected request path", file.Path)
		}
		for _, expected := range []string{"class CreateReportRequest", "public title: string", "public firstName: string", "public active: boolean", "public id: uint64", "public total: int64", "public score: float64", "public enabled: boolean", "inputCreateReportRequest", "const checkedTitle = string(raw.title)?;", "const checkedFirstName = string(raw.firstName)?;", "source.jsonDecoder()?", "makeSlice[RawCreateReportRequest](1)[0]"} {
			if !strings.Contains(file.Contents, expected) {
				t.Errorf("generated request lacks %q", expected)
			}
		}
	}
	var maximum []string
	for i := 0; i < 64; i++ {
		maximum = append(maximum, fmt.Sprintf("field%d:int", i))
	}
	if _, err := generateRequest("Maximum", strings.Join(maximum, ",")); err != nil {
		t.Fatal("maximum field count rejected", err)
	}
	if _, err := generateRequest("TooMany", strings.Join(append(maximum, "extra:int"), ",")); err == nil {
		t.Fatal("unbounded field list accepted")
	}
}

func TestRequestGenerationRejectsInvalidFieldsAndNames(t *testing.T) {
	for _, source := range []string{"", " ", "title", "title:string:required", "title:bytes", "title:", "title:string,", "title:string,Title:string", "first_name:string,firstName:int", "constructor:string", "class:string", "9name:string", "name-here:string", "日本語:string", strings.Repeat("a", 65) + ":string", strings.Repeat("x", 8193)} {
		if _, err := generateRequest("Register", source); err == nil {
			t.Errorf("invalid request fields accepted: %q", source)
		}
	}
	for _, name := range []string{"../Escape", "Admin/../Escape", "Request", "User.name", "User/", "/User"} {
		if _, err := generateRequest(name, "title:string"); err == nil {
			t.Errorf("invalid request name accepted: %q", name)
		}
	}
}

func TestRequestGenerationSources(t *testing.T) {
	for _, source := range []string{"json", "query", "form", "uri"} {
		file, err := generateRequestForSource("Read", "title:string,count:int,total:int64,id:uint64,ratio:float64,active:boolean", source)
		if err != nil {
			t.Fatal(source, err)
		}
		if !strings.Contains(file.Contents, "Input source: "+source) {
			t.Fatal("missing source contract", file.Contents)
		}
		if source != "json" && (!strings.Contains(file.Contents, `source.kind() != "`+source+`"`) || !strings.Contains(file.Contents, "math.IsNaN(parsed)")) {
			t.Fatal("source or finite-number checks missing", file.Contents)
		}
		if _, err := generateRequestForSource("Name", "name:string", source); err != nil {
			t.Fatal("text-only request rejected", err)
		}
	}
	if _, err := generateRequestForSource("Invalid", "title:string", "body"); err == nil {
		t.Fatal("unknown source accepted")
	}
}
