// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

package compiled

import (
	"context"
	"testing"

	"github.com/go-richdoc/latex"
)

// benchArticle is a small article both readers understand, so the two
// benchmarks below price the same answer.
const benchArticle = `\documentclass{article}
\begin{document}
\section{Introduction}
Text \cite{knuth,lamport}.
\subsection{Method}
More text.
\begin{figure}\caption{A plot}\end{figure}
\section{Conclusion}
End.
\end{document}`

// BenchmarkParse prices a full compilation, the whole of this package's cost:
// the engine loads LaTeX, typesets every pass and renders a PDF that is thrown
// away, because it has no entry point that stops before rendering.
func BenchmarkParse(b *testing.B) {
	src := []byte(benchArticle)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(context.Background(), src, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSubsetParse is the parent package's hand-written reader on the
// same bytes: the price of NOT running the document.
func BenchmarkSubsetParse(b *testing.B) {
	src := []byte(benchArticle)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := latex.Parse(src); err != nil {
			b.Fatal(err)
		}
	}
}
