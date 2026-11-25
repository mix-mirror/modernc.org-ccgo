// Copyright 2026 The CCGO Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ccgo // import "modernc.org/ccgo/v4/lib"

import (
	"testing"
)

// TestCaseRange checks GNU case ranges, "case lo ... hi:", against the host C
// compiler: ranges next to plain cases, fall through, an empty range, ranges of
// unsigned and of negative values, and ranges inside a loop, a do-while entered
// in the middle included.
func TestCaseRange(t *testing.T) {
	testHostCCvsCcgo(t, `
#include <stdio.h>

static const char *kind(int c) {
	switch (c) {
	case 'a' ... 'z': return "lower";
	case 'A' ... 'Z': return "upper";
	case '0' ... '9': return "digit";
	case ' ': return "space";
	case 200 ... 100: return "empty";
	default: return "other";
	}
}

static int fall(unsigned u) {
	int r = 0;
	switch (u) {
	case 0 ... 2: r += 1;
	case 3: r += 10; break;
	case 4 ... 0xffffffff: r += 100;
	}
	return r;
}

static int neg(signed char c) {
	switch (c) {
	case -128 ... -1: return -1;
	case 0: return 0;
	}
	return 1;
}

static int loop(int n) {
	int r = 0;
	for (int i = 0; i < n; i++) {
		switch (i) {
		case 1 ... 3: r += i; continue;
		case 5 ... 7: r -= i; break;
		default: r++;
		}
		r *= 2;
	}
	return r;
}

static int duff(int n) {
	int x = 0, k = (n + 3) / 4;
	switch (n % 4) {
	case 0: do { x += 2;
	case 1 ... 3: x++;
	} while (--k > 0);
	}
	return x;
}

int main(void) {
	const char *s = "aZ5 #";
	for (const char *p = s; *p; p++) {
		printf("%c %s\n", *p, kind(*p));
	}
	printf("%s\n", kind(150));
	unsigned us[] = {0, 2, 3, 4, 4000000000u};
	for (int i = 0; i < 5; i++) {
		printf("fall %u %d\n", us[i], fall(us[i]));
	}
	printf("neg %d %d %d %d\n", neg(-128), neg(-1), neg(0), neg(127));
	printf("loop %d %d\n", loop(4), loop(10));
	for (int n = 1; n <= 9; n++) {
		printf("duff %d %d\n", n, duff(n));
	}
	return 0;
}
`)
}
