// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

package compiled

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/go-richdoc/richdoc"
	"github.com/go-tex/engine"
)

func mustParse(t *testing.T, src string, opt Options) *richdoc.Document {
	t.Helper()
	d, err := Parse([]byte(src), opt)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return d
}

func h(level int, s string) richdoc.Heading {
	return richdoc.Heading{Level: level, Inlines: []richdoc.Inline{richdoc.Text{Value: s}}}
}

func cites(keys ...string) richdoc.Paragraph {
	p := richdoc.Paragraph{Classes: []string{"citation"}}
	for _, k := range keys {
		p.Inlines = append(p.Inlines, richdoc.CrossRef{Target: k, Kind: richdoc.RefCite})
	}
	return p
}

func caption(float, s string) richdoc.Paragraph {
	return richdoc.Paragraph{Inlines: []richdoc.Inline{richdoc.Text{Value: s}}, Classes: []string{"caption", float}}
}

func same(t *testing.T, got *richdoc.Document, want *richdoc.Document) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tree:\n got %#v\nwant %#v", got, want)
	}
}

// An article, compiled: headings at the levels the parent package's Parse
// gives them, the caption with its float's type, a citation's keys one by one,
// and \nocite's keys kept out of the body.
func TestAnArticle(t *testing.T) {
	d := mustParse(t, `\documentclass{article}
\begin{document}
\section{Introduction}
Text \cite{knuth,lamport}.
\subsection{R\'esultats}
\begin{figure}\caption{A plot}\end{figure}
\nocite{extra}
\end{document}`, Options{})
	same(t, d, &richdoc.Document{
		Blocks: []richdoc.Block{
			h(1, "Introduction"),
			cites("knuth", "lamport"),
			h(2, "Résultats"),
			caption("figure", "A plot"),
		},
		Meta: map[string]string{"nocite": "extra"},
	})
}

// ⭐ The reason this package exists: a heading reached through the document's
// own macro is a heading. The parent package's subset parser sees \mysec as an
// unknown command and keeps it raw.
func TestAHeadingThroughAMacroIsAHeading(t *testing.T) {
	d := mustParse(t, `\documentclass{article}
\newcommand\mysec[1]{\section{#1}}
\begin{document}
\mysec{Hidden}
\end{document}`, Options{})
	same(t, d, &richdoc.Document{Blocks: []richdoc.Block{h(1, "Hidden")}})
}

// A book's shallowest heading is its chapter, and the chapter is level 1.
func TestABookStartsAtItsChapter(t *testing.T) {
	d := mustParse(t, `\documentclass{book}
\begin{document}
\chapter{One}
\section{Two}
\end{document}`, Options{})
	same(t, d, &richdoc.Document{Blocks: []richdoc.Block{h(1, "One"), h(2, "Two")}})
}

// A document with nothing the engine raises compiles to an empty tree, which
// is what it contains, and not to an error.
func TestNothingRaisedIsAnEmptyDocument(t *testing.T) {
	same(t, mustParse(t, `\documentclass{article}
\begin{document}
Only prose.
\end{document}`, Options{}), &richdoc.Document{})
}

// Lenient by default: an undefined command costs nothing but itself. Strict
// refuses it, and the refusal is the engine's, wrapped.
func TestStrictRefusesWhatLenientSkips(t *testing.T) {
	src := `\documentclass{article}
\begin{document}
\section{Kept}
\undefinedcommandhere
\end{document}`
	same(t, mustParse(t, src, Options{}), &richdoc.Document{Blocks: []richdoc.Block{h(1, "Kept")}})
	_, err := Parse([]byte(src), Options{Strict: true})
	if err == nil || !strings.HasPrefix(err.Error(), "compiled: the engine did not compile the document: ") {
		t.Fatalf("strict: err = %v", err)
	}
}

// The seam: an engine refusal is returned, and no half tree with it.
func TestAnEngineRefusalIsReturned(t *testing.T) {
	saved := compile
	t.Cleanup(func() { compile = saved })
	boom := errors.New("boom")
	compile = func([]byte, engine.Options) error { return boom }
	d, err := Parse([]byte("x"), Options{})
	if d != nil || !errors.Is(err, boom) {
		t.Fatalf("d = %v, err = %v", d, err)
	}
}

// Parse hands the engine its sink and the lenient/strict choice, and nothing
// else: the fonts and page geometry do not change the structure.
func TestTheOptionsTheEngineIsGiven(t *testing.T) {
	saved := compile
	t.Cleanup(func() { compile = saved })
	var got engine.Options
	compile = func(_ []byte, opt engine.Options) error { got = opt; return nil }
	for _, strict := range []bool{false, true} {
		if _, err := Parse(nil, Options{Strict: strict}); err != nil {
			t.Fatal(err)
		}
		if got.Lenient == strict || got.Structure == nil {
			t.Fatalf("strict=%v: engine options %+v", strict, got)
		}
	}
}

// The level arithmetic, on events no class would produce in one document:
// the shallowest heading is 1 wherever it sits in the order, a \part-rooted
// tree reaching \subparagraph clamps at 6, an unknown kind is skipped, and an
// empty caption has no inlines.
func TestBuild(t *testing.T) {
	d := build([]engine.StructureEvent{
		{Kind: engine.StructHeading, Level: 1, Text: "section"},
		{Kind: engine.StructHeading, Level: -1, Text: "part"},
		{Kind: engine.StructHeading, Level: 5, Text: "subparagraph"},
		{Kind: engine.StructHeading, Level: 4, Text: "paragraph"},
		{Kind: engine.StructureKind(200)},
		{Kind: engine.StructCaption, Float: "table"},
		{Kind: engine.StructCite, Keys: []string{"*"}, Nocite: true},
		{Kind: engine.StructCite, Keys: []string{"b"}, Nocite: true},
	})
	same(t, d, &richdoc.Document{
		Blocks: []richdoc.Block{
			h(3, "section"), h(1, "part"), h(6, "subparagraph"), h(6, "paragraph"),
			richdoc.Paragraph{Classes: []string{"caption", "table"}},
		},
		Meta: map[string]string{"nocite": "*,b"},
	})
	same(t, build(nil), &richdoc.Document{})
}
