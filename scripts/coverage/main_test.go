package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyCompilerGlueIsExcluded(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "emitted.go")
	code := `package example
func __kinmokuseiNativeStore[T any](proof string,v T)T{return v}
func Store[T any](v T)T{return __kinmokuseiNativeStore("",v)}
func __kinmokuseiBindStore[T any](proof string)func(T)T{return func(v T)T{return __kinmokuseiNativeStore(proof,v)}}
func __kinmokuseiInitStore(){println("business constructor")}
func RealLogic(){println("business")}
func __kinmokuseiInspectNil(v any)bool{return v==nil}
func RealFactory[T any](v T)T{println("real logic");return v}
func testBusinessLogic(){println("implementation, not a fixture")}
`
	if err := os.WriteFile(source, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := exclusions(source)
	if err != nil {
		t.Fatal(err)
	}
	ignored := map[int]bool{}
	for _, r := range got {
		for i := r.start; i <= r.end; i++ {
			ignored[i] = true
		}
	}
	for _, n := range []int{3, 4, 7} {
		if !ignored[n] {
			t.Errorf("compiler glue line %d retained", n)
		}
	}
	for _, n := range []int{2, 5, 6, 8, 9} {
		if ignored[n] {
			t.Errorf("implementation line %d excluded", n)
		}
	}
}

func TestCompilerPanicBranchRequiresExactGeneratedShape(t *testing.T) {
	for _, test := range []struct {
		name, statement string
		generated       bool
	}{
		{"parameter", `if value == nil { panic("non-null parameter \"value\" failed at core.km:12:3") }`, true},
		{"storage", `if value == nil { panic("non-null storage boundary failed at core.km:12:3") }`, true},
		{"result", `if value == nil { panic("non-null result failed at core.km:12:3") }`, true},
		{"checked result", `if present && value == nil { panic("non-null result 2 failed at core.km:12:3") }`, true},
		{"successful Result", `if err == nil && value == nil { panic("non-null result failed at core.km:12:3") }`, true},
		{"explicit source assertion", `if value == nil { panic("non-null assertion failed at core.km:12:3") }`, false},
		{"business panic", `if value == nil { panic("database is unavailable") }`, false},
		{"incomplete marker", `if value == nil { panic("non-null result failed") }`, false},
		{"wrong parameter", `if other == nil { panic("non-null parameter \"value\" failed at core.km:12:3") }`, false},
		{"no position", `if value == nil { panic("non-null result failed at core.km") }`, false},
		{"invalid position", `if value == nil { panic("non-null result failed at core.km:0:3") }`, false},
		{"business statements", `if value == nil { record(); panic("non-null result failed at core.km:12:3") }`, false},
		{"business initializer", `if value := lookup(); value == nil { panic("non-null result failed at core.km:12:3") }`, false},
		{"business predicate", `if lookup() == nil { panic("non-null result failed at core.km:12:3") }`, false},
		{"business condition", `if enabled() && value == nil { panic("non-null result failed at core.km:12:3") }`, false},
		{"else", `if value == nil { panic("non-null result failed at core.km:12:3") } else { record() }`, false},
		{"nonliteral panic", `if value == nil { panic(message) }`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "emitted.go", "package example\nfunc check(){"+test.statement+"}", 0)
			if err != nil {
				t.Fatal(err)
			}
			statement := file.Decls[0].(*ast.FuncDecl).Body.List[0].(*ast.IfStmt)
			if got := compilerPanicBranch(statement); got != test.generated {
				t.Fatalf("generated = %v, want %v", got, test.generated)
			}
		})
	}
}

func TestInlineGuardFilteringRetainsNativeConstructorAndBusinessCounters(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(directory, "emitted.go")
	code := `package example
type Store struct { value *int }
func __kinmokuseiInitStore(this *Store, value *int) {
 if value == nil { panic("non-null parameter \"value\" failed at core.km:12:3") }; this.value = value
 if value == nil { panic("application validation failed") }
}
func __kinmokuseiNativeFactory[T any](value *int) *int {
 if value == nil { panic("non-null storage boundary failed at core.km:14:3") }
 return value
}
`
	if err := os.WriteFile(source, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, source, code, 0)
	if err != nil {
		t.Fatal(err)
	}
	entry := func(start, end token.Pos, statements, count int) string {
		from, until := positions.Position(start), positions.Position(end)
		return fmt.Sprintf("example/emitted.go:%d.%d,%d.%d %d %d\n", from.Line, from.Column, until.Line, until.Column, statements, count)
	}
	constructor := file.Decls[1].(*ast.FuncDecl)
	guard := constructor.Body.List[0].(*ast.IfStmt)
	assignment := constructor.Body.List[1]
	business := constructor.Body.List[2].(*ast.IfStmt)
	native := file.Decls[2].(*ast.FuncDecl)
	nativeGuard := native.Body.List[0].(*ast.IfStmt)
	// Keep the constructor's own nil validation even when it is unexecuted.
	kept := entry(constructor.Body.Lbrace, guard.Body.Lbrace, 1, 1) +
		entry(assignment.Pos(), assignment.End(), 1, 0) +
		entry(business.Body.Lbrace, business.Body.Rbrace, 1, 0) +
		entry(native.Body.List[1].Pos(), native.Body.List[1].End(), 1, 1) +
		strings.Replace(entry(guard.Body.Lbrace, guard.Body.Rbrace, 1, 0), "emitted.go", "business.go", 1)
	profile := "mode: set\n" + kept + entry(guard.Body.Lbrace, guard.Body.Rbrace, 1, 0) +
		entry(nativeGuard.Body.Lbrace, nativeGuard.Body.Rbrace, 1, 0)
	input, output := filepath.Join(directory, "raw.out"), filepath.Join(directory, "implementation.out")
	if err := os.WriteFile(input, []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := filter(source, input, output); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != "mode: set\n"+kept {
		t.Fatalf("filter removed implementation counters or kept generated panic counters:\n%s", actual)
	}
	unchanged, err := os.ReadFile(input)
	if err != nil || string(unchanged) != profile {
		t.Fatal("raw profile changed", err)
	}
}

func TestShadowedBuiltinsAreApplicationLogic(t *testing.T) {
	for _, parameters := range []string{"panic func(string), value *int", "nil *int, value *int"} {
		t.Run(parameters, func(t *testing.T) {
			code := "package example\nfunc check(" + parameters + `) {
 if value == nil { panic("non-null storage boundary failed at core.km:12:3") }
}`
			file, err := parser.ParseFile(token.NewFileSet(), "emitted.go", code, 0)
			if err != nil {
				t.Fatal(err)
			}
			statement := file.Decls[0].(*ast.FuncDecl).Body.List[0].(*ast.IfStmt)
			if compilerPanicBranch(statement) {
				t.Fatal("application-owned names were treated as compiler builtins")
			}
		})
	}
}

func TestInvalidCoverageRangesAreRejected(t *testing.T) {
	for _, position := range []string{"4,5", "4.0,5.1", "6.1,4.1", "4.9,4.1", "four.1,5.1"} {
		t.Run(position, func(t *testing.T) {
			directory := t.TempDir()
			source, profile := filepath.Join(directory, "emitted.go"), filepath.Join(directory, "raw.out")
			if err := os.WriteFile(source, []byte("package example\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(profile, []byte("mode: set\nemitted.go:"+position+" 1 0\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := filter(source, profile, filepath.Join(directory, "out")); err == nil || !strings.Contains(err.Error(), "coverage position") {
				t.Fatal("invalid profile was accepted", err)
			}
		})
	}
}
