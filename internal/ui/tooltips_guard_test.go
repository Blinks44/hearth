package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

// TestNoDoubleTooltips guards against attaching two Tooltip overlays to the same
// mygo ui.Element (either directly in a call chain, via a helper that already
// calls .Tooltip/.TooltipBase, or by mutating a local variable that already
// received a tooltip). In mygo every Tooltip() call registers a separate overlay,
// so calling it twice on one element renders two overlapping black tooltips.
func TestNoDoubleTooltips(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/ui dir: %v", err)
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, parseErr := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		files[name] = f
	}

	// 1. Collect all top-level functions/methods returning ui.Element.
	elemFuncs := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || !returnsUIElement(fn.Type) {
				continue
			}
			elemFuncs[fn.Name.Name] = fn
		}
	}

	// 2. Transitive closure of ui.Element helpers that attach a tooltip internally.
	tooltipHelpers := map[string]bool{}
	for name, fn := range elemFuncs {
		if bodyCallsTooltip(fn.Body) {
			tooltipHelpers[name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for name, fn := range elemFuncs {
			if tooltipHelpers[name] {
				continue
			}
			if bodyCallsAny(fn.Body, tooltipHelpers) {
				tooltipHelpers[name] = true
				changed = true
			}
		}
	}

	// 3. Inspect every file for chained double tooltips and variable re-tooltips.
	for _, f := range files {
		// Walk each function body separately so local variable tracking stays scoped.
		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CallExpr:
				if target := tooltipTargetExpr(node); target != nil {
					if rootHasTooltip(target, tooltipHelpers) {
						t.Errorf("%s: double Tooltip attached to element chain", fset.Position(node.Pos()))
					}
				}
			case *ast.BlockStmt:
				checkBlockVarTooltips(t, fset, node, tooltipHelpers)
			}
			return true
		})
	}
}

func returnsUIElement(ft *ast.FuncType) bool {
	if ft.Results == nil {
		return false
	}
	for _, r := range ft.Results.List {
		sel, ok := r.Type.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == "ui" && sel.Sel.Name == "Element" {
			return true
		}
	}
	return false
}

func bodyCallsTooltip(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if isMethodCall(call, "Tooltip") || isMethodCall(call, "TooltipBase") {
			found = true
			return false
		}
		return true
	})
	return found
}

func bodyCallsAny(body *ast.BlockStmt, names map[string]bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if name := calledFuncName(call); names[name] {
			found = true
			return false
		}
		return true
	})
	return found
}

func isMethodCall(call *ast.CallExpr, method string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == method
}

func calledFuncName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		return fn.Sel.Name
	default:
		return ""
	}
}

// rootHasTooltip reports whether expr (the receiver of a .Tooltip(...) call)
// already has a tooltip attached earlier in its fluent call chain or comes
// from a helper known to attach a tooltip.
func rootHasTooltip(expr ast.Expr, tooltipHelpers map[string]bool) bool {
	for {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return false
		}
		if isMethodCall(call, "Tooltip") {
			return true
		}
		if name := calledFuncName(call); tooltipHelpers[name] {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		expr = sel.X
	}
}

func checkBlockVarTooltips(t *testing.T, fset *token.FileSet, block *ast.BlockStmt, tooltipHelpers map[string]bool) {
	t.Helper()
	declared := map[string]bool{}
	hasTip := map[string]token.Pos{}
	for _, stmt := range block.List {
		switch s := stmt.(type) {
		case *ast.DeclStmt:
			if gd, ok := s.Decl.(*ast.GenDecl); ok {
				for _, spec := range gd.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						for _, id := range vs.Names {
							if id.Name != "_" {
								declared[id.Name] = true
							}
						}
					}
				}
			}
		case *ast.AssignStmt:
			if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
				if id, ok := s.Lhs[0].(*ast.Ident); ok && id.Name != "_" {
					declared[id.Name] = true
					if rootHasTooltip(s.Rhs[0], tooltipHelpers) {
						hasTip[id.Name] = s.Pos()
					} else {
						delete(hasTip, id.Name)
					}
				}
			}
		case *ast.ExprStmt:
			checkExprVarTooltips(t, fset, s.X, declared, hasTip)
		case *ast.IfStmt:
			checkIfVarTooltips(t, fset, s, declared, hasTip)
		}
	}
}

func checkIfVarTooltips(t *testing.T, fset *token.FileSet, stmt *ast.IfStmt, declared map[string]bool, hasTip map[string]token.Pos) {
	t.Helper()
	ast.Inspect(stmt.Body, func(n ast.Node) bool {
		if _, isFunc := n.(*ast.FuncLit); isFunc {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			checkCallOnTippedVar(t, fset, call, declared, hasTip)
		}
		return true
	})
	if stmt.Else != nil {
		if elseIf, ok := stmt.Else.(*ast.IfStmt); ok {
			checkIfVarTooltips(t, fset, elseIf, declared, hasTip)
		} else if elseBlock, ok := stmt.Else.(*ast.BlockStmt); ok {
			ast.Inspect(elseBlock, func(n ast.Node) bool {
				if _, isFunc := n.(*ast.FuncLit); isFunc {
					return false
				}
				if call, ok := n.(*ast.CallExpr); ok {
					checkCallOnTippedVar(t, fset, call, declared, hasTip)
				}
				return true
			})
		}
	}
}

func tooltipTargetExpr(call *ast.CallExpr) ast.Expr {
	if isMethodCall(call, "Tooltip") {
		return call.Fun.(*ast.SelectorExpr).X
	}
	if (isMethodCall(call, "TooltipBase") || calledFuncName(call) == "consoleTooltip") && len(call.Args) >= 2 {
		return call.Args[1]
	}
	return nil
}

func checkExprVarTooltips(t *testing.T, fset *token.FileSet, expr ast.Expr, declared map[string]bool, hasTip map[string]token.Pos) {
	t.Helper()
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return
	}
	if name := checkCallOnTippedVar(t, fset, call, declared, hasTip); name != "" {
		hasTip[name] = call.Pos()
		return
	}
	if target := tooltipTargetExpr(call); target != nil {
		if id := rootIdent(target); id != "" && declared[id] {
			hasTip[id] = call.Pos()
		}
	}
}

func checkCallOnTippedVar(t *testing.T, fset *token.FileSet, call *ast.CallExpr, declared map[string]bool, hasTip map[string]token.Pos) string {
	t.Helper()
	target := tooltipTargetExpr(call)
	if target == nil {
		return ""
	}
	id := rootIdent(target)
	if id == "" || !declared[id] {
		return ""
	}
	if prev, ok := hasTip[id]; ok {
		t.Errorf("%s: variable %q already received a tooltip at %s", fset.Position(call.Pos()), id, fset.Position(prev))
		return id
	}
	return ""
}

func rootIdent(expr ast.Expr) string {
	for {
		switch e := expr.(type) {
		case *ast.Ident:
			return e.Name
		case *ast.CallExpr:
			sel, ok := e.Fun.(*ast.SelectorExpr)
			if !ok {
				return ""
			}
			expr = sel.X
		default:
			return ""
		}
	}
}

func TestQuotasHideProviderSingleTooltip(t *testing.T) {
	a := NewApp()
	inactive := []aiquota.ProviderQuota{{
		Provider:  aiquota.ProviderClaude,
		Name:      "Claude Code",
		Installed: true,
		Status:    aiquota.StatusSignedOut,
	}}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(360), style.Padding(24)).Children(func() {
			a.quotasInactiveCard(inactive)
		})
	}, 600, 400)
	tt.Advance(time.Second)

	btnLabel := locales.QuotasHideProvider() + " Claude Code"
	btn, ok := tt.Find(btnLabel)
	if !ok {
		t.Fatalf("missing hide provider button %q", btnLabel)
	}
	if got := countText(tt, btnLabel); got != 1 {
		t.Fatalf("expected button label %q once before hover, got %d; texts=%q", btnLabel, got, tt.Texts())
	}
	tt.MoveTo(ui.Point{X: btn.X + btn.W/2, Y: btn.Y + btn.H/2})
	tt.Advance(time.Second)

	if got := countText(tt, locales.QuotasHideProvider()); got != 1 {
		t.Fatalf("expected 1 %q tooltip, got %d; texts=%q", locales.QuotasHideProvider(), got, tt.Texts())
	}
	if got := countText(tt, btnLabel); got != 1 {
		t.Fatalf("unexpected second tooltip %q rendered alongside %q (count=%d); texts=%q", btnLabel, locales.QuotasHideProvider(), got, tt.Texts())
	}
}

func TestConsoleLinkTooltip(t *testing.T) {
	plainLine := kube.LogLine{Text: "Local: http://localhost:3000/"}
	oscLine := kube.LogLine{
		Text: "See Guide",
		Spans: []termbuf.Span{
			{Text: "See "},
			{Text: "Guide", Link: "https://example.com/guide"},
		},
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(420), style.Padding(24), style.Gap(12), style.Background(logSurfaceBg)).Children(func() {
			ui.Row().Style(style.Width(372)).Children(func() {
				renderLogLineText(plainLine, logTextFg, nil, false, false)
			})
			ui.Row().Style(style.Width(372)).Children(func() {
				renderLogLineText(oscLine, logTextFg, nil, false, false)
			})
		})
	}, 500, 260)
	tt.Advance(time.Second)

	// Plain auto-detected URL matches its visible text: hovering it must not show a duplicate tooltip.
	urlRect, ok := tt.Find("http://localhost:3000/")
	if !ok {
		t.Fatal("missing auto-detected URL link")
	}
	tt.MoveTo(ui.Point{X: urlRect.X + urlRect.W/2, Y: urlRect.Y + urlRect.H/2})
	tt.Advance(time.Second)
	if got := countText(tt, "http://localhost:3000/"); got != 0 {
		t.Fatalf("expected no duplicate tooltip for plain URL, got %d occurrences; texts=%q", got, tt.Texts())
	}

	// OSC-8 link with a custom label should show its target URL in a tooltip.
	guideRect, ok := tt.Find("Guide")
	if !ok {
		t.Fatal("missing OSC-8 Guide link")
	}
	tt.MoveTo(ui.Point{X: guideRect.X + guideRect.W/2, Y: guideRect.Y + guideRect.H/2})
	tt.Advance(time.Second)
	if got := countText(tt, "https://example.com/guide"); got != 1 {
		t.Fatalf("expected 1 target URL tooltip for OSC-8 link, got %d; texts=%q", got, tt.Texts())
	}
}
