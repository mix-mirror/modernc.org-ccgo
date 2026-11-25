// Copyright 2026 The CCGO Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sauce

import (
	"go/format"
	"strings"
	"testing"
)

// TestUnreachableCodeElimination checks that what go vet reports as
// unreachable code is removed, and nothing else.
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
		})
	}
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
