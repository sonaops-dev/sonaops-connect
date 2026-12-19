package contract

import (
	"github.com/google/cel-go/common/ast"
	"slices"
)

// Positions count Unicode code points, as in CEL source metadata.
type ExpressionReference struct {
	Alias  string `json:"alias"`
	Offset int    `json:"offset"`
}

func expressionReferences(spec *Expression, checked *expressionCheck) []ExpressionReference {
	tree := checked.ast.NativeRep()
	code := []rune(spec.Code)
	refs := []ExpressionReference{}
	var walk func(ast.NavigableExpr)
	walk = func(node ast.NavigableExpr) {
		if node.Kind() == ast.IdentKind {
			alias := node.AsIdent()
			if _, ok := spec.Inputs[alias]; !ok || shadowed(node, alias) {
				return
			}
			span, ok := tree.SourceInfo().GetOffsetRange(node.ID())
			start := int(span.Start)
			end := start + len([]rune(alias))
			if ok && start >= 0 && end <= len(code) && string(code[start:end]) == alias {
				refs = append(refs, ExpressionReference{alias, start})
			}
		}
		for _, child := range node.Children() {
			walk(child)
		}
	}
	walk(ast.NavigateAST(tree))
	slices.SortFunc(refs, func(a, b ExpressionReference) int { return a.Offset - b.Offset })
	return slices.Compact(refs)
}

// CEL macros introduce local iteration variables in loop conditions and steps.
func shadowed(child ast.NavigableExpr, name string) bool {
	for parent, ok := child.Parent(); ok; parent, ok = child.Parent() {
		if parent.Kind() == ast.ComprehensionKind {
			c := parent.AsComprehension()
			if (child.ID() == c.LoopStep().ID() || child.ID() == c.LoopCondition().ID()) && (name == c.IterVar() || name == c.IterVar2() || name == c.AccuVar()) {
				return true
			}
			if child.ID() == c.Result().ID() && name == c.AccuVar() {
				return true
			}
		}
		child = parent
	}
	return false
}
