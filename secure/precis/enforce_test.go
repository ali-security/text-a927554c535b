// Copyright 2015 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package precis

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/internal/testtext"
	"golang.org/x/text/transform"
)

type testCase struct {
	input  string
	output string
	err    error
}

func doTests(t *testing.T, fn func(t *testing.T, p *Profile, tc testCase)) {
	for _, g := range enforceTestCases {
		for i, tc := range g.cases {
			name := fmt.Sprintf("%s:%d:%+q", g.name, i, tc.input)
			t.Run(name, func(t *testing.T) {
				fn(t, g.p, tc)
			})
		}
	}
}

func TestString(t *testing.T) {
	doTests(t, func(t *testing.T, p *Profile, tc testCase) {
		if e, err := p.String(tc.input); tc.err != err || e != tc.output {
			t.Errorf("got %+q (err: %v); want %+q (err: %v)", e, err, tc.output, tc.err)
		}
	})
}

func TestBytes(t *testing.T) {
	doTests(t, func(t *testing.T, p *Profile, tc testCase) {
		if e, err := p.Bytes([]byte(tc.input)); tc.err != err || string(e) != tc.output {
			t.Errorf("got %+q (err: %v); want %+q (err: %v)", string(e), err, tc.output, tc.err)
		}
	})

	t.Run("Copy", func(t *testing.T) {
		// Test that calling Bytes with something that doesn't transform returns a
		// copy.
		orig := []byte("hello")
		b, _ := NewFreeform().Bytes(orig)
		if reflect.ValueOf(b).Pointer() == reflect.ValueOf(orig).Pointer() {
			t.Error("original and result are the same slice; should be a copy")
		}
	})
}

func TestAppend(t *testing.T) {
	doTests(t, func(t *testing.T, p *Profile, tc testCase) {
		if e, err := p.Append(nil, []byte(tc.input)); tc.err != err || string(e) != tc.output {
			t.Errorf("got %+q (err: %v); want %+q (err: %v)", string(e), err, tc.output, tc.err)
		}
	})
}

func TestStringMallocs(t *testing.T) {
	if n := testtext.AllocsPerRun(100, func() { UsernameCaseMapped.String("helloworld") }); n > 0 {
		// TODO: reduce this to 0.
		t.Skipf("got %f allocs, want 0", n)
	}
}

func TestAppendMallocs(t *testing.T) {
	str := []byte("helloworld")
	out := make([]byte, 0, len(str))
	if n := testtext.AllocsPerRun(100, func() { UsernameCaseMapped.Append(out, str) }); n > 0 {
		t.Errorf("got %f allocs, want 0", n)
	}
}

func TestTransformMallocs(t *testing.T) {
	str := []byte("helloworld")
	out := make([]byte, 0, len(str))
	tr := UsernameCaseMapped.NewTransformer()
	if n := testtext.AllocsPerRun(100, func() {
		tr.Reset()
		tr.Transform(out, str, true)
	}); n > 0 {
		t.Errorf("got %f allocs, want 0", n)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestTransformerShortBuffers tests that the precis.Transformer implements the
// spirit, not just the letter (the method signatures), of the
// transform.Transformer interface.
//
// In particular, it tests that, if one or both of the dst or src buffers are
// short, so that multiple Transform calls are required to complete the overall
// transformation, the end result is identical to one Transform call with
// sufficiently long buffers.
func TestTransformerShortBuffers(t *testing.T) {
	testCases := []struct {
		name       string
		srcUnit    []byte
		wantUnit   []byte
		srcRepeat  int
		wantRepeat int
		srcLen     int
		wantLen    int
		wantErr    error
		tr         *Transformer
	}{
		{
			name:       "Freeform",
			srcUnit:    []byte("a\u0300cce\u0301nts"), // NFD normalization form
			wantUnit:   []byte("àccénts"),             // NFC normalization form
			srcRepeat:  16,
			wantRepeat: 16,
			srcLen:     11,
			wantLen:    9,
			tr:         NewFreeform().NewTransformer(),
		},
		{
			name:       "Nickname1",
			srcUnit:    []byte("a\u0300cce\u0301nts"),
			wantUnit:   []byte("àccénts"),
			srcRepeat:  16,
			wantRepeat: 16,
			srcLen:     11,
			wantLen:    9,
			tr:         Nickname.NewTransformer(),
		},
		{
			name:       "Nickname2",
			srcUnit:    []byte("ﷺ"), // U+FDFA
			wantUnit:   []byte("صلى الله عليه وسلم"),
			srcRepeat:  16,
			wantRepeat: 16,
			srcLen:     3,
			wantLen:    33,
			tr:         Nickname.NewTransformer(),
		},
		{
			name:       "incomplete 3-byte rune",
			srcUnit:    []byte("a\xef\xb7"), // input ends in an incomplete 3-byte rune
			wantUnit:   []byte("a"),
			srcRepeat:  1,
			wantRepeat: 1,
			srcLen:     3,
			wantLen:    1,
			wantErr:    errDisallowedRune,
			tr:         Nickname.NewTransformer(),
		},
		{
			name:       "bad utf8",
			srcUnit:    []byte("a\xff"), // \xff is never valid
			wantUnit:   []byte("a"),
			srcRepeat:  1,
			wantRepeat: 1,
			srcLen:     2,
			wantLen:    1,
			wantErr:    errDisallowedRune,
			tr:         Nickname.NewTransformer(),
		},
		{
			name:       "Nickname space",
			srcUnit:    []byte("abcd b"),
			wantUnit:   []byte("abcd b"),
			srcRepeat:  16,
			wantRepeat: 16,
			srcLen:     6,
			wantLen:    6,
			tr:         Nickname.NewTransformer(),
		},
		{
			name:       "Nickname return nil",
			srcUnit:    []byte("a b"),
			wantUnit:   []byte("a b"),
			srcRepeat:  10,
			wantRepeat: 10,
			srcLen:     3,
			wantLen:    3,
			tr:         Nickname.NewTransformer(),
		},
		{
			name:       "Nickname partial",
			srcUnit:    []byte("ﷺ"), // U+FDFA (3 bytes)
			wantUnit:   []byte("ﷺ"),
			srcRepeat:  16,
			wantRepeat: 16,
			srcLen:     3,
			wantLen:    3,
			tr:         &Transformer{&nickAdditionalMapping{}},
		},
		{
			name:       "context boundary",
			srcUnit:    []byte("\u0628\u200c\u0627"), // JoiningD + ZWNJ + JoiningR (2+3+2=7 bytes)
			wantUnit:   []byte("\u0628\u200c\u0627"),
			srcRepeat:  16,
			wantRepeat: 16,
			srcLen:     7,
			wantLen:    7,
			tr:         NewFreeform().NewTransformer(),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			src := bytes.Repeat(tc.srcUnit, tc.srcRepeat)
			want := bytes.Repeat(tc.wantUnit, tc.wantRepeat)
			const long = 4096
			dst := make([]byte, long)

			// 5, 7, 9, 11, 13, 16 and 17 are all pair-wise co-prime, which means that
			// slicing the dst and src buffers into 5, 7, 13 and 17 byte chunks will
			// fall at different places inside the repeated srcUnit's and wantUnit's.
			if len(tc.srcUnit) != tc.srcLen || len(tc.wantUnit) != tc.wantLen || len(src) > long || len(want) > long {
				t.Fatal("inconsistent lengths")
			}
			for _, deltaD := range []int{5, 7, 13, 17, long} {
			loop:
				for _, deltaS := range []int{5, 7, 13, 17, long} {
					tc.tr.Reset()
					d0 := 0
					s0 := 0
					var nDst, nSrc int
					var err error
					for {
						d1 := min(len(dst), d0+deltaD)
						s1 := min(len(src), s0+deltaS)
						nDst, nSrc, err = tc.tr.Transform(dst[d0:d1:d1], src[s0:s1:s1], s1 == len(src))
						d0 += nDst
						s0 += nSrc
						if err == nil && s0 == len(src) {
							break
						}
						if err == nil {
							continue
						}
						if err == transform.ErrShortDst || (err == transform.ErrShortSrc && s1 < len(src)) {
							continue
						}
						if err == tc.wantErr && (s1 == len(src) || tc.wantErr != transform.ErrShortSrc) {
							break
						}
						t.Errorf("deltaD=%d, deltaS=%d: %v", deltaD, deltaS, err)
						continue loop
					}
					if tc.wantErr == nil && s0 != len(src) {
						t.Errorf("deltaD=%d, deltaS=%d: s0: got %d, want %d", deltaD, deltaS, s0, len(src))
						continue
					}
					if d0 != len(want) {
						t.Errorf("deltaD=%d, deltaS=%d: d0: got %d, want %d", deltaD, deltaS, d0, len(want))
						continue
					}
					got := dst[:d0]
					if !bytes.Equal(got, want) {
						t.Errorf("deltaD=%d, deltaS=%d:\ngot  %q\nwant %q", deltaD, deltaS, got, want)
						continue
					}
					if err != tc.wantErr {
						t.Errorf("incorrect error: got %t, want %t", err, tc.wantErr)
					}
				}
			}
		})
	}
}

// transformChunked runs tr over src, passing at most srcLen source bytes and a
// destination buffer of dstLen bytes to each Transform call. It reports an
// error instead of panicking if tr panics or returns counts that do not fit
// the buffers it was given.
func transformChunked(tr transform.Transformer, src []byte, dstLen, srcLen int) (got []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Transform panicked: %v", r)
		}
	}()
	tr.Reset()
	dst := make([]byte, dstLen)
	s0 := 0
	for i := 0; i < 64*(len(src)+1); i++ {
		s1 := min(len(src), s0+srcLen)
		nDst, nSrc, err := tr.Transform(dst, src[s0:s1:s1], s1 == len(src))
		if nDst < 0 || nDst > len(dst) || nSrc < 0 || nSrc > s1-s0 {
			return got, fmt.Errorf("Transform returned nDst=%d, nSrc=%d for len(dst)=%d, len(src)=%d", nDst, nSrc, len(dst), s1-s0)
		}
		got = append(got, dst[:nDst]...)
		s0 += nSrc
		switch {
		case err == nil && s0 == len(src):
			return got, nil
		case err == nil, err == transform.ErrShortDst, err == transform.ErrShortSrc:
		default:
			return got, err
		}
	}
	return got, fmt.Errorf("Transform made no progress at offset %d", s0)
}

// TestNicknameMappingShortDst tests that the Nickname additional mapping never
// writes past the end of, or reports more bytes than were written to, a short
// destination buffer, and that splitting src or dst across calls does not
// change the result.
func TestNicknameMappingShortDst(t *testing.T) {
	testCases := []struct {
		src  string
		want string
	}{
		// A pending space must not be written when dst is already full.
		{"abcde f", "abcde f"},
		{"abcd  e", "abcd e"},
		// A multi-byte rune that does not fit must not be counted in nDst,
		// also when it directly follows a pending space.
		{"a\ufdfa\ufdfa", "a\ufdfa\ufdfa"},
		{"ab  \ufdfa b", "ab \ufdfa b"},
		// Non-ASCII spaces split across src chunks must still be recognized.
		{"ab\u3000\u3000cd\u3000e", "ab cd e"},
		{"  a  b  ", "a b"},
	}
	for _, tc := range testCases {
		for dstLen := utf8.UTFMax; dstLen <= len(tc.want)+1; dstLen++ {
			for srcLen := utf8.UTFMax; srcLen <= len(tc.src); srcLen++ {
				got, err := transformChunked(&nickAdditionalMapping{}, []byte(tc.src), dstLen, srcLen)
				if err != nil {
					t.Errorf("%+q: dstLen=%d, srcLen=%d: %v", tc.src, dstLen, srcLen, err)
					continue
				}
				if string(got) != tc.want {
					t.Errorf("%+q: dstLen=%d, srcLen=%d: got %+q; want %+q", tc.src, dstLen, srcLen, got, tc.want)
				}
			}
		}
	}
}

// TestNicknameLongExpansion tests that the Nickname profile does not panic on
// input that NFKC expands beyond the buffers sized for the original input.
// U+FDFA expands to 33 bytes, including spaces, so the Nickname additional
// mapping of a later rule application gets a destination buffer that is too
// short.
func TestNicknameLongExpansion(t *testing.T) {
	const fdfa = "\u0635\u0644\u0649 \u0627\u0644\u0644\u0647 \u0639\u0644\u064a\u0647 \u0648\u0633\u0644\u0645" // NFKC of U+FDFA
	testCases := []struct {
		src  string
		want string
	}{
		{strings.Repeat("\ufdfa", 1000), strings.Repeat(fdfa, 1000)},
		{strings.Repeat("a\ufdfa", 1000), strings.Repeat("a"+fdfa, 1000)},
		{strings.Repeat("\ufdfa\u00a0", 1000), strings.TrimSuffix(strings.Repeat(fdfa+" ", 1000), " ")},
	}
	apis := []struct {
		name string
		f    func(s string) (string, error)
	}{
		{"String", Nickname.String},
		{"CompareKey", Nickname.CompareKey},
		{"Bytes", func(s string) (string, error) {
			b, err := Nickname.Bytes([]byte(s))
			return string(b), err
		}},
		{"Append", func(s string) (string, error) {
			b, err := Nickname.Append(nil, []byte(s))
			return string(b), err
		}},
	}
	for i, tc := range testCases {
		for _, api := range apis {
			got, err := func() (got string, err error) {
				defer func() {
					if r := recover(); r != nil {
						err = fmt.Errorf("panicked: %v", r)
					}
				}()
				return api.f(tc.src)
			}()
			if err != nil {
				t.Errorf("%d: %s: %v", i, api.name, err)
				continue
			}
			if got != tc.want {
				t.Errorf("%d: %s: got %d bytes, want %d bytes", i, api.name, len(got), len(tc.want))
			}
		}
		for _, dstLen := range []int{5, 7, 13, 17, 4096} {
			for _, srcLen := range []int{5, 7, 13, 17, len(tc.src)} {
				got, err := transformChunked(Nickname.NewTransformer(), []byte(tc.src), dstLen, srcLen)
				if err != nil {
					t.Errorf("%d: Transformer: dstLen=%d, srcLen=%d: %v", i, dstLen, srcLen, err)
					continue
				}
				if string(got) != tc.want {
					t.Errorf("%d: Transformer: dstLen=%d, srcLen=%d: got %d bytes, want %d bytes", i, dstLen, srcLen, len(got), len(tc.want))
				}
			}
		}
	}
}
