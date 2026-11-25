// Copyright 2026 The CCGO Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ccgo // import "modernc.org/ccgo/v4/lib"

import (
	"testing"
)

// TestOverflowBuiltins checks __builtin_add_overflow, __builtin_sub_overflow
// and __builtin_mul_overflow against the host C compiler, for every integer
// width, signed and unsigned, over edge values. ccgo writes the checks inline;
// before, it called libc functions, and libc v1.80.0 had only some of them,
// int and unsigned short among the missing. The test also checks that the
// result is not stored when the builtin is not evaluated, and that arguments
// with side effects are evaluated once.
func TestOverflowBuiltins(t *testing.T) {
	testHostCCvsCcgo(t, `
#include <limits.h>
#include <stdio.h>

#define SIGNED(type, MIN, MAX) { \
	type v[] = {0, 1, -1, 2, MIN, MAX, MIN + 1, MAX - 1, MAX / 2, MIN / 2}; \
	for (int i = 0; i < 10; i++) { \
		for (int j = 0; j < 10; j++) { \
			type r; \
			int o = __builtin_add_overflow(v[i], v[j], &r); \
			printf("%s %lld + %lld: %d %lld\n", #type, (long long)v[i], (long long)v[j], o, (long long)r); \
			o = __builtin_sub_overflow(v[i], v[j], &r); \
			printf("%s %lld - %lld: %d %lld\n", #type, (long long)v[i], (long long)v[j], o, (long long)r); \
			o = __builtin_mul_overflow(v[i], v[j], &r); \
			printf("%s %lld * %lld: %d %lld\n", #type, (long long)v[i], (long long)v[j], o, (long long)r); \
		} \
	} \
}

#define UNSIGNED(type, MAX) { \
	type v[] = {0, 1, 2, MAX, MAX - 1, MAX / 2, MAX / 2 + 1}; \
	for (int i = 0; i < 7; i++) { \
		for (int j = 0; j < 7; j++) { \
			type r; \
			int o = __builtin_add_overflow(v[i], v[j], &r); \
			printf("%s %llu + %llu: %d %llu\n", #type, (unsigned long long)v[i], (unsigned long long)v[j], o, (unsigned long long)r); \
			o = __builtin_sub_overflow(v[i], v[j], &r); \
			printf("%s %llu - %llu: %d %llu\n", #type, (unsigned long long)v[i], (unsigned long long)v[j], o, (unsigned long long)r); \
			o = __builtin_mul_overflow(v[i], v[j], &r); \
			printf("%s %llu * %llu: %d %llu\n", #type, (unsigned long long)v[i], (unsigned long long)v[j], o, (unsigned long long)r); \
		} \
	} \
}

int main(void) {
	SIGNED(signed char, SCHAR_MIN, SCHAR_MAX)
	SIGNED(short, SHRT_MIN, SHRT_MAX)
	SIGNED(int, INT_MIN, INT_MAX)
	SIGNED(long, LONG_MIN, LONG_MAX)
	SIGNED(long long, LLONG_MIN, LLONG_MAX)
	UNSIGNED(unsigned char, UCHAR_MAX)
	UNSIGNED(unsigned short, USHRT_MAX)
	UNSIGNED(unsigned, UINT_MAX)
	UNSIGNED(unsigned long, ULONG_MAX)
	UNSIGNED(unsigned long long, ULLONG_MAX)

	int x = 0, r = 5, k;
	k = x && __builtin_add_overflow(INT_MAX, 1, &r);
	printf("and %d %d\n", k, r);
	x = 1;
	k = x && __builtin_add_overflow(INT_MAX, 1, &r);
	printf("and %d %d\n", k, r);
	r = 5;
	k = x ? 7 : __builtin_mul_overflow(INT_MAX, 2, &r);
	printf("cond %d %d\n", k, r);
	if (__builtin_sub_overflow(INT_MIN, x, &r)) {
		printf("if %d\n", r);
	}
	int i = 10, j = 20;
	k = __builtin_add_overflow(i++, j--, &r);
	printf("side effects %d %d %d %d\n", k, r, i, j);
	return 0;
}
`)
}
