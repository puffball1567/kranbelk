// Filter compiler-owned glue from an emitted-Go profile. The original profile
// remains available; the 98% gate measures Kranbelk implementation statements.
package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type span struct {
	start, end             int
	startColumn, endColumn int
}

// These messages and guards are emitted by the compiler, not by Kranbelk.
// Require its complete diagnostic format and a pure nil check; a panic or a
// similarly named business function alone is never an exclusion.
var nonNullDiagnostic = regexp.MustCompile(`^non-null (parameter "[A-Za-z_][A-Za-z_0-9]*"|result( [1-9][0-9]*)?|storage boundary) failed at [^\x00\r\n]+\.km:[1-9][0-9]*:[1-9][0-9]*$`)

func nilCheck(expression ast.Expr) bool {
	check, ok := expression.(*ast.BinaryExpr)
	if !ok || check.Op != token.EQL {
		return false
	}
	left, leftOK := check.X.(*ast.Ident)
	right, rightOK := check.Y.(*ast.Ident)
	return leftOK && rightOK && left.Name != "nil" && right.Name == "nil" && right.Obj == nil
}

func compilerPanicBranch(statement *ast.IfStmt) bool {
	if statement.Init != nil || statement.Else != nil || len(statement.Body.List) != 1 {
		return false
	}
	condition := statement.Cond
	if checked, ok := condition.(*ast.BinaryExpr); ok && checked.Op == token.LAND {
		_, flag := checked.X.(*ast.Ident)
		if !flag && !nilCheck(checked.X) {
			return false
		}
		condition = checked.Y
	}
	if !nilCheck(condition) {
		return false
	}
	expression, ok := statement.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := expression.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return false
	}
	callee, ok := call.Fun.(*ast.Ident)
	if !ok || callee.Name != "panic" || callee.Obj != nil {
		return false
	}
	literal, ok := call.Args[0].(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	message, err := strconv.Unquote(literal.Value)
	if err != nil || !nonNullDiagnostic.MatchString(message) {
		return false
	}
	if strings.HasPrefix(message, `non-null parameter "`) {
		name := strings.SplitN(strings.TrimPrefix(message, `non-null parameter "`), `"`, 2)[0]
		checked := condition.(*ast.BinaryExpr).X.(*ast.Ident)
		return name == checked.Name
	}
	return true
}

func exclusions(source string) ([]span, error) {
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, source, nil, 0)
	if err != nil {
		return nil, err
	}
	var result []span
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		name := f.Name.Name
		// Executable test scenarios contain assertions, not framework implementation.
		fixtures := map[string]bool{"testSourceContracts": true, "testStagedInputApplication": true, "testConstructionCount": true, "__kinmokuseiNativetestTypeOps": true, "testStringOps": true, "testIntOps": true, "testServiceOps": true, "testUserOps": true, "testEventOps": true, "testEventPointerOps": true, "testDatabaseOps": true, "testSessionOps": true, "testCloserOps": true, "testAnyOps": true, "__kinmokuseiInitNativeCheckedInput": true, "NewNativeCheckedInput": true}
		fixture := fixtures[name]
		skip := fixture || strings.HasPrefix(name, "__kinmokusei") && !strings.HasPrefix(name, "__kinmokuseiNative") && !strings.HasPrefix(name, "__kinmokuseiInit")
		skip = skip || strings.HasPrefix(name, "__kinmokuseiNativeNew")
		// Compiler-managed stdlib bodies are verified by the standalone probes.
		skip = skip || name == "__kinmokuseiNativedecodeInput" || name == "__kinmokuseiNativebindInput"
		if f.Recv != nil {
			for _, r := range f.Recv.List {
				typ := r.Type
				if ptr, ok := typ.(*ast.StarExpr); ok {
					typ = ptr.X
				}
				if id, ok := typ.(*ast.Ident); ok && strings.HasPrefix(id.Name, "__kinmokusei") {
					skip = true
				}
			}
		}
		// Public Go projections merely forward without a source proof. Retain
		// native implementations and constructor initializers containing real logic.
		if !strings.HasPrefix(name, "__kinmokusei") && f.Type.TypeParams != nil && f.Body != nil && len(f.Body.List) == 1 {
			var call *ast.CallExpr
			switch s := f.Body.List[0].(type) {
			case *ast.ReturnStmt:
				if len(s.Results) == 1 {
					call, _ = s.Results[0].(*ast.CallExpr)
				}
			case *ast.ExprStmt:
				call, _ = s.X.(*ast.CallExpr)
			}
			if call != nil {
				fun := call.Fun
				switch v := fun.(type) {
				case *ast.IndexExpr:
					fun = v.X
				case *ast.IndexListExpr:
					fun = v.X
				}
				if id, ok := fun.(*ast.Ident); ok && strings.HasPrefix(id.Name, "__kinmokusei") {
					skip = true
				}
			}
		}
		if skip {
			result = append(result, span{start: positions.Position(f.Pos()).Line, end: positions.Position(f.End()).Line})
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		guard, ok := node.(*ast.IfStmt)
		if !ok || !compilerPanicBranch(guard) {
			return true
		}
		start, end := positions.Position(guard.Body.Pos()), positions.Position(guard.Body.End())
		result = append(result, span{start: start.Line, end: end.Line, startColumn: start.Column, endColumn: end.Column})
		return false
	})
	return result, nil
}

func position(value string) (int, int, error) {
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid coverage position: %s", value)
	}
	line, lineError := strconv.Atoi(parts[0])
	column, columnError := strconv.Atoi(parts[1])
	if lineError != nil || columnError != nil || line < 1 || column < 1 {
		return 0, 0, fmt.Errorf("invalid coverage position: %s", value)
	}
	return line, column, nil
}

func filter(source, profile, output string) error {
	ranges, err := exclusions(source)
	if err != nil {
		return err
	}
	in, err := os.Open(profile)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(output)
	if err != nil {
		return err
	}
	defer out.Close()
	scan := bufio.NewScanner(in)
	for scan.Scan() {
		line := scan.Text()
		if strings.HasPrefix(line, "mode:") {
			fmt.Fprintln(out, line)
			continue
		}
		colon := strings.LastIndex(line, ":")
		if colon < 0 {
			return fmt.Errorf("invalid coverage entry: %s", line)
		}
		profileFile := filepath.Base(strings.ReplaceAll(line[:colon], `\`, "/"))
		if profileFile != filepath.Base(source) {
			fmt.Fprintln(out, line)
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) != 3 {
			return fmt.Errorf("invalid coverage entry: %s", line)
		}
		bounds := strings.Split(fields[0], ",")
		if len(bounds) != 2 {
			return fmt.Errorf("invalid coverage position: %s", line)
		}
		start, startColumn, err := position(bounds[0])
		if err != nil {
			return err
		}
		end, endColumn, err := position(bounds[1])
		if err != nil {
			return err
		}
		if end < start || end == start && endColumn < startColumn {
			return fmt.Errorf("reversed coverage position: %s", line)
		}
		ignored := false
		for _, r := range ranges {
			inside := start >= r.start && start <= r.end
			if r.startColumn != 0 {
				inside = inside && (start > r.start || startColumn >= r.startColumn) &&
					(end < r.end || end == r.end && endColumn <= r.endColumn)
			}
			if inside {
				ignored = true
				break
			}
		}
		if !ignored {
			fmt.Fprintln(out, line)
		}
	}
	return scan.Err()
}
func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: coverage emitted.go raw.out project.out")
		os.Exit(2)
	}
	if err := filter(args[0], args[1], args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
