// Copyright 2026 The CCGO Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sauce

import (
	"reflect"
	"strings"

	"modernc.org/gc/v3"
)

// UnreachableCodeElimination removes the statements go vet reports as
// unreachable code, for example a goto that follows a return. C allows such
// statements and ccgo translates them, but vet complains, and OctoGo refuses
// them. Removing a goto can leave its label without any use, which Go refuses,
// so such a label is removed too. That can make the statement it labeled
// unreachable in turn, so the two steps repeat until nothing changes.
//
// The rules are those of vet's unreachable check: a labeled statement is
// reachable when its label is the target of a goto, and a declaration in
// unreachable code is kept, because later code can refer to what it declares.
//
// Removed code can also hold the last use of a local variable declared before
// it, which Go refuses as well. For such a variable, "_ = x" is written before
// the statement after which the code was unreachable.
func UnreachableCodeElimination(filename string, buf []byte) (out []byte, err error) {
	ast, err := gc.ParseFile(filename, buf)
	if err != nil {
		return nil, err
	}

	var bodies []*gc.BlockNode
	walk(ast.SourceFile, func(n gc.Node, mode int) {
		if mode != walkPre {
			return
		}

		switch x := n.(type) {
		case *gc.FunctionDeclNode:
			if x.FunctionBody != nil {
				bodies = append(bodies, x.FunctionBody.Block)
			}
		case *gc.MethodDeclNode:
			if x.FunctionBody != nil {
				bodies = append(bodies, x.FunctionBody.Block)
			}
		case *gc.FunctionLitNode:
			if x.FunctionBody != nil {
				bodies = append(bodies, x.FunctionBody.Block)
			}
		}
	})
	u := &unreachable{
		dead:      map[gc.Node]bool{},
		declOf:    map[varKey]gc.Node{},
		decls:     map[*gc.Scope]map[string]gc.Node{},
		names:     map[*gc.Scope]map[string]struct{}{},
		pending:   map[gc.Node]*varSet{},
		unlabeled: map[*gc.LabeledStmtNode]bool{},
	}
	for _, body := range bodies {
		if body != nil && !u.dead[body] {
			u.function(body)
		}
	}
	u.keepUsed(ast.SourceFile)
	return []byte(ast.SourceFile.Source(true)), nil
}

// varKey identifies a local variable.
type varKey struct {
	scope *gc.Scope
	name  string
}

// varSet is a set of local variables in the order they were added.
type varSet struct {
	keys []varKey
	set  map[varKey]bool
}

type unreachable struct {
	anchors     []gc.Node                         // The keys of pending, in the order they were added.
	breakTarget gc.Node                           // The statement an unlabeled break leaves.
	dead        map[gc.Node]bool                  // Removed nodes.
	declOf      map[varKey]gc.Node                // Local variable: its declaration.
	decls       map[*gc.Scope]map[string]gc.Node  // Cache for local.
	gotos       map[string]int                    // Label: live gotos.
	hasBreak    map[gc.Node]bool                  // Statement: a live break leaves it.
	labels      map[string]gc.Node                // Label: the statement it labels.
	names       map[*gc.Scope]map[string]struct{} // Cache for declScope.
	pending     map[gc.Node]*varSet               // Statement: the local variables used in the code removed after it.
	reachable   bool
	refs        map[string]int               // Label: live goto, break and continue statements.
	removed     bool                         // A pass removed something.
	unlabeled   map[*gc.LabeledStmtNode]bool // Labeled statements whose label was removed.
}

func (u *unreachable) function(body *gc.BlockNode) {
	for {
		u.removed = false
		u.findLabels(body)
		for ls, l := range u.labeledStmts(body) {
			if u.refs[ls.Label.IDENT.Src()] == 0 {
				u.removeLabel(ls, l)
			}
		}
		u.reachable = true
		u.findDead(body)
		if !u.removed {
			return
		}
	}
}

// labeledStmts returns the labeled statements of a function body that still
// have their label, each with the statement list element that holds it, if
// any.
func (u *unreachable) labeledStmts(body *gc.BlockNode) (r map[*gc.LabeledStmtNode]*gc.StatementListNode) {
	r = map[*gc.LabeledStmtNode]*gc.StatementListNode{}
	u.statements(body, nil, func(n gc.Node, l *gc.StatementListNode) {
		if x, ok := n.(*gc.LabeledStmtNode); ok && !u.unlabeled[x] {
			r[x] = l
		}
	})
	return r
}

// removeLabel removes the label of n. l is the statement list element that
// holds n, or nil.
func (u *unreachable) removeLabel(n *gc.LabeledStmtNode, l *gc.StatementListNode) {
	n.Label.IDENT.SetSrc("")
	n.COLON.SetSrc("")
	if isNil(n.Statement) && l != nil && l.SEMICOLON.IsValid() && l.SEMICOLON.Src() == ";" {
		// "L:\n\t;": a lone ";" would make gofmt write a later "L:" before
		// "}" as "L:\n\t;".
		l.SEMICOLON.SetSrc("")
	}
	u.unlabeled[n] = true
	u.removed = true
}

// remove removes the unreachable statement n. anchor is the live statement
// after which n cannot be reached. The local variables n uses are recorded for
// anchor, see keepUsed.
func (u *unreachable) remove(n, anchor gc.Node) {
	walk(n, func(n gc.Node, mode int) {
		switch mode {
		case walkPre:
			u.dead[n] = true // Includes the bodies of function literals.
			if vs := u.pending[n]; vs != nil {
				// n follows anchor and is now removed as well.
				delete(u.pending, n)
				for _, k := range vs.keys {
					u.addPending(anchor, k)
				}
			}
			switch x := n.(type) {
			case *gc.OperandNameNode:
				u.deadRef(anchor, x.Name.Src(), x.LexicalScope())
			case *gc.OperandQualifiedNameNode:
				// gc parses x.f as a qualified identifier.
				u.deadRef(anchor, x.Name.PackageName.Src(), x.LexicalScope())
			}
		case walkTok:
			if tok := n.(gc.Token); tok.IsValid() {
				tok.SetSep("")
				tok.SetSrc("")
			}
		}
	})
	u.dead[n] = true
	u.removed = true
}

// deadRef records for anchor the reference to nm, seen from scope, if it names
// a local variable.
func (u *unreachable) deadRef(anchor gc.Node, nm string, scope *gc.Scope) {
	if k, decl := u.local(nm, scope); decl != nil {
		u.declOf[k] = decl
		u.addPending(anchor, k)
	}
}

func (u *unreachable) addPending(anchor gc.Node, k varKey) {
	vs := u.pending[anchor]
	if vs == nil {
		vs = &varSet{set: map[varKey]bool{}}
		u.pending[anchor] = vs
		u.anchors = append(u.anchors, anchor)
	}
	if !vs.set[k] {
		vs.set[k] = true
		vs.keys = append(vs.keys, k)
	}
}

// local returns the declaration of nm, seen from scope, if it is a variable
// declared in a function body. Parameters are not, Go does not require their
// use.
func (u *unreachable) local(nm string, scope *gc.Scope) (k varKey, decl gc.Node) {
	if nm == "_" {
		return k, nil
	}

	sc := declScope(nm, scope, u.names)
	if sc == nil || sc.Kind() != gc.OtherScope {
		return k, nil
	}

	m := u.decls[sc]
	if m == nil {
		m = map[string]gc.Node{}
		sc.Iterate(func(name string, n gc.Node) bool {
			m[name] = n
			return false
		})
		u.decls[sc] = m
	}
	switch n := m[nm].(type) {
	case *gc.ShortVarDeclNode, *gc.VarSpecNode, *gc.VarSpec2Node:
		return varKey{sc, nm}, n
	}

	return k, nil
}

// keepUsed writes "_ = x;" before an anchor, see remove, for every live local
// variable x that the code removed after the anchor used, and that has no use
// left. Go counts every reference to a variable as a use, except as an operand
// of the left side of an "=" assignment.
//
// Such an x is in scope at the anchor. The anchor is in the same statement list
// as the removed code that used x, it is not a declaration, and the
// declaration of x is live, so it is not in the removed code either. The
// declaration therefore precedes the anchor, in that list or in a block that
// encloses it, and nothing between them can shadow x without also shadowing it
// in the removed code.
func (u *unreachable) keepUsed(file gc.Node) {
	if len(u.pending) == 0 {
		return
	}

	names := map[string]bool{}
	for _, vs := range u.pending {
		for _, k := range vs.keys {
			names[k.name] = true
		}
	}
	used := map[varKey]bool{}
	assigned := map[*gc.OperandNameNode]bool{}
	ref := func(nm string, scope *gc.Scope) {
		if names[nm] {
			if k, decl := u.local(nm, scope); decl != nil {
				used[k] = true
			}
		}
	}
	walk(file, func(n gc.Node, mode int) {
		if mode != walkPre || u.dead[n] {
			return
		}

		switch x := n.(type) {
		case *gc.AssignmentNode:
			if x.Op.Src() == "=" {
				for l := x.ExpressionList; l != nil; l = l.List {
					if y, ok := l.Expression.(*gc.OperandNameNode); ok {
						assigned[y] = true
					}
				}
			}
		case *gc.OperandNameNode:
			if !assigned[x] {
				ref(x.Name.Src(), x.LexicalScope())
			}
		case *gc.OperandQualifiedNameNode:
			ref(x.Name.PackageName.Src(), x.LexicalScope())
		}
	})
	for _, anchor := range u.anchors {
		vs := u.pending[anchor]
		if vs == nil {
			continue
		}

		var b strings.Builder
		for _, k := range vs.keys {
			if used[k] || u.dead[u.declOf[k]] {
				continue
			}

			used[k] = true // One use is enough.
			b.WriteString("_ = ")
			b.WriteString(k.name)
			b.WriteString("; ")
		}
		if b.Len() != 0 {
			tok := firstToken(anchor)
			tok.SetSrc(b.String() + tok.Src())
		}
	}
}

func firstToken(n gc.Node) (r gc.Token) {
	walk(n, func(n gc.Node, mode int) {
		if mode == walkTok && !r.IsValid() {
			r = n.(gc.Token)
		}
	})
	return r
}

func isNil(n gc.Node) bool {
	if n == nil {
		return true
	}

	v := reflect.ValueOf(n)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// statements calls f for every live statement of a function body, nested
// statements included, but not for the statements of function literals. The
// second argument of f is the statement list element that holds the
// statement, or nil.
func (u *unreachable) statements(n gc.Node, list *gc.StatementListNode, f func(gc.Node, *gc.StatementListNode)) {
	if isNil(n) || u.dead[n] {
		return
	}

	switch x := n.(type) {
	case *gc.BlockNode:
		u.statements(x.StatementList, nil, f)
		return
	case *gc.StatementListNode:
		for l := x; l != nil; l = l.List {
			u.statements(l.Statement, l, f)
		}
		return
	}

	f(n, list)
	switch x := n.(type) {
	case *gc.ForStmtNode:
		u.statements(x.Block, nil, f)
	case *gc.IfElseStmtNode:
		u.statements(x.Block, nil, f)
		u.statements(x.ElseClause, nil, f)
	case *gc.IfStmtNode:
		u.statements(x.Block, nil, f)
	case *gc.LabeledStmtNode:
		u.statements(x.Statement, nil, f)
	case *gc.SelectStmtNode:
		for l := x.CommClauseList; l != nil; l = l.List {
			if l.CommClause != nil {
				u.statements(l.CommClause.StatementList, nil, f)
			}
		}
	case *gc.SwitchStmtNode:
		u.statements(x.ExprSwitchStmt, nil, f)
		u.statements(x.TypeSwitchStmt, nil, f)
	case *gc.ExprSwitchStmtNode:
		for l := x.ExprCaseClauseList; l != nil; l = l.List {
			u.statements(l.StatementList, nil, f)
		}
	case *gc.TypeSwitchStmtNode:
		for l := x.TypeCaseClauseList; l != nil; l = l.List {
			if l.TypeCaseClause != nil {
				u.statements(l.TypeCaseClause.StatementList, nil, f)
			}
		}
	}
}

// findLabels counts the live uses of each label and finds the statements a
// live break leaves.
func (u *unreachable) findLabels(body *gc.BlockNode) {
	u.gotos = map[string]int{}
	u.hasBreak = map[gc.Node]bool{}
	u.labels = map[string]gc.Node{}
	u.refs = map[string]int{}
	u.breakTarget = nil
	u.findLabels0(body)
}

func (u *unreachable) findLabels0(n gc.Node) {
	if isNil(n) || u.dead[n] {
		return
	}

	switch x := n.(type) {
	case *gc.BlockNode:
		u.findLabels0(x.StatementList)
	case *gc.StatementListNode:
		for l := x; l != nil; l = l.List {
			u.findLabels0(l.Statement)
		}
	case *gc.LabeledStmtNode:
		if !u.unlabeled[x] {
			u.labels[x.Label.IDENT.Src()] = x.Statement
		}
		u.findLabels0(x.Statement)
	case *gc.GotoStmtNode:
		nm := x.Label.IDENT.Src()
		u.gotos[nm]++
		u.refs[nm]++
	case *gc.BreakStmtNode:
		target := u.breakTarget
		if x.Label != nil {
			nm := x.Label.IDENT.Src()
			u.refs[nm]++
			target = u.labels[nm]
		}
		if target != nil {
			u.hasBreak[target] = true
		}
	case *gc.ContinueStmtNode:
		if x.Label != nil {
			u.refs[x.Label.IDENT.Src()]++
		}
	case *gc.ForStmtNode:
		defer u.setBreakTarget(x)()
		u.findLabels0(x.Block)
	case *gc.IfElseStmtNode:
		u.findLabels0(x.Block)
		u.findLabels0(x.ElseClause)
	case *gc.IfStmtNode:
		u.findLabels0(x.Block)
	case *gc.SelectStmtNode:
		defer u.setBreakTarget(x)()
		for l := x.CommClauseList; l != nil; l = l.List {
			if l.CommClause != nil {
				u.findLabels0(l.CommClause.StatementList)
			}
		}
	case *gc.SwitchStmtNode:
		defer u.setBreakTarget(x)()
		u.switchLabels(x.ExprSwitchStmt, x.TypeSwitchStmt)
	case *gc.ExprSwitchStmtNode:
		defer u.setBreakTarget(x)()
		u.switchLabels(x, nil)
	case *gc.TypeSwitchStmtNode:
		defer u.setBreakTarget(x)()
		u.switchLabels(nil, x)
	}
}

func (u *unreachable) switchLabels(e *gc.ExprSwitchStmtNode, t *gc.TypeSwitchStmtNode) {
	if e != nil {
		for l := e.ExprCaseClauseList; l != nil; l = l.List {
			u.findLabels0(l.StatementList)
		}
	}
	if t != nil {
		for l := t.TypeCaseClauseList; l != nil; l = l.List {
			if l.TypeCaseClause != nil {
				u.findLabels0(l.TypeCaseClause.StatementList)
			}
		}
	}
}

func (u *unreachable) setBreakTarget(n gc.Node) func() {
	save := u.breakTarget
	u.breakTarget = n
	return func() { u.breakTarget = save }
}

// statementList removes the statements of l that cannot be reached. Such a
// statement starts a run of them that ends before the next statement a goto
// reaches. A run that holds a declaration is kept whole: later code can use
// what it declares, and the run can hold the only use of it, which Go requires.
func (u *unreachable) statementList(l *gc.StatementListNode) {
	var anchor gc.Node // The last live statement.
	for ; l != nil; l = l.List {
		s := l.Statement
		if isNil(s) || u.dead[s] {
			continue
		}

		if u.gotoTarget(s) {
			u.reachable = true
		}
		if u.reachable {
			anchor = s
			u.findDead(s)
			continue
		}

		var run []gc.Node
		decl := false
		for ; ; l = l.List {
			if s := l.Statement; !isNil(s) && !u.dead[s] {
				run = append(run, s)
				decl = decl || isDecl(s)
			}
			if next := l.List; next == nil || u.gotoTarget(next.Statement) {
				break
			}
		}
		if decl || anchor == nil {
			// A list starts reachable, so anchor is never nil here.
			continue
		}

		for _, s := range run {
			switch x := s.(type) {
			case *gc.EmptyStmtNode:
				// vet does not report it.
			case *gc.LabeledStmtNode:
				if u.unlabeled[x] && isNil(x.Statement) {
					break // Nothing is left of it.
				}

				u.remove(x, anchor)
			default:
				u.remove(x, anchor)
			}
		}
	}
}

// gotoTarget reports whether a live goto targets n, or a statement it labels.
func (u *unreachable) gotoTarget(n gc.Node) bool {
	for {
		x, ok := n.(*gc.LabeledStmtNode)
		if !ok || isNil(x) {
			return false
		}

		if !u.unlabeled[x] && u.gotos[x.Label.IDENT.Src()] != 0 {
			return true
		}

		n = x.Statement
	}
}

func isDecl(n gc.Node) bool {
	for {
		switch x := n.(type) {
		case *gc.ConstDeclNode, *gc.ShortVarDeclNode, *gc.TypeDeclNode, *gc.VarDeclNode:
			return true
		case *gc.LabeledStmtNode:
			if isNil(x) {
				return false
			}

			n = x.Statement
		default:
			return false
		}
	}
}

// findDead follows vet's unreachable check and removes what it would report.
func (u *unreachable) findDead(n gc.Node) {
	if isNil(n) || u.dead[n] {
		return
	}

	switch x := n.(type) {
	case *gc.BlockNode:
		u.findDead(x.StatementList)
	case *gc.StatementListNode:
		u.statementList(x)
	case *gc.BreakStmtNode, *gc.ContinueStmtNode, *gc.FallthroughStmtNode, *gc.GotoStmtNode, *gc.ReturnStmtNode:
		u.reachable = false
	case *gc.PrimaryExprNode:
		if u.isPanic(x) {
			u.reachable = false
		}
	case *gc.ForStmtNode:
		u.findDead(x.Block)
		switch {
		case x.RangeClause != nil:
			u.reachable = true
		case x.ForClause != nil:
			u.reachable = x.ForClause.Condition != nil || u.hasBreak[x]
		default:
			u.reachable = x.Condition != nil || u.hasBreak[x]
		}
	case *gc.IfElseStmtNode:
		u.findDead(x.Block)
		r := u.reachable
		u.reachable = true
		u.findDead(x.ElseClause)
		u.reachable = u.reachable || r
	case *gc.IfStmtNode:
		u.findDead(x.Block)
		u.reachable = true
	case *gc.LabeledStmtNode:
		u.findDead(x.Statement)
	case *gc.SelectStmtNode:
		anyReachable := false
		for l := x.CommClauseList; l != nil; l = l.List {
			if l.CommClause != nil {
				u.reachable = true
				u.findDead(l.CommClause.StatementList)
				anyReachable = anyReachable || u.reachable
			}
		}
		u.reachable = anyReachable || u.hasBreak[x]
	case *gc.SwitchStmtNode:
		u.switchDead(x, x.ExprSwitchStmt, x.TypeSwitchStmt)
	case *gc.ExprSwitchStmtNode:
		u.switchDead(x, x, nil)
	case *gc.TypeSwitchStmtNode:
		u.switchDead(x, nil, x)
	}
}

func (u *unreachable) switchDead(n gc.Node, e *gc.ExprSwitchStmtNode, t *gc.TypeSwitchStmtNode) {
	anyReachable := false
	hasDefault := false
	if e != nil {
		for l := e.ExprCaseClauseList; l != nil; l = l.List {
			switch c := l.ExprSwitchCase.(type) {
			case *gc.ExprSwitchCaseNode:
				hasDefault = hasDefault || c.DEFAULT.IsValid()
			case *gc.ExprSwitchCase2Node:
				hasDefault = hasDefault || c.DEFAULT.IsValid()
			}
			u.reachable = true
			u.findDead(l.StatementList)
			anyReachable = anyReachable || u.reachable
		}
	}
	if t != nil {
		for l := t.TypeCaseClauseList; l != nil; l = l.List {
			if l.TypeCaseClause == nil {
				continue
			}

			if c := l.TypeCaseClause.TypeSwitchCase; c != nil {
				hasDefault = hasDefault || c.DEFAULT.IsValid()
			}
			u.reachable = true
			u.findDead(l.TypeCaseClause.StatementList)
			anyReachable = anyReachable || u.reachable
		}
	}
	u.reachable = anyReachable || u.hasBreak[n] || !hasDefault
}

// isPanic reports whether n is a call of the predeclared panic.
func (u *unreachable) isPanic(n *gc.PrimaryExprNode) bool {
	if _, ok := n.Postfix.(*gc.ArgumentsNode); !ok {
		return false
	}

	x, ok := n.PrimaryExpr.(*gc.OperandNameNode)
	return ok && x.Name.Src() == "panic" && declScope("panic", x.LexicalScope(), u.names) == nil
}
