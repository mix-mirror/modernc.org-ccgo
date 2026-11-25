// Copyright 2022 The CCGO Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ccgo // import "modernc.org/ccgo/v4/lib"

import (
	"fmt"
	"sort"
	"strings"

	"modernc.org/cc/v4"
)

func (c *ctx) statement(w writer, n *cc.Statement) {
	if c.f.autovarNesting == 0 {
		defer c.f.rewindAutovars()
	}
	sep := sep(n)
	if c.task.positions {
		sep = strings.TrimRight(sep, "\n\r\t ")
	}
	switch n.Case {
	case cc.StatementLabeled: // LabeledStatement
		w.w("%s%s", sep, c.posComment(n))
		c.labeledStatement(w, n.LabeledStatement)
	case cc.StatementCompound: // CompoundStatement
		//TODO- c.compoundStatement(w, n.CompoundStatement, false, "")
		c.unbracedStatement(w, n)
	case cc.StatementExpr: // ExpressionStatement
		w.w("%s%s", sep, c.posComment(n))
		e := n.ExpressionStatement.ExpressionList
		if e == nil {
			break
		}

		// Inside a statement expression too: `({ a; 1; })` must not
		// become the Go statement `a;`.
		w.w("%s;", c.discardStr2(e, c.topExpr(w, e, nil, exprVoid)))
	case cc.StatementSelection: // SelectionStatement
		w.w("%s%s", sep, c.posComment(n))
		c.selectionStatement(w, n.SelectionStatement)
	case cc.StatementIteration: // IterationStatement
		w.w("%s%s", sep, c.posComment(n))
		c.iterationStatement(w, n.IterationStatement)
	case cc.StatementJump: // JumpStatement
		w.w("%s%s", sep, c.posComment(n))
		c.jumpStatement(w, n.JumpStatement)
	case cc.StatementAsm: // AsmStatement
		w.w("%s%s", sep, c.posComment(n))
		a := strings.Split(nodeSource(n.AsmStatement), "\n")
		w.w("\n// %s", strings.Join(a, "\n// "))
		p := c.pos(n)
		w.w("\n%s__assert_fail(%stls, %q, %q, %d, %q);", tag(external), tag(ccgo), "assembler statements not supported\x00", p.Filename+"\x00", p.Line, c.fn.Name()+"\x00")
		if !c.task.ignoreAsmErrors {
			c.err(errorf("%v: assembler statements not supported", c.pos(n)))
		}
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

func (c *ctx) mustConsume(n cc.ExpressionNode) (r bool) {
	// defer func() { trc("%v: %T %v %s: %v", n.Position(), n, n.Type().Kind(), cc.NodeSource(n), r) }()
	switch x := n.(type) {
	case *cc.AdditiveExpression:
		switch x.Case {
		case cc.AdditiveExpressionMul:
			return c.mustConsume(x.MultiplicativeExpression)
		default:
			return true
		}
	case *cc.AndExpression:
		switch x.Case {
		case cc.AndExpressionEq:
			return c.mustConsume(x.EqualityExpression)
		default:
			return true
		}
	case *cc.AssignmentExpression:
		switch x.Case {
		case cc.AssignmentExpressionCond:
			return c.mustConsume(x.ConditionalExpression)
		default:
			return false
		}
	case *cc.CastExpression:
		switch x.Case {
		case cc.CastExpressionUnary:
			return c.mustConsume(x.UnaryExpression)
		default:
			return c.mustConsume(x.CastExpression)
		}
	case *cc.ConditionalExpression:
		switch x.Case {
		case cc.ConditionalExpressionCond:
			return x.Type().Kind() != cc.Void
		default:
			return true
		}
	case *cc.EqualityExpression:
		switch x.Case {
		case cc.EqualityExpressionRel:
			return c.mustConsume(x.RelationalExpression)
		default:
			return true
		}
	case *cc.ExclusiveOrExpression:
		switch x.Case {
		case cc.ExclusiveOrExpressionAnd:
			return c.mustConsume(x.AndExpression)
		default:
			return true
		}
	case *cc.ExpressionList:
		for ; ; x = x.ExpressionList {
			if x.ExpressionList == nil {
				return c.mustConsume(x.AssignmentExpression)
			}
		}
	case *cc.InclusiveOrExpression:
		switch x.Case {
		case cc.InclusiveOrExpressionXor:
			return c.mustConsume(x.ExclusiveOrExpression)
		default:
			return true
		}
	case *cc.LogicalAndExpression:
		switch x.Case {
		case cc.LogicalAndExpressionOr:
			return c.mustConsume(x.InclusiveOrExpression)
		default:
			return true
		}
	case *cc.LogicalOrExpression:
		switch x.Case {
		case cc.LogicalOrExpressionLAnd:
			return c.mustConsume(x.LogicalAndExpression)
		default:
			return true
		}
	case *cc.MultiplicativeExpression:
		switch x.Case {
		case cc.MultiplicativeExpressionCast:
			return c.mustConsume(x.CastExpression)
		default:
			return true
		}
	case *cc.PostfixExpression:
		switch x.Case {
		case cc.PostfixExpressionCall, cc.PostfixExpressionDec, cc.PostfixExpressionInc:
			return false
		default:
			return true
		}
	case *cc.PrimaryExpression:
		switch x.Case {
		case cc.PrimaryExpressionExpr:
			return c.mustConsume(x.ExpressionList)
		case cc.PrimaryExpressionStmt:
			return n.Type().Kind() != cc.Void
		default:
			return true
		}
	case *cc.RelationalExpression:
		switch x.Case {
		case cc.RelationalExpressionShift:
			return c.mustConsume(x.ShiftExpression)
		default:
			return true
		}
	case *cc.ShiftExpression:
		switch x.Case {
		case cc.ShiftExpressionAdd:
			return c.mustConsume(x.AdditiveExpression)
		default:
			return true
		}
	case *cc.UnaryExpression:
		switch x.Case {
		case cc.UnaryExpressionDec, cc.UnaryExpressionInc:
			return false
		default:
			return true
		}
	case nil:
		return false
	default:
		//trc("%v: %T %v, %s: %v", n.Position(), n, n.Type().Kind(), cc.NodeSource(n), r) //TODO-DBG
		panic(todo("%T", x))
	}
}

func (c *ctx) labeledStatement(w writer, n *cc.LabeledStatement) {
	switch n.Case {
	case cc.LabeledStatementLabel: // IDENTIFIER ':' Statement
		w.w("goto %s%s%s; %[1]s%s%s:;", tag(preserve), n.Token.Src(), c.labelSuffix())
		c.statement(w, n.Statement)
	case cc.LabeledStatementCaseLabel: // "case" ConstantExpression ':' Statement
		switch {
		case len(c.switchCtx) != 0:
			w.w("%s:;", c.switchCtx[n])
		default:
			if n.CaseOrdinal() != 0 {
				w.w("fallthrough;")
			}
			w.w("case %s:;", c.topExpr(nil, n.ConstantExpression, cc.IntegerPromotion(n.Switch().ExpressionList.Type()), exprDefault))
		}
		c.unbracedStatement(w, n.Statement)
	case cc.LabeledStatementRange: // "case" ConstantExpression "..." ConstantExpression ':' Statement
		// A switch with a case range is always flat, see selectionStatement.
		label, ok := c.switchCtx[n]
		if !ok {
			c.err(errorf("%v: internal error: case range outside of a flat switch", n.Position()))
			return
		}

		w.w("%s:;", label)
		c.unbracedStatement(w, n.Statement)
	case cc.LabeledStatementDefault: // "default" ':' Statement
		switch {
		case len(c.switchCtx) != 0:
			w.w("%s:;", c.switchCtx[n])
		default:
			if n.CaseOrdinal() != 0 {
				w.w("fallthrough;")
			}
			w.w("default:")
		}
		c.unbracedStatement(w, n.Statement)
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

func (c *ctx) compoundStatement(w writer, n *cc.CompoundStatement, fnBlock bool, value string) {
	defer func() { c.compoundStmtValue = value }()

	_, flat := c.f.flatScopes[n.LexicalScope()]
	switch {
	case fnBlock:
		if c.pass != 2 {
			break
		}

		w.w("{\n")
		switch {
		case c.f.tlsAllocs+int64(c.f.maxVaListSize) != 0:
			c.f.tlsAllocs = roundup(c.f.tlsAllocs, 8)
			v := c.f.tlsAllocs
			if c.f.maxVaListSize != 0 {
				v += c.f.maxVaListSize + 8
			}
			v = roundup(v, 16)
			w.w("%sbp := %[1]stls.%sAlloc(%d);", tag(ccgo), tag(preserve), v)
			w.w("defer %stls.%sFree(%d);", tag(ccgo), tag(preserve), v)
			for _, v := range c.f.t.Parameters() {
				if d := v.Declarator; d != nil && c.f.declInfos.info(d).pinned() {
					w.w("*(*%s)(%s) = %s_%s;", c.typ(n, d.Type()), unsafePointer(bpOff(c.f.declInfos.info(d).bpOff)), tag(ccgo), d.Name())
				}
			}
			w.w("%s%s", sep(n.Token), c.posComment(n))
		case c.goPtr != nil && c.goPtr.lostCand[c.f.d]:
			// The conversion may have removed the last frame of a recursive
			// cycle here: a marker, resolved into a frame or nothing once
			// the unit is emitted, see goPtrFrames.
			w.w("%s", c.goPtrFrameMarker(c.f.d))
			w.w("%s%s", strings.TrimSpace(sep(n.Token)), c.posComment(n))
		default:
			w.w("%s%s", strings.TrimSpace(sep(n.Token)), c.posComment(n))
		}
		w.w("%s", c.f.declareLocals())
		if c.f.vlaSizes != nil {
			var a []string
			for d := range c.f.vlaSizes {
				if _, ok := c.isVLA(d.Type()); !ok {
					continue
				}

				a = append(a, c.f.locals[d])
			}
			sort.Strings(a)
			w.w("defer func() {")
			for _, v := range a {
				w.w("%srealloc(%stls, %s, 0);", tag(external), tag(ccgo), v)
			}
			w.w("}();")
		}
		if c.f.callsAlloca {
			switch c.task.target {
			case
				"linux/386",
				"linux/amd64",
				"linux/arm",
				"linux/arm64",
				"linux/loong64",
				"linux/ppc64le",
				"linux/riscv64",
				"linux/s390x":
				// New alloca mechanism

				w.w("%stls.AllocaEntry();", tag(ccgo))
				w.w("\ndefer %stls.AllocaExit();", tag(ccgo))
			default:
				w.w("defer %stls.FreeAlloca()();", tag(ccgo))
			}
		}
		if c.singleExit() {
			w.w("{")
		}
	default:
		if !flat {
			w.w(" {\n %s%s", sep(n.Token), c.posComment(n))
		}
	}
	var bi *cc.BlockItem
	for l := n.BlockItemList; l != nil; l = l.BlockItemList {
		bi = l.BlockItem
		if l.BlockItemList == nil && value != "" {
			switch bi.Case {
			case cc.BlockItemStmt:
				s := bi.Statement
				for s.Case == cc.StatementLabeled {
					s = s.LabeledStatement.Statement
				}
				switch s.Case {
				case cc.StatementExpr:
					switch e := s.ExpressionStatement.ExpressionList; x := e.(type) {
					case *cc.PrimaryExpression:
						switch x.Case {
						case cc.PrimaryExpressionStmt:
							c.blockItem(w, bi)
							w.w("%s = %s;", value, c.compoundStmtValue)
						default:
							b := c.topExpr(w, e, nil, exprDefault)
							w.w("%s = %s", value, b)
						}
					case cc.ExpressionNode:
						b := c.topExpr(w, e, nil, exprDefault)
						w.w("%s = %s", value, b)
					default:
						c.err(errorf("%v: TODO %v", s.Position(), s.Case))
					}
				default:
					// trc("%v: %s", bi.Position(), cc.NodeSource(bi))
					c.err(errorf("%v: TODO %v", s.Position(), s.Case))
				}
			default:
				c.err(errorf("TODO %v", bi.Case))
			}
			break
		}

		if last := c.bitFieldStores(w, l, value != ""); last != nil {
			l, bi = last, last.BlockItem
			continue
		}

		c.blockItem(w, bi)
	}
	switch {
	case fnBlock && c.f.exit != "":
		w.w("%s};", sep(n.Token2))
		if c.f.exitUsed {
			w.w("\n%s:", c.f.exit)
		}
		switch {
		case c.f.t.Result().Kind() != cc.Void:
			w.w("return %s%s;", tag(ccgo), retvalName)
		default:
			w.w("return;")
		}
		w.w("};")
	case fnBlock && c.f.t.Result().Kind() != cc.Void && !c.isReturn(bi):
		s := sep(n.Token2)
		if strings.Contains(s, "\n") {
			w.w("%s", s)
			s = ""
		}
		w.w("return %s%s;%s", tag(ccgo), retvalName, s)
		if !flat {
			w.w("};")
		}
	default:
		if !flat {
			w.w("%s", sep(n.Token2))
			w.w("};")
		}
	}
}

// maxOpenCodedDefers is the limit of the Go compiler, in
// cmd/compile/internal/ssagen/ssa.go, for open-coding the defers of a function:
// the number of its return statements times the number of its defer statements.
const maxOpenCodedDefers = 15

// singleExit decides, at the start of the body in pass 2, whether the returns of
// the function become jumps to a single return at its end, and if so names the
// label there.
//
// The Go compiler open-codes the deferred calls of a function at each of its
// returns, but not above maxOpenCodedDefers. There every call pays for
// runtime.deferprocStack and runtime.deferreturn, close to half the cost of a
// function like QuickJS's JS_GetPropertyInternal, which has 25 returns and the
// defer freeing its TLS frame. With a single return the defers are open-coded
// again. They still run when a panic, like the one a longjmp is, unwinds the
// frame, which freeing the TLS frame before each return would not do.
//
// The body is emitted as a block of its own, so the jump to the label after it
// never skips a variable declaration in the scope of the label. Returns in the
// deferred closures of the setjmp lowerings return from the closure and stay as
// they are. The defers are counted generously: another function using a single
// exit only changes its form.
func (c *ctx) singleExit() bool {
	f := c.f
	defers := f.setJmps
	if f.tlsAllocs+int64(f.maxVaListSize) != 0 || c.goPtr != nil && c.goPtr.lostCand[f.d] {
		defers++
	}
	if f.vlaSizes != nil {
		defers++
	}
	if f.callsAlloca {
		defers++
	}
	// The return at the end of the body counts too.
	if defers == 0 || (f.returns+1)*defers <= maxOpenCodedDefers {
		return false
	}

	f.exit = c.label()
	return true
}

func (c *ctx) isReturn(n *cc.BlockItem) bool {
	if n == nil || n.Case != cc.BlockItemStmt {
		return false
	}

	return n.Statement.Case == cc.StatementJump && n.Statement.JumpStatement.Case == cc.JumpStatementReturn
}

func (c *ctx) blockItem(w writer, n *cc.BlockItem) {
	switch n.Case {
	case cc.BlockItemDecl: // Declaration
		c.declaration(w, n.Declaration, false)
	case cc.BlockItemLabel: // LabelDeclaration
		c.err(errorf("%v: label declarations not supported", c.pos(n.LabelDeclaration)))
	case cc.BlockItemStmt: // Statement
		c.statement(w, n.Statement)
	case cc.BlockItemFuncDef: // DeclarationSpecifiers Declarator CompoundStatement
		if c.pass == 2 {
			c.err(errorf("%v: nested functions not supported", c.pos(n.Declarator)))
			// c.functionDefinition0(w, sep(n), n, n.Declarator, n.CompoundStatement, true) //TODO does not really work yet
		}
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

func (c *ctx) isEmptyStatment(n *cc.Statement) bool {
	return n == nil || n.Case == cc.StatementExpr && n.ExpressionStatement.ExpressionList == nil
}

func (c *ctx) selectionStatement(w writer, n *cc.SelectionStatement) {
	if _, ok := c.f.flatScopes[n.LexicalScope()]; ok {
		c.selectionStatementFlat(w, n)
		return
	}

	switch n.Statement.Case {
	case cc.StatementCompound:
		if _, ok := c.f.flatScopes[n.Statement.CompoundStatement.LexicalScope()]; ok {
			c.selectionStatementFlat(w, n)
			return
		}
	}

	if c.setJmpEq0(w, n) || c.setJmpNeq0(w, n) || c.notSetJmp(w, n) || c.setJmpEqM1(w, n) {
		return
	}

	switch n.Case {
	case cc.SelectionStatementIf: // "if" '(' ExpressionList ')' Statement
		w.w("if %s", c.expr(w, n.ExpressionList, nil, exprBool))
		c.bracedStatement(w, n.Statement)
	case cc.SelectionStatementIfElse: // "if" '(' ExpressionList ')' Statement "else" Statement
		switch {
		case c.isEmptyStatment(n.Statement):
			w.w("if !(%s) {", c.expr(w, n.ExpressionList, nil, exprBool))
			c.unbracedStatement(w, n.Statement2)
			w.w("};")
		default:
			w.w("if %s {", c.expr(w, n.ExpressionList, nil, exprBool))
			c.unbracedStatement(w, n.Statement)
			w.w("} else {")
			c.unbracedStatement(w, n.Statement2)
			w.w("};")
		}
	case cc.SelectionStatementSwitch: // "switch" '(' ExpressionList ')' Statement
		hasRange := false
		for _, v := range n.LabeledStatements() {
			switch v.Case {
			case cc.LabeledStatementLabel:
				c.selectionStatementFlat(w, n)
				return
			case cc.LabeledStatementRange:
				// A Go case cannot express a GNU case range, the flat
				// form compares explicitly. Going flat waits for the
				// loop to mark the iteration statements below.
				hasRange = true
			}

			if v.Statement == nil {
				continue
			}

			switch v.Statement.Case {
			case cc.StatementIteration:
				c.f.flatScopes[v.Statement.IterationStatement.LexicalScope()] = struct{}{}
				c.selectionStatementFlat(w, n)
				return
			}
		}
		if hasRange {
			c.selectionStatementFlat(w, n)
			return
		}

		ok := false
		switch s := n.Statement; s.Case {
		case cc.StatementCompound:
			if l := n.Statement.CompoundStatement.BlockItemList; l != nil {
				switch bi := l.BlockItem; bi.Case {
				case cc.BlockItemStmt:
					switch s := bi.Statement; s.Case {
					case cc.StatementLabeled:
						switch ls := s.LabeledStatement; ls.Case {
						case cc.LabeledStatementCaseLabel, cc.LabeledStatementDefault:
							// ok
							ok = true
						}
					}
				}
			}

		}
		if !ok {
			c.selectionStatementFlat(w, n)
			return
		}

		defer c.setSwitchCtx(nil)()
		defer c.setBreakCtx("")()

		w.w("switch %s", c.nonTopExpr(w, n.ExpressionList, cc.IntegerPromotion(n.ExpressionList.Type()), exprDefault))
		c.bracedStatement(w, n.Statement)
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

// The names the setjmp lowerings declare. Like the TLS parameter and the
// result of the function, they carry the ccgo tag, so the linker renames them
// where the C code uses the same name. Kept verbatim instead, x and caught were
// taken for a C variable of that name, or hid it.
var (
	setJmpCaught = tag(ccgo) + "caught" // the result of the try closure, see setJmpTryCatch
	setJmpX      = tag(ccgo) + "x"      // the recovered value, see setJmpRecover
)

// setJmpRecover emits the head of the type switch on the recovered value used by
// the setjmp lowerings. The value is bound to a name because the default clause
// must be able to re-raise it, see setJmpRecoverDefault.
//
// The binding cannot be written as the type switch guard, "switch x :=
// recover().(type)". The object file keeps identifiers tagged, so "type" is at
// this point still the ordinary identifier pptype and only the tag substitution
// done when linking turns it into the keyword. That leaves the guard form an
// assignment where an expression is required, which does not parse, while the
// two statement form below is valid Go both before and after the substitution.
func (c *ctx) setJmpRecover(w writer) {
	pp := tag(preserve)
	w.w("\n%s := %srecover();", setJmpX, pp)
	w.w("\nswitch %s.(%stype) {", setJmpX, pp)
}

// setJmpRecoverForeign emits, at the head of the LongjmpRetval clause, the guard
// that lets a longjmp aimed past this region carry on unwinding. C allows jumping
// to a setjmp of any live frame, so the panic passes through every region between
// the longjmp and its target, and a region recovering one not meant for it would
// resume at the wrong setjmp. LongjmpRetval names the buffer that was targeted, so
// the test is against the one this region armed.
//
// pop names the buffer to disarm on the way out, empty when some other handler
// owns that, exactly as in setJmpRecoverDefault. Longjmp disarms its target
// itself, so the region that does recognise the value must not disarm again.
func (c *ctx) setJmpRecoverForeign(w writer, buf, pop string) {
	pp := tag(preserve)
	w.w("\nif %s.(%s%sLongjmpRetval).%sJumpBuffer != %s {", setJmpX, c.task.tlsQualifier, pp, pp, buf)
	if pop != "" {
		w.w("\n%stls.%sPopJumpBuffer(%s)", tag(ccgo), pp, pop)
	}
	w.w("\n%spanic(%s)", pp, setJmpX)
	// Terminated, the catch emitted next carries the separator of its C source and
	// that is empty for a one line "if (setjmp(jb)) return x;".
	w.w("\n};")
}

// setJmpRecoverDefault emits the default clause of that type switch, reached both
// when the guarded region completed normally, when the goroutine is unwinding via
// runtime.Goexit (recover reports nil in both cases) and when a panic other than
// a longjmp arrived here.
//
// recover stops the panicking sequence for every panic value, the type switch
// only selects a branch, so without re-raising a non-longjmp value here any Go
// panic from the guarded region would be swallowed and the enclosing function
// would return its zero values. In libc only TLS.Longjmp panics as a control
// transfer, and it pops the jump buffer before doing so, which is why the
// LongjmpRetval case does not pop; every other libc panic is a diagnostic that
// must stay visible.
//
// v names the jump buffer to pop before re-raising, because the frame owning it
// is leaving either way and the top of stack invariant PopJumpBuffer asserts must
// hold for the setjmp regions the panic unwinds into. An empty v pops nothing,
// which is what the try closure in setJmpTryCatch wants: there the buffer outlives
// the closure and the function level defer owns the pop.
func (c *ctx) setJmpRecoverDefault(w writer, v string) {
	pp := tag(preserve)
	w.w("\n%sdefault:", pp)
	if v != "" {
		w.w("\n%stls.%sPopJumpBuffer(%s)", tag(ccgo), pp, v)
	}
	w.w("\nif %s != %snil {", setJmpX, pp)
	w.w("\n%spanic(%s)", pp, setJmpX)
	w.w("\n}")
}

// setJmpTryCatch renders the guarded region of the setjmp==0 and !setjmp shapes.
// try runs with the jump buffer v, already pushed by the caller, armed; catch runs
// when a longjmp lands in it. Either may be nil.
//
// try runs in a closure that only reports whether a longjmp was caught, so that
// catch runs at the level of the if rather than inside a recovering defer: its
// effects, notably the function's result, then reach the code following the if and
// that code still runs, as in C. A try a closure cannot host, one containing a
// return/goto/break/continue, and an empty try, which has nothing to guard, leave
// the recovering defer as the only handler; that defer cannot resume the code
// following the if.
//
// armTail decides how long the buffer stays armed. C arms it until the enclosing
// function returns, so a longjmp from the code following the if still lands at the
// if, and honouring that takes the function level defer below: it owns the pop and
// hosts a second copy of catch for a longjmp arriving once the closure can no
// longer see it. Several buffers being armed at once is what setJmpRecoverForeign
// is for.
//
// The tail is not armed for a region inside a loop, for cost rather than
// correctness: the push and the function level defer both happen per iteration
// there, where dropping the buffer when try ends keeps them at one. Nor where catch
// defines a label, since it is emitted twice.
func (c *ctx) setJmpTryCatch(w writer, v string, try, catch *cc.Statement) {
	pp := tag(preserve)
	closure := !c.isEmptyStatment(try) && !c.stmtHasJump(try)
	armTail := closure && !c.f.setJmpInLoop && !c.stmtHasLabel(catch)
	if !closure || armTail {
		func() {
			c.f.inDefer++

			defer func() { c.f.inDefer-- }()

			w.w("\ndefer func() {")
			c.setJmpRecover(w)
			w.w("\ncase %s%sLongjmpRetval:", c.task.tlsQualifier, pp)
			c.setJmpRecoverForeign(w, v, v)
			if catch != nil {
				w.w("\n{")
				c.statement(w, catch)
				w.w("\n};")
			}
			c.setJmpRecoverDefault(w, v)
			w.w("\n}")
			w.w("\n}();")
		}()
	}
	if !closure {
		if try != nil {
			w.w("\n{")
			c.statement(w, try)
			w.w("\n};")
		}
		return
	}

	pop := v
	if armTail {
		pop = "" // The function level defer owns it.
	}
	w.w("\nif (func() (%s %sbool) {", setJmpCaught, pp)
	w.w("\ndefer func() {")
	c.setJmpRecover(w)
	w.w("\ncase %s%sLongjmpRetval:", c.task.tlsQualifier, pp)
	c.setJmpRecoverForeign(w, v, pop)
	w.w("\n%s = %strue", setJmpCaught, pp)
	c.setJmpRecoverDefault(w, pop)
	w.w("\n}")
	w.w("\n}();")
	c.statement(w, try)
	w.w("\nreturn %sfalse", pp)
	w.w("\n}()) {")
	if armTail {
		// Longjmp popped the buffer on its way here and C keeps it armed.
		w.w("\n%stls.%sPushJumpBuffer(%s);", tag(ccgo), pp, v)
	}
	if catch != nil {
		c.statement(w, catch)
	}
	w.w("\n};")
}

// C: if (setjmp(jb) != 0) stmt1; else stmt2;
//
//	if (setjmp(jb)) stmt1; else stmt2;
//
// Go:
//
//	tls.PushJumpBuffer(jb)
//
//	defer func() {
//		x := recover()
//		switch x.(type) {
//		case libc.LongjmpRetval:
//			stmt1
//		default:
//			tls.PopJumpBuffer(jb)
//			if x != nil {
//				panic(x)
//			}
//		}
//	}()
//
//	stmt2
func (c *ctx) setJmpNeq0(w writer, n *cc.SelectionStatement) (r bool) {
	switch n.Case {
	case
		cc.SelectionStatementIf,     // "if" '(' ExpressionList ')' Statement
		cc.SelectionStatementIfElse: // "if" '(' ExpressionList ')' Statement "else" Statement

		// ok
	default:
		return false
	}

	var arg cc.ExpressionNode
	lhs, rhs := c.cmpExprNeq(n.ExpressionList)
	if lhs != nil && c.isNonZero(rhs.Value()) {
		return false
	}

	if lhs == nil {
		if arg = c.isSetJmp(n.ExpressionList); arg == nil {
			return false
		}
	}

	if arg == nil {
		arg = c.isSetJmp(lhs)
	}
	if arg == nil {
		return false
	}

	v := c.f.newLiveAutovarType(n, c.pvoid)
	jb := c.expr(w, arg, nil, exprDefault)
	w.w("\n%s = %s;", v, jb)
	w.w("\n%stls.%sPushJumpBuffer(%s)", tag(ccgo), tag(preserve), v)

	func() {
		c.f.inDefer++

		defer func() { c.f.inDefer-- }()

		w.w("\ndefer func() {")
		c.setJmpRecover(w)
		w.w("\ncase %s%sLongjmpRetval:", c.task.tlsQualifier, tag(preserve))
		c.setJmpRecoverForeign(w, v, v)
		c.statement(w, n.Statement)
		c.setJmpRecoverDefault(w, v)
		w.w("\n}")
		w.w("\n}();")
	}()

	if n.Statement2 != nil {
		w.w("\n{")
		c.statement(w, n.Statement2)
		w.w("\n};")
	}
	return true
}

// C: if (setjmp(jb) == -1) stmt1; else stmt2; // any non zero RHS will do
//
//	if (setjmp(jb)) stmt1; else stmt2;
//
// Go:
//
//	tls.PushJumpBuffer(jb)
//
//	defer func() {
//		x := recover()
//		switch x.(type) {
//		case libc.LongjmpRetval:
//			stmt1
//		default:
//			tls.PopJumpBuffer(jb)
//			if x != nil {
//				panic(x)
//			}
//		}
//	}()
//
//	stmt2
func (c *ctx) setJmpEqM1(w writer, n *cc.SelectionStatement) (r bool) {
	switch n.Case {
	case
		cc.SelectionStatementIf,     // "if" '(' ExpressionList ')' Statement
		cc.SelectionStatementIfElse: // "if" '(' ExpressionList ')' Statement "else" Statement

		// ok
	default:
		return false
	}

	var arg cc.ExpressionNode
	lhs, rhs := c.cmpExprEq(n.ExpressionList)
	if lhs != nil && c.isZero(rhs.Value()) {
		return false
	}

	if lhs == nil {
		if arg = c.isSetJmp(n.ExpressionList); arg == nil {
			return false
		}
	}

	if arg == nil {
		arg = c.isSetJmp(lhs)
	}
	if arg == nil {
		return false
	}

	v := c.f.newLiveAutovarType(n, c.pvoid)
	jb := c.expr(w, arg, nil, exprDefault)
	w.w("\n%s = %s;", v, jb)
	w.w("\n%stls.%sPushJumpBuffer(%s)", tag(ccgo), tag(preserve), v)

	func() {
		c.f.inDefer++

		defer func() { c.f.inDefer-- }()

		w.w("\ndefer func() {")
		c.setJmpRecover(w)
		w.w("\ncase %s%sLongjmpRetval:", c.task.tlsQualifier, tag(preserve))
		c.setJmpRecoverForeign(w, v, v)
		c.statement(w, n.Statement)
		c.setJmpRecoverDefault(w, v)
		w.w("\n}")
		w.w("\n}();")
	}()

	if n.Statement2 != nil {
		w.w("\n{")
		c.statement(w, n.Statement2)
		w.w("\n};")
	}
	return true
}

// C: if (!setjmp(jb)) stmt1; else stmt2; // same as: if (setjmp(jb) == 0) stmt1; else stmt2;
//
// Go, see setJmpTryCatch for why both handlers are needed:
//
//	tls.PushJumpBuffer(jb)
//
//	defer func() {
//		x := recover()
//		switch x.(type) {
//		case libc.LongjmpRetval:
//			stmt2
//		default:
//			tls.PopJumpBuffer(jb)
//			if x != nil {
//				panic(x)
//			}
//		}
//	}()
//
//	if (func() (caught bool) {
//		defer func() {
//			x := recover()
//			switch x.(type) {
//			case libc.LongjmpRetval:
//				caught = true
//			default:
//				if x != nil {
//					panic(x)
//				}
//			}
//		}()
//		stmt1
//		return false
//	}()) {
//		tls.PushJumpBuffer(jb)
//		stmt2
//	}
func (c *ctx) notSetJmp(w writer, n *cc.SelectionStatement) (r bool) {
	switch n.Case {
	case
		cc.SelectionStatementIf,     // "if" '(' ExpressionList ')' Statement
		cc.SelectionStatementIfElse: // "if" '(' ExpressionList ')' Statement "else" Statement

		// ok
	default:
		return false
	}

	e := c.isNot(n.ExpressionList)
	if e == nil {
		return false
	}

	arg := c.isSetJmp(e)
	if arg == nil {
		return false
	}

	v := c.f.newLiveAutovarType(n, c.pvoid)
	jb := c.expr(w, arg, nil, exprDefault)
	w.w("\n%s = %s;", v, jb)
	w.w("\n%stls.%sPushJumpBuffer(%s)", tag(ccgo), tag(preserve), v)
	c.setJmpTryCatch(w, v, n.Statement, n.Statement2)
	return true
}

// C: if (setjmp(jb) == 0) stmt1; else stmt2;
//
// Go, see setJmpTryCatch for why both handlers are needed:
//
//	tls.PushJumpBuffer(jb)
//
//	defer func() {
//		x := recover()
//		switch x.(type) {
//		case libc.LongjmpRetval:
//			stmt2
//		default:
//			tls.PopJumpBuffer(jb)
//			if x != nil {
//				panic(x)
//			}
//		}
//	}()
//
//	if (func() (caught bool) {
//		defer func() {
//			x := recover()
//			switch x.(type) {
//			case libc.LongjmpRetval:
//				caught = true
//			default:
//				if x != nil {
//					panic(x)
//				}
//			}
//		}()
//		stmt1
//		return false
//	}()) {
//		tls.PushJumpBuffer(jb)
//		stmt2
//	}
func (c *ctx) setJmpEq0(w writer, n *cc.SelectionStatement) (r bool) {
	switch n.Case {
	case
		cc.SelectionStatementIf,     // "if" '(' ExpressionList ')' Statement
		cc.SelectionStatementIfElse: // "if" '(' ExpressionList ')' Statement "else" Statement

		// ok
	default:
		return false
	}

	lhs, rhs := c.cmpExprEq(n.ExpressionList)
	if lhs == nil || !c.isZero(rhs.Value()) {
		return false
	}

	arg := c.isSetJmp(lhs)
	if arg == nil {
		return false
	}

	v := c.f.newLiveAutovarType(n, c.pvoid)
	jb := c.expr(w, arg, nil, exprDefault)
	w.w("\n%s = %s;", v, jb)
	w.w("\n%stls.%sPushJumpBuffer(%s)", tag(ccgo), tag(preserve), v)
	c.setJmpTryCatch(w, v, n.Statement, n.Statement2)
	return true
}

func (c *ctx) isNot(n cc.ExpressionNode) (arg cc.ExpressionNode) {
	for {
		switch x := n.(type) {
		case *cc.UnaryExpression:
			switch x.Case {
			case cc.UnaryExpressionNot:
				return x.CastExpression
			default:
				return nil
			}
		default:
			return nil
			// panic(todo("%v: %T %s", n.Position(), x, cc.NodeSource(n)))
		}
	}
}

// stmtHasJump reports whether the statement tree contains a return, goto, break,
// or continue. The setjmp==0 emulation hosts the try body in a closure so the
// catch can run at function level (see notSetJmp); a closure cannot host those
// control transfers, so their presence selects the original defer-hosted form.
func (c *ctx) stmtHasJump(n cc.Node) (yes bool) {
	walkC(n, func(n cc.Node, mode int) {
		if x, ok := n.(*cc.JumpStatement); ok {
			switch x.Case {
			case
				cc.JumpStatementReturn,
				cc.JumpStatementGoto,
				cc.JumpStatementGotoExpr,
				cc.JumpStatementBreak,
				cc.JumpStatementContinue:

				yes = true
			}
		}
	})
	return yes
}

// stmtHasLabel reports whether the statement tree defines a label. setJmpTryCatch
// emits the catch twice, at the level of the if and in the function level defer,
// and a label definition cannot be emitted twice. Any label counts, including the
// case and default of a switch, which selectionStatementFlat turns into labels.
func (c *ctx) stmtHasLabel(n cc.Node) (yes bool) {
	if n == nil {
		return false
	}

	walkC(n, func(n cc.Node, mode int) {
		if _, ok := n.(*cc.LabeledStatement); ok {
			yes = true
		}
	})
	return yes
}

func (c *ctx) isSetJmp(n cc.ExpressionNode) (arg cc.ExpressionNode) {
	for {
		switch x := n.(type) {
		case *cc.PostfixExpression:
			fn, args := c.isCall(x)
			if fn == nil || len(args) != 1 {
				return nil
			}

			if c.isIdentifier(fn) != "setjmp" {
				return nil
			}

			return args[0]
		case *cc.CastExpression: // Handle implicit casts
			switch x.Case {
			case cc.CastExpressionCast:
				n = x.CastExpression
			case cc.CastExpressionUnary:
				n = x.UnaryExpression // Drill down to Unary
			default:
				return nil
			}
		case *cc.UnaryExpression: // Handle potential pointer/address ops
			switch x.Case {
			case cc.UnaryExpressionPostfix:
				n = x.PostfixExpression
			default:
				// Operators like &, *, !, sizeof, etc., cannot be
				// part of a standard setjmp(jb) call.
				return nil
			}
		case *cc.PrimaryExpression:
			switch x.Case {
			case cc.PrimaryExpressionExpr:
				n = x.ExpressionList
			default:
				return nil
			}
		default:
			return nil
		}
	}
}

func (c *ctx) isIdentifier(n cc.ExpressionNode) string {
	for {
		switch x := n.(type) {
		case *cc.PrimaryExpression:
			switch x.Case {
			case cc.PrimaryExpressionIdent:
				return x.Token.SrcStr()
			default:
				return ""
				// panic(todo("%v: %v %s", n.Position(), x.Case, cc.NodeSource(n)))
			}
		default:
			return ""
			// panic(todo("%v: %T %s", n.Position(), x, cc.NodeSource(n)))
		}
	}
}

func (c *ctx) isCall2(n cc.ExpressionNode) bool {
	f, _ := c.isCall(n)
	return f != nil
}

func (c *ctx) isCall(n cc.ExpressionNode) (fn cc.ExpressionNode, args []cc.ExpressionNode) {
	for {
		switch x := n.(type) {
		case *cc.PostfixExpression:
			switch x.Case {
			case cc.PostfixExpressionCall:
				for l := x.ArgumentExpressionList; l != nil; l = l.ArgumentExpressionList {
					args = append(args, l.AssignmentExpression)
				}
				return x.PostfixExpression, args
			default:
				return nil, nil
			}
		case *cc.PrimaryExpression:
			switch x.Case {
			case cc.PrimaryExpressionExpr:
				n = x.ExpressionList
			default:
				return nil, nil
			}
		default:
			return nil, nil
			// panic(todo("%v: %T %s", n.Position(), x, cc.NodeSource(n)))
		}
	}
}

// If n is 'a != b' return (a, b) else return (nil, nil)
func (c *ctx) cmpExprNeq(n cc.ExpressionNode) (a, b cc.ExpressionNode) {
	for {
		switch x := n.(type) {
		case *cc.EqualityExpression:
			if x.Case == cc.EqualityExpressionNeq {
				return x.EqualityExpression, x.RelationalExpression
			}

			return nil, nil
		default:
			return nil, nil
			// panic(todo("%v: %T %s", n.Position(), x, cc.NodeSource(n)))
		}
	}
}

// If n is 'a == b' return (a, b) else return (nil, nil)
func (c *ctx) cmpExprEq(n cc.ExpressionNode) (a, b cc.ExpressionNode) {
	for {
		switch x := n.(type) {
		case *cc.EqualityExpression:
			if x.Case == cc.EqualityExpressionEq {
				return x.EqualityExpression, x.RelationalExpression
			}

			return nil, nil
		default:
			return nil, nil
			// panic(todo("%v: %T %s", n.Position(), x, cc.NodeSource(n)))
		}
	}
}

func (c *ctx) selectionStatementFlat(w writer, n *cc.SelectionStatement) {
	switch n.Case {
	case cc.SelectionStatementIf: // "if" '(' ExpressionList ')' Statement
		//	if !expr goto a
		//	stmt
		// a:
		a := c.label()
		w.w("if !(%s) { goto %s };", c.expr(w, n.ExpressionList, nil, exprBool), a)
		c.unbracedStatement(w, n.Statement)
		w.w("%s:;", a)
	case cc.SelectionStatementIfElse: // "if" '(' ExpressionList ')' Statement "else" Statement
		//	if !expr goto a
		//	stmt
		//	goto b
		// a:	stmt2
		// b:
		a := c.label()
		b := c.label()
		w.w("if !(%s) { goto %s };", c.expr(w, n.ExpressionList, nil, exprBool), a)
		c.unbracedStatement(w, n.Statement)
		w.w("goto %s; %s:;", b, a)
		c.unbracedStatement(w, n.Statement2)
		w.w("%s:;", b)
	case cc.SelectionStatementSwitch: // "switch" '(' ExpressionList ')' Statement
		//	switch expr {
		//	case 1:
		//		goto label1
		//	case 2:
		//		goto label2
		//	...
		//	default:
		//		goto labelN
		//	}
		//	goto brk
		//	label1:
		//		statements in case 1
		//	label2:
		//		statements in case 2
		//	...
		//	labelN:
		//		statements in default
		//	brk:
		//
		// A GNU case range needs the value twice, so with one the switch
		// compares a copy of it:
		//
		//	switch v := expr; {
		//	case v == 1:
		//		goto label1
		//	case v >= 2 && v <= 5:
		//		goto label2
		//	...
		t := cc.IntegerPromotion(n.ExpressionList.Type())
		var v0 string
		for _, v := range n.LabeledStatements() {
			if v.Case == cc.LabeledStatementRange {
				v0 = c.f.newAutovarName()
				break
			}
		}
		switch {
		case v0 != "":
			w.w("switch %s := %s; {", v0, c.nonTopExpr(w, n.ExpressionList, t, exprDefault))
		default:
			w.w("switch %s {", c.nonTopExpr(w, n.ExpressionList, t, exprDefault))
		}
		labels := map[*cc.LabeledStatement]string{}
		for _, v := range n.LabeledStatements() {
			switch v.Case {
			case cc.LabeledStatementLabel: // IDENTIFIER ':' Statement
				// nop
			case cc.LabeledStatementCaseLabel: // "case" ConstantExpression ':' Statement
				label := c.label()
				labels[v] = label
				switch {
				case v0 != "":
					w.w("case %s == %s: goto %s;", v0, c.topExpr(nil, v.ConstantExpression, t, exprDefault), label)
				default:
					w.w("case %s: goto %s;", c.topExpr(nil, v.ConstantExpression, t, exprDefault), label)
				}
			case cc.LabeledStatementRange: // "case" ConstantExpression "..." ConstantExpression ':' Statement
				label := c.label()
				labels[v] = label
				w.w("case %[1]s >= %[2]s && %[1]s <= %[3]s: goto %[4]s;", v0, c.topExpr(nil, v.ConstantExpression, t, exprDefault), c.topExpr(nil, v.ConstantExpression2, t, exprDefault), label)
			case cc.LabeledStatementDefault: // "default" ':' Statement
				label := c.label()
				labels[v] = label
				w.w("default: goto %s;", label)
			default:
				c.err(errorf("internal error %T %v", n, n.Case))
			}
		}
		brk := c.label()
		w.w("\n}; goto %s;", brk)

		defer c.setSwitchCtx(labels)()
		defer c.setBreakCtx(brk)()

		c.unbracedStatement(w, n.Statement)
		w.w("%s:;", brk)
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

func (c *ctx) bracedStatement(w writer, n *cc.Statement) {
	w.w("{")
	c.unbracedStatement(w, n)
	w.w("};")
}

func (c *ctx) unbracedStatement(w writer, n *cc.Statement) {
	switch n.Case {
	case cc.StatementCompound:
		w.w("%s", sep(n))
		for l := n.CompoundStatement.BlockItemList; l != nil; l = l.BlockItemList {
			if last := c.bitFieldStores(w, l, false); last != nil {
				l = last
				continue
			}

			c.blockItem(w, l.BlockItem)
		}
		w.w("%s", sep(n.CompoundStatement.Token2))
	default:
		c.statement(w, n)
	}
}

func (c *ctx) iterationStatement(w writer, n *cc.IterationStatement) {
	defer c.setBreakCtx("")()
	defer c.setContinueCtx("")()

	if _, ok := c.f.flatScopes[n.LexicalScope()]; ok {
		c.iterationStatementFlat(w, n)
		return
	}

	switch n.Statement.Case {
	case cc.StatementCompound:
		if _, ok := c.f.flatScopes[n.Statement.CompoundStatement.LexicalScope()]; ok {
			c.iterationStatementFlat(w, n)
			return
		}
	}

	var cont string
	switch n.Case {
	case cc.IterationStatementWhile: // "while" '(' ExpressionList ')' Statement
		var a buf
		switch b := c.expr(&a, n.ExpressionList, nil, exprBool); {
		case a.len() != 0:
			w.w("for {")
			w.w("%s", a.bytes())
			w.w("\nif !(%s) { break };", b)
			c.unbracedStatement(w, n.Statement)
			w.w("\n};")
		default:
			w.w("for %s", b)
			c.bracedStatement(w, n.Statement)
		}
	case cc.IterationStatementDo: // "do" Statement "while" '(' ExpressionList ')' ';'
		if c.isSafeZero(n.ExpressionList) {
			switch {
			case c.hasBreakOrContinue(n.Statement):
				brk := c.label()
				cont := c.label()
				defer c.setBreakCtx(brk)()
				defer c.setContinueCtx(cont)()
				c.unbracedStatement(w, n.Statement)
				w.w("\ngoto %s; %[1]s:; ", cont)
				w.w("\ngoto %s; %[1]s:/**/;//\n", brk)
			default:
				c.unbracedStatement(w, n.Statement)
			}
			break
		}

		var a buf
		switch b := c.expr(&a, n.ExpressionList, nil, exprBool); {
		case a.len() != 0:
			cont = c.label()
			defer c.setContinueCtx(cont)()
			w.w("for {")
			c.unbracedStatement(w, n.Statement)
			w.w("\ngoto %s; %[1]s:; ", cont)
			w.w("%s;if !(%s) { break };", &a, b)
			w.w("};")
		default:
			w.w("for %scond := true; %[1]scond; %[1]scond = %s", tag(ccgo), b)
			c.bracedStatement(w, n.Statement)
		}
	case cc.IterationStatementFor: // "for" '(' ExpressionList ';' ExpressionList ';' ExpressionList ')' Statement
		cont = c.label()
		defer c.setContinueCtx(cont)()
		if n.ExpressionList != nil {
			w.w("%s;", c.expr(w, n.ExpressionList, nil, exprVoid))
		}
		w.w("for {")
		if n.ExpressionList2 != nil {
			w.w("if !%s { break };", c.expr(w, n.ExpressionList2, nil, exprBool))
		}
		c.unbracedStatement(w, n.Statement)
		w.w("\ngoto %s; %[1]s:;", cont)
		if n.ExpressionList3 != nil {
			w.w("%s;", c.expr(w, n.ExpressionList3, nil, exprVoid))
		}
		w.w("};")
	case cc.IterationStatementForDecl: // "for" '(' Declaration ExpressionList ';' ExpressionList ')' Statement
		cont = c.label()
		defer c.setContinueCtx(cont)()
		c.declaration(w, n.Declaration, false)
		w.w("for {")
		if n.ExpressionList != nil {
			w.w("if !%s { break };", c.expr(w, n.ExpressionList, nil, exprBool))
		}
		c.unbracedStatement(w, n.Statement)
		w.w("\ngoto %s; %[1]s:;", cont)
		if n.ExpressionList2 != nil {
			w.w("%s;", c.expr(w, n.ExpressionList2, nil, exprVoid))
		}
		w.w("};")
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

func (c *ctx) hasBreakOrContinue(n cc.Node) (r bool) {
	if n == nil {
		return false
	}

	switch x := n.(type) {
	case *cc.Statement:
		switch x.Case {
		case cc.StatementLabeled: // LabeledStatement
			return c.hasBreakOrContinue(x.LabeledStatement)
		case cc.StatementCompound: // CompoundStatement
			return c.hasBreakOrContinue(x.CompoundStatement)
		case cc.StatementExpr: // ExpressionStatement
			return c.hasBreakOrContinue(x.ExpressionStatement)
		case cc.StatementSelection: // SelectionStatement
			return c.hasBreakOrContinue(x.SelectionStatement)
		case cc.StatementIteration: // IterationStatement
			return c.hasBreakOrContinue(x.IterationStatement)
		case cc.StatementJump: // JumpStatement
			return c.hasBreakOrContinue(x.JumpStatement)
		case cc.StatementAsm: // AsmStatement
			return c.hasBreakOrContinue(x.AsmStatement)
		default:
			c.err(errorf("internal error %T %v", x, x.Case))
			return false
		}
	case *cc.LabeledStatement:
		return x.Statement != nil && c.hasBreakOrContinue(x.Statement)
	case *cc.CompoundStatement:
		for l := x.BlockItemList; l != nil; l = l.BlockItemList {
			if c.hasBreakOrContinue(l.BlockItem) {
				return true
			}
		}
		return false
	case *cc.ExpressionStatement:
		return false
	case *cc.SelectionStatement:
		return x.Statement != nil && c.hasBreakOrContinue(x.Statement) ||
			x.Statement2 != nil && c.hasBreakOrContinue(x.Statement2)
	case *cc.IterationStatement:
		return false
	case *cc.JumpStatement:
		switch x.Case {
		case cc.JumpStatementContinue, cc.JumpStatementBreak:
			return true
		}
	case *cc.AsmStatement:
		return false
	case *cc.BlockItem:
		switch x.Case {
		case cc.BlockItemDecl: // Declaration
			return false
		case cc.BlockItemLabel: // LabelDeclaration
			return false
		case cc.BlockItemStmt: // Statement
			return c.hasBreakOrContinue(x.Statement)
		case cc.BlockItemFuncDef: // DeclarationSpecifiers Declarator CompoundStatement
			return false
		default:
			c.err(errorf("internal error %T %v", x, x.Case))
		}
	}
	return false
}

func (c *ctx) iterationStatementFlat(w writer, n *cc.IterationStatement) {
	brk := c.label()
	cont := c.label()

	defer c.setBreakCtx(brk)()
	defer c.setContinueCtx(cont)()

	switch n.Case {
	case cc.IterationStatementWhile: // "while" '(' ExpressionList ')' Statement
		// cont:
		//	if !expr goto brk
		//	stmt
		//	goto cont
		// brk:
		w.w("%s:;", cont)
		w.w("if !(%s) { goto %s };", c.expr(w, n.ExpressionList, nil, exprBool), brk)
		c.unbracedStatement(w, n.Statement)
		w.w("goto %s; %s:;", cont, brk)
	case cc.IterationStatementDo: // "do" Statement "while" '(' ExpressionList ')' ';'
		// a:
		//	stmt
		// cont:
		//	if expr goto a
		// brk:
		a := c.label()
		w.w("%s:;", a)
		c.unbracedStatement(w, n.Statement)
		w.w("\ngoto %s; %[1]s:;", cont)
		w.w("if (%s) { goto %s }; goto %s; %[3]s:;", c.expr(w, n.ExpressionList, nil, exprBool), a, brk)
	case cc.IterationStatementFor: // "for" '(' ExpressionList ';' ExpressionList ';' ExpressionList ')' Statement
		//	expr1
		// a:	if !expr2 goto brk
		//	stmt
		// cont:
		//	expr3
		//	goto a
		// brk:
		a := c.label()
		b := c.expr(w, n.ExpressionList, nil, exprVoid)
		if b.len() != 0 {
			w.w("%s;", b)
		}
		w.w("%s:; ", a)
		if n.ExpressionList2 != nil {
			w.w("if !(%s) { goto %s };", c.expr(w, n.ExpressionList2, nil, exprBool), brk)
		}
		c.unbracedStatement(w, n.Statement)
		w.w("goto %s; %[1]s:; ", cont)
		w.w("%s;", c.expr(w, n.ExpressionList3, nil, exprVoid))
		w.w("goto %s; goto %s; %[2]s:;", a, brk)
	case cc.IterationStatementForDecl: // "for" '(' Declaration ExpressionList ';' ExpressionList ')' Statement
		//	decl
		// a:	if !expr goto brk
		//	stmt
		// cont:
		//	expr2
		//	goto a
		// brk:
		a := c.label()
		c.declaration(w, n.Declaration, false)
		w.w("%s:;", a)
		w.w("if !(%s) { goto %s };", c.expr(w, n.ExpressionList, nil, exprBool), brk)
		c.unbracedStatement(w, n.Statement)
		w.w("goto %s; %[1]s:; ", cont)
		w.w("%s;", c.expr(w, n.ExpressionList2, nil, exprVoid))
		w.w("goto %s; %s:;", a, brk)
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}

func (c *ctx) label() string { return fmt.Sprintf("%s_%d", tag(ccgo), c.id()) }

func (c *ctx) jumpStatement(w writer, n *cc.JumpStatement) {
	switch n.Case {
	case cc.JumpStatementGoto: // "goto" IDENTIFIER ';'
		w.w("goto %s%s%s;", tag(preserve), n.Token2.Src(), c.labelSuffix())
	case cc.JumpStatementGotoExpr: // "goto" '*' ExpressionList ';'
		c.err(errorf("TODO %v", n.Case))
	case cc.JumpStatementContinue: // "continue" ';'
		if c.continueCtx != "" {
			w.w("goto %s;", c.continueCtx)
			break
		}

		w.w("continue;")
	case cc.JumpStatementBreak: // "break" ';'
		if c.breakCtx != "" {
			w.w("goto %s;", c.breakCtx)
			break
		}

		w.w("break;")
	case cc.JumpStatementReturn: // "return" ExpressionList ';'
		if c.f.autovarNesting == 0 {
			defer c.f.rewindAutovars()
		}
		if nfo := c.f.inlineInfo; nfo != nil {
			switch ft := nfo.fd.Declarator.Type().(*cc.FunctionType); {
			case n.ExpressionList != nil:
				switch {
				case nfo.mode == exprVoid:
					if nfo.exit == "" {
						nfo.exit = c.label()
					}
					w.w("%s_ = %s;", tag(preserve), c.topExpr(w, n.ExpressionList, nil, exprDefault))
				default:
					if nfo.exit == "" {
						nfo.result = c.f.newAutovarType(nfo.fd, ft.Result())
						nfo.exit = c.label()
					}
					w.w("%s = %s;", nfo.result, c.topExpr(w, n.ExpressionList, ft.Result(), exprDefault))
				}
			}
			if nfo.exit == "" {
				nfo.exit = c.label()
			}
			w.w("goto %s;", nfo.exit)
			return
		}

		// ret is the jump to the single exit or the return, see singleExit.
		ret := "return;"
		if c.f.inDefer == 0 {
			if c.pass == 1 {
				c.f.returns++
			}
			if c.f.exit != "" {
				ret = fmt.Sprintf("goto %s;", c.f.exit)
				c.f.exitUsed = true
			}
		}
		switch {
		case n.ExpressionList != nil:
			switch {
			case c.f.t.Result().Kind() == cc.Void:
				w.w("%s; %s", c.expr(w, n.ExpressionList, nil, exprVoid), ret)
			default:
				switch {
				case c.f.inDefer != 0:
					w.w("%s%s = %s; return;", tag(ccgo), retvalName, c.checkVolatileExpr(w, n.ExpressionList, c.f.t.Result(), exprDefault))
				case c.f.exit != "":
					w.w("%s%s = %s; %s", tag(ccgo), retvalName, c.checkVolatileExpr(w, n.ExpressionList, c.f.t.Result(), exprDefault), ret)
				default:
					w.w("return %s;", c.checkVolatileExpr(w, n.ExpressionList, c.f.t.Result(), exprDefault))
				}
			}
		default:
			w.w("%s", ret)
		}
	default:
		c.err(errorf("internal error %T %v", n, n.Case))
	}
}
