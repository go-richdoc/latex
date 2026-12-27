// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

package compiled

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-richdoc/richdoc"
)

// fuzzDeadline bounds one compilation of a fuzz input. It is generous: the
// benchmark's article compiles in 42 ms, and the bound is there to turn a slow
// input into an error, not to judge speed.
const fuzzDeadline = 20 * time.Second

// FuzzParse points the compiled reader at bytes nobody wrote. The engine does
// the parsing, and its own fuzz targets cover it; what this target owns is the
// path from the events it raises to a richdoc tree, under input the engine
// accepted in lenient mode.
//
// Five properties:
//
//   - Parse does not panic, whatever the engine raised.
//   - its two results are exclusive: a document OR an error, never neither.
//   - Parse is DETERMINISTIC: two compilations of the same bytes give the same
//     tree.
//   - every heading has a level richdoc accepts, 1 to 6, whatever depth the
//     document's sectioning started at, or a level \@tocentry forged;
//   - no paragraph carries an empty class name.
//
// The engine bounds expansion with the step ceilings Parse asks for (the
// Heavy ones), which is what makes an input like \def\a{\a}\a end in an error
// rather than a hang. Those ceilings count work, not time, so each input also
// runs under a deadline (fuzzDeadline): an input that would take longer is
// reported as an error, which is one of the allowed outcomes, never as a hang.
//
// Each input is a whole compilation — 42 ms of engine time on the benchmark's
// article, more under the fuzzer's coverage instrumentation — so one worker
// runs about 8 inputs a second. At that rate Go's default minimisation (up to 60 s per new
// input) is what a run spends its time on: measured 2026-12-27, 19 executions
// in 150 s by default against 460 in 60 s with -fuzzminimizetime 1x, and no
// single input took longer than 10 s. Explore with -fuzzminimizetime 1x.
func FuzzParse(f *testing.F) {
	seeds := []string{
		`\documentclass{article}\begin{document}\section{A}\subsection{B}\cite{k}\end{document}`,
		`\documentclass{book}\begin{document}\chapter{C}\section{S}\subsubsection{T}\end{document}`,
		`\documentclass{article}\begin{document}\begin{figure}\caption{F}\end{figure}\nocite{a,b}\end{document}`,
		`\documentclass{article}\begin{document}\part{P}\subparagraph{Deep}\end{document}`,
		`\documentclass{article}\begin{document}\addcontentsline{toc}{section}{Extra}\end{document}`,
		`\documentclass{article}\begin{document}\undefinedcommand\end{document}`,
		`\documentclass{article}\begin{document}\section{unclosed`,
		`\def\a{\a}\a`,
		// The reviewer's forged level, which the level property below did not
		// reach from any seed before it was found by hand.
		`\documentclass{article}\begin{document}\makeatletter\@tocentry{toc}{-9223372036854775807}{}{x}\section{S}\end{document}`,
		`\documentclass{article}\begin{document}\makeatletter\@tocentry{}{1}{}{x}\end{document}`,
		"",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, src []byte) {
		// A whole compilation per input: keep inputs small so the run explores
		// shapes rather than spending its budget on one long document.
		if len(src) > 4<<10 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), fuzzDeadline)
		defer cancel()
		doc, err := Parse(ctx, src, Options{})
		if err != nil {
			if doc != nil {
				t.Fatalf("both a document and an error: %v", err)
			}
			return
		}
		if doc == nil {
			t.Fatal("neither a document nor an error")
		}

		// The second compilation gets a deadline of its own: one that ran out
		// here would be a timing difference, not a nondeterministic tree.
		ctx2, cancel2 := context.WithTimeout(context.Background(), fuzzDeadline)
		defer cancel2()
		again, err2 := Parse(ctx2, src, Options{})
		if errors.Is(err2, context.DeadlineExceeded) {
			return
		}
		if err2 != nil || again == nil {
			t.Fatalf("the second Parse disagreed with the first: doc=%v err=%v", again != nil, err2)
		}
		if first, second := fmt.Sprintf("%#v", doc), fmt.Sprintf("%#v", again); first != second {
			t.Fatalf("two parses of the same bytes differ\nfirst:\n%.400s\nsecond:\n%.400s", first, second)
		}

		for _, b := range doc.Blocks {
			if h, ok := b.(richdoc.Heading); ok && (h.Level < 1 || h.Level > 6) {
				t.Errorf("a heading at level %d, outside richdoc's 1..6", h.Level)
			}
			if p, ok := b.(richdoc.Paragraph); ok {
				for _, c := range p.Classes {
					if !isClassName(c) {
						t.Errorf("a paragraph class that is not a class name: %q", c)
					}
				}
			}
		}
	})
}
