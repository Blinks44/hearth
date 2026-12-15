package ui

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
)

// TestNoUnconditionalDuplicateTooltips guards internal/ui against attaching
// unconditional .Tooltip(x) onto a text element or aiTag that already displays
// x directly. Use tipIfTruncated / clippedTip so tooltips appear only when the
// visible text is actually cut with "…".
func TestNoUnconditionalDuplicateTooltips(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var violations []string

	exprString := func(e ast.Expr) string {
		if e == nil {
			return ""
		}
		var buf bytes.Buffer
		if err := format.Node(&buf, fset, e); err != nil {
			return ""
		}
		return buf.String()
	}

	// rootTextArg walks a fluent method call chain (a.B().C().D()) and returns
	// the visible text expression if the chain starts with ui.Text(c, text),
	// clipped(c, text), or aiTag(c, text, ...).
	rootTextArg := func(expr ast.Expr) string {
		cur := expr
		for {
			call, ok := cur.(*ast.CallExpr)
			if !ok {
				return ""
			}
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				switch fn.Name {
				case "clipped", "aiTag":
					if len(call.Args) >= 2 {
						return exprString(call.Args[1])
					}
				}
				return ""
			case *ast.SelectorExpr:
				if id, ok := fn.X.(*ast.Ident); ok && id.Name == "ui" && fn.Sel.Name == "Text" {
					if len(call.Args) >= 2 {
						return exprString(call.Args[1])
					}
					return ""
				}
				cur = fn.X
			default:
				return ""
			}
		}
	}

	hasTruncatedCheck := func(cond ast.Expr) bool {
		found := false
		ast.Inspect(cond, func(n ast.Node) bool {
			if found {
				return false
			}
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Truncated" {
					found = true
					return false
				}
			}
			return true
		})
		return found
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}

		// Track per-function local variables assigned from ui.Text / clipped / aiTag.
		var inspectBlock func(stmts []ast.Stmt, textVars map[string]string, insideTruncatedIf bool)
		inspectExpr := func(expr ast.Expr, textVars map[string]string, insideTruncatedIf bool) {
			ast.Inspect(expr, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.FuncLit:
					// Inspect closure body with a shallow copy of outer textVars.
					inner := maps.Clone(textVars)
					inspectBlock(node.Body.List, inner, false)
					return false
				case *ast.CallExpr:
					sel, ok := node.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Tooltip" || len(node.Args) != 1 {
						return true
					}
					tipArg := exprString(node.Args[0])
					if tipArg == "" {
						return true
					}
					if rootArg := rootTextArg(sel.X); rootArg != "" && rootArg == tipArg && !insideTruncatedIf {
						pos := fset.Position(node.Pos())
						violations = append(violations, pos.String()+": unconditional Tooltip("+tipArg+") duplicates visible text; use tipIfTruncated or clippedTip")
						return true
					}
					if id, ok := sel.X.(*ast.Ident); ok && !insideTruncatedIf {
						if varArg, known := textVars[id.Name]; known && varArg == tipArg {
							pos := fset.Position(node.Pos())
							violations = append(violations, pos.String()+": unconditional "+id.Name+".Tooltip("+tipArg+") duplicates visible text; use tipIfTruncated")
						}
					}
				}
				return true
			})
		}

		inspectBlock = func(stmts []ast.Stmt, textVars map[string]string, insideTruncatedIf bool) {
			for _, st := range stmts {
				switch s := st.(type) {
				case *ast.AssignStmt:
					for _, rhs := range s.Rhs {
						inspectExpr(rhs, textVars, insideTruncatedIf)
					}
					if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
						if id, ok := s.Lhs[0].(*ast.Ident); ok {
							if arg := rootTextArg(s.Rhs[0]); arg != "" {
								textVars[id.Name] = arg
							} else {
								delete(textVars, id.Name)
							}
						}
					}
				case *ast.ExprStmt:
					inspectExpr(s.X, textVars, insideTruncatedIf)
				case *ast.IfStmt:
					if s.Init != nil {
						inspectBlock([]ast.Stmt{s.Init}, textVars, insideTruncatedIf)
					}
					inspectExpr(s.Cond, textVars, insideTruncatedIf)
					branchTrunc := insideTruncatedIf || hasTruncatedCheck(s.Cond)
					inspectBlock(s.Body.List, textVars, branchTrunc)
					if s.Else != nil {
						switch el := s.Else.(type) {
						case *ast.BlockStmt:
							inspectBlock(el.List, textVars, insideTruncatedIf)
						default:
							inspectBlock([]ast.Stmt{el}, textVars, insideTruncatedIf)
						}
					}
				case *ast.BlockStmt:
					inspectBlock(s.List, textVars, insideTruncatedIf)
				case *ast.ForStmt:
					if s.Body != nil {
						inspectBlock(s.Body.List, textVars, insideTruncatedIf)
					}
				case *ast.RangeStmt:
					if s.Body != nil {
						inspectBlock(s.Body.List, textVars, insideTruncatedIf)
					}
				case *ast.SwitchStmt:
					for _, clause := range s.Body.List {
						if cc, ok := clause.(*ast.CaseClause); ok {
							inspectBlock(cc.Body, textVars, insideTruncatedIf)
						}
					}
				case *ast.ReturnStmt:
					for _, r := range s.Results {
						inspectExpr(r, textVars, insideTruncatedIf)
					}
				}
			}
		}

		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				inspectBlock(fn.Body.List, map[string]string{}, false)
			}
		}
	}

	if len(violations) > 0 {
		t.Fatalf("found unconditional duplicate tooltips:\n%s", strings.Join(violations, "\n"))
	}
}

func TestPackagesRowTooltipOnlyWhenTruncated(t *testing.T) {
	shortName := "Homebrew"
	longName := strings.Repeat("LongPackageManagerName", 8)
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "packages",
		PackageManagers: []inventory.PackageManager{
			{ID: "brew", Name: shortName, Version: "4.4.18", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew"},
			{ID: "nix", Name: longName, Version: "2.24.0", Path: "/nix/bin/nix-env"},
		},
	}}}
	a.router.Push(packagesPage)
	tt := ui.NewTester(a.View, 1000, 680)
	tt.Advance(time.Second)

	// Resting on a fitting manager row must not open a redundant tooltip.
	shortRect, ok := tt.Find(shortName)
	if !ok {
		t.Fatalf("missing %q row: %q", shortName, tt.Texts())
	}
	beforeShort := countText(tt, shortName)
	tt.MoveTo(ui.Point{X: shortRect.X + 60, Y: shortRect.Y + 14})
	tt.Advance(time.Second)
	if after := countText(tt, shortName); after != beforeShort {
		t.Fatalf("non-truncated %q showed redundant tooltip (count %d -> %d)", shortName, beforeShort, after)
	}

	// Resting on a truncated manager name must show the full name in a tooltip.
	longRect, ok := tt.Find(longName)
	if !ok {
		t.Fatalf("missing %q row: %q", longName, tt.Texts())
	}
	beforeLong := countText(tt, longName)
	tt.MoveTo(ui.Point{X: longRect.X + 60, Y: longRect.Y + 14})
	tt.Advance(time.Second)
	if after := countText(tt, longName); after <= beforeLong {
		t.Fatalf("truncated %q did not show tooltip (count %d -> %d)", longName, beforeLong, after)
	}
}
