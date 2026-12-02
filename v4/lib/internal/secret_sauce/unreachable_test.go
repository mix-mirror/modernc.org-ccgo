// Copyright 2026 The CCGO Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sauce

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// TestUnreachableCodeElimination checks that what go vet reports as
// unreachable code is removed, and nothing else, and that the result still
// type checks.
func TestUnreachableCodeElimination(t *testing.T) {
	for _, test := range []struct{ name, in, want string }{
		{"goto after return, label still used", `
func f(x int) int {
	if x > 0 {
		goto L
	}
	return 1
	goto L
L:
	return 2
}`, `
func f(x int) int {
	if x > 0 {
		goto L
	}
	return 1
L:
	return 2
}`},
		{"the label loses its last use", `
func f() (r int) {
	r = 1
	return r
	goto L
L:
	r = 2
	return r
}`, `
func f() (r int) {
	r = 1
	return r
}`},
		{"chained labels", `
func f() (r int) {
	return 1
	goto L
L:
	goto M
M:
	return 2
}`, `
func f() (r int) {
	return 1
}`},
		{"break after return in a case", `
func f(x int) int {
	switch x {
	case 1:
		return 1
		break
	case 2:
		return 2
		fallthrough
	case 3:
		x++
	}
	return 0
}`, `
func f(x int) int {
	switch x {
	case 1:
		return 1
	case 2:
		return 2
	case 3:
		x++
	}
	return 0
}`},
		{"after an endless loop", `
func f() int {
	for {
	}
	return 0
}`, `
func f() int {
	for {
	}
}`},
		{"loop with a break", `
func f() int {
	for {
		break
		println()
	}
	return 0
}`, `
func f() int {
	for {
		break
	}
	return 0
}`},
		{"labeled loop with a labeled break", `
func f() int {
L:
	for {
		for {
			break L
		}
	}
	return 0
}`, `
func f() int {
L:
	for {
		for {
			break L
		}
	}
	return 0
}`},
		{"if and else both return", `
func f(x int) int {
	if x > 0 {
		return 1
	} else {
		return 2
	}
	return 3
}`, `
func f(x int) int {
	if x > 0 {
		return 1
	} else {
		return 2
	}
}`},
		{"if without else", `
func f(x int) int {
	if x > 0 {
		return 1
	}
	return 3
}`, `
func f(x int) int {
	if x > 0 {
		return 1
	}
	return 3
}`},
		{"switch with default, all return", `
func f(x int) int {
	switch x {
	case 1:
		return 1
	default:
		return 2
	}
	return 3
}`, `
func f(x int) int {
	switch x {
	case 1:
		return 1
	default:
		return 2
	}
}`},
		{"switch without default", `
func f(x int) int {
	switch x {
	case 1:
		return 1
	}
	return 3
}`, `
func f(x int) int {
	switch x {
	case 1:
		return 1
	}
	return 3
}`},
		{"panic", `
func f() int {
	panic(0)
	return 1
}`, `
func f() int {
	panic(0)
}`},
		{"a shadowed panic", `
func f() int {
	panic := func(int) {}
	panic(0)
	return 1
}`, `
func f() int {
	panic := func(int) {}
	panic(0)
	return 1
}`},
		{"continue", `
func f() {
	for i := 0; i < 3; i++ {
		continue
		println(i)
	}
}`, `
func f() {
	for i := 0; i < 3; i++ {
		continue
	}
}`},
		{"a whole dead block, with its goto", `
func f() int {
	return 1
	{
		goto L
	}
L:
	return 2
}`, `
func f() int {
	return 1
}`},
		{"a run with a declaration is kept", `
func f() int {
	return 1
	var y int
	_ = y
	goto L
L:
	return y
}`, `
func f() int {
	return 1
	var y int
	_ = y
	goto L
L:
	return y
}`},
		{"a label that a goto reaches is kept", `
func f(x int) int {
	goto L
	x++
L:
	return x
}`, `
func f(x int) int {
	goto L
L:
	return x
}`},
		{"a function literal", `
func f() func() int {
	return func() int {
		return 1
		goto L
	L:
		return 2
	}
}`, `
func f() func() int {
	return func() int {
		return 1
	}
}`},
		{"empty labeled statements, as ccgo writes them", `
func f(x int) int {
	if x > 0 {
		goto _1
	}
	return 0
	goto _2
_1:
	;
	x++
_2:
	;
	return x
}`, `
func f(x int) int {
	if x > 0 {
		goto _1
	}
	return 0
_1:
	;
	x++
	return x
}`},
		{"the last use of a local is removed", `
func f() int {
	x := 1
	return 0
	return x
}`, `
func f() int {
	x := 1
	_ = x
	return 0
}`},
		{"a local that keeps a use", `
func f() int {
	x := 1
	println(x)
	return 0
	return x
}`, `
func f() int {
	x := 1
	println(x)
	return 0
}`},
		{"an assignment is not a use", `
func f() int {
	var x, y int
	x = 1
	y++
	return 0
	return x + y
}`, `
func f() int {
	var x, y int
	x = 1
	y++
	_ = x
	return 0
}`},
		{"a field selector is a use", `
func f() int {
	var s struct{ f int }
	return 0
	return s.f
}`, `
func f() int {
	var s struct{ f int }
	_ = s
	return 0
}`},
		{"a parameter needs no use", `
func f(p int) int {
	return 0
	return p
}`, `
func f(p int) int {
	return 0
}`},
		{"the code after the anchor is removed later", `
func f() int {
	x := 1
	return 0
	goto L
L:
	return 1
	println(x)
	return 2
}`, `
func f() int {
	x := 1
	_ = x
	return 0
}`},
		{"in a function literal", `
func f() func() int {
	x := 1
	return func() int {
		return 0
		return x
	}
}`, `
func f() func() int {
	x := 1
	return func() int {
		_ = x
		return 0
	}
}`},
		{"a local declared in removed code", `
func f() int {
	return 0
	if true {
		x := 1
		return x
	}
	return 1
}`, `
func f() int {
	return 0
}`},
		{"statx on loongarch64, as ccgo writes it", `
type TLS struct{}

func (*TLS) Alloc(int) uintptr { return 0 }
func (*TLS) Free(int)          {}

func syscall5() int32           { return 0 }
func fstatat(uintptr) int32     { return 0 }
func load(uintptr) int64        { return 0 }
func store(uintptr, int64)      {}

func Xstatx(tls *TLS, stx uintptr) int32 {
	bp := tls.Alloc(128)
	defer tls.Free(128)
	var ret int32
	_ = ret
	ret = syscall5()
	return ret
	if ret != -38 {
		return ret
	}
	ret = fstatat(bp)
	if ret != 0 {
		return ret
	}
	store(stx, load(bp))
	return 0
}`, `
type TLS struct{}

func (*TLS) Alloc(int) uintptr { return 0 }
func (*TLS) Free(int)          {}

func syscall5() int32           { return 0 }
func fstatat(uintptr) int32     { return 0 }
func load(uintptr) int64        { return 0 }
func store(uintptr, int64)      {}

func Xstatx(tls *TLS, stx uintptr) int32 {
	bp := tls.Alloc(128)
	defer tls.Free(128)
	var ret int32
	_ = ret
	ret = syscall5()
	_ = bp
	return ret
}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := "package p\n" + test.in + "\n"
			got, err := UnreachableCodeElimination("test.go", []byte(in))
			if err != nil {
				t.Fatal(err)
			}

			if got, err = format.Source(got); err != nil {
				t.Fatalf("%v\n%s", err, got)
			}

			want, err := format.Source([]byte("package p\n" + test.want + "\n"))
			if err != nil {
				t.Fatal(err)
			}

			// The linker removes the empty lines the pass leaves in a function.
			if g, w := noEmptyLines(got), noEmptyLines(want); g != w {
				t.Errorf("got\n%s\nwant\n%s", g, w)
			}

			if err := typeCheck([]byte(in)); err != nil {
				t.Fatalf("input: %v", err)
			}

			if err := typeCheck(got); err != nil {
				t.Errorf("%v\n%s", err, got)
			}
		})
	}
}

// typeCheck reports the first error go/types finds in b, for example a local
// variable or a label that is declared and not used.
func typeCheck(b []byte) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "test.go", b, 0)
	if err != nil {
		return err
	}

	_, err = (&types.Config{}).Check("p", fset, []*ast.File{f}, nil)
	return err
}

func noEmptyLines(b []byte) string {
	var a []string
	for _, v := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(v) != "" {
			a = append(a, v)
		}
	}
	return strings.Join(a, "\n")
}
