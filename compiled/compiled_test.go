// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

package compiled

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-richdoc/richdoc"
	"github.com/go-tex/engine"
)

func mustParse(t *testing.T, src string, opt Options) *richdoc.Document {
	t.Helper()
	d, err := Parse(context.Background(), []byte(src), opt)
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

// A document that typesets no page at all is still a document: an empty body
// is an empty tree, and a \nocite-only one keeps its keys. (The PDF writer
// refuses zero pages; the route Parse takes must not.)
func TestNothingTypesetIsAnEmptyDocument(t *testing.T) {
	same(t, mustParse(t, `\documentclass{article}
\begin{document}
\end{document}`, Options{}), &richdoc.Document{})
	same(t, mustParse(t, `\documentclass{article}
\begin{document}
\nocite{k}
\end{document}`, Options{}), &richdoc.Document{Meta: map[string]string{"nocite": "k"}})
}

// The heading text is the engine's TOC/bookmark string, so an optional short
// title wins over the long one.
func TestTheShortTitleWins(t *testing.T) {
	same(t, mustParse(t, `\documentclass{article}
\begin{document}
\section[Short]{Long}
\end{document}`, Options{}), &richdoc.Document{Blocks: []richdoc.Block{h(1, "Short")}})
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
	_, err := Parse(context.Background(), []byte(src), Options{Strict: true})
	if err == nil || !strings.HasPrefix(err.Error(), "compiled: the engine did not compile the document: ") {
		t.Fatalf("strict: err = %v", err)
	}
}

// The seam: an engine refusal is returned, and no half tree with it.
func TestAnEngineRefusalIsReturned(t *testing.T) {
	saved := compile
	t.Cleanup(func() { compile = saved })
	boom := errors.New("boom")
	compile = func([]byte, engine.Options) (engine.Diagnostics, error) {
		return engine.Diagnostics{Runaway: true}, boom
	}
	d, err := Parse(context.Background(), []byte("x"), Options{})
	if d != nil || !errors.Is(err, boom) {
		t.Fatalf("d = %v, err = %v", d, err)
	}
}

// ⛔ A lenient compile that stopped early returns no error from the engine,
// and the events of what came before. Each early stop is refused on its own,
// with the events present, so a refusal cannot come from an empty tree.
func TestAnEarlyStopIsAnError(t *testing.T) {
	saved := compile
	t.Cleanup(func() { compile = saved })
	for _, c := range []struct {
		diag engine.Diagnostics
		want string
	}{
		{engine.Diagnostics{Runaway: true}, "compiled: the engine stopped a runaway expansion, so the rest of the document is missing"},
		{engine.Diagnostics{PageCapHit: true}, "compiled: the engine stopped at its page limit, so the rest of the document is missing"},
	} {
		compile = func(_ []byte, opt engine.Options) (engine.Diagnostics, error) {
			opt.Structure.Structure(engine.StructureEvent{Kind: engine.StructHeading, Text: "Before"})
			return c.diag, nil
		}
		d, err := Parse(context.Background(), nil, Options{})
		if d != nil || err == nil || err.Error() != c.want {
			t.Fatalf("%+v: d = %v, err = %v", c.diag, d, err)
		}
	}
	// The other losses lenient reports cost only their construct: kept.
	compile = func(_ []byte, opt engine.Options) (engine.Diagnostics, error) {
		opt.Structure.Structure(engine.StructureEvent{Kind: engine.StructHeading, Text: "Kept"})
		return engine.Diagnostics{OpenGroups: 1, RunawayArgs: 1, Skipped: map[string]int{`\x`: 1}}, nil
	}
	same(t, mustParse(t, "", Options{}), &richdoc.Document{Blocks: []richdoc.Block{h(1, "Kept")}})
}

// The reviewer's reproduction, through the real engine: a loop between two
// headings. Lenient used to return the first heading alone, and no error.
func TestARealRunawayIsAnError(t *testing.T) {
	_, err := Parse(context.Background(), []byte(loopBetweenHeadings), Options{})
	if err == nil || !strings.Contains(err.Error(), "runaway") {
		t.Fatalf("err = %v", err)
	}
}

const loopBetweenHeadings = `\documentclass{article}
\begin{document}
\section{Before}
\def\a{\a}\a
\section{After}
\end{document}`

// ⛔ The ceilings count work, so the time a loop takes to reach one is not a
// bound; the context is. The same loop under a deadline far below the time the
// ceilings take ends in the deadline's error, through the real engine, and an
// already cancelled context stops it too. The error wraps ctx.Err() so a caller
// can tell "I stopped it" from "the document is broken".
func TestADeadlineStopsParse(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	d, err := Parse(ctx, []byte(loopBetweenHeadings), Options{})
	if d != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: d = %v, err = %v", d, err)
	}

	done, stop := context.WithCancel(context.Background())
	stop()
	d, err = Parse(done, []byte(loopBetweenHeadings), Options{})
	if d != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: d = %v, err = %v", d, err)
	}
}

// Parse hands the engine its sink, the lenient/strict choice and the limits
// the engine asks a whole-document caller to use, and nothing else: the fonts
// and page geometry do not change the structure.
func TestTheOptionsTheEngineIsGiven(t *testing.T) {
	saved := compile
	t.Cleanup(func() { compile = saved })
	var got engine.Options
	compile = func(_ []byte, opt engine.Options) (engine.Diagnostics, error) {
		got = opt
		return engine.Diagnostics{}, nil
	}
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "mine")
	for _, strict := range []bool{false, true} {
		if _, err := Parse(ctx, nil, Options{Strict: strict}); err != nil {
			t.Fatal(err)
		}
		if got.Lenient == strict || got.Structure == nil || got.Context != ctx ||
			got.StepLimit != engine.StepLimitHeavy || got.NoProgressLimit != engine.NoProgressLimitHeavy {
			t.Fatalf("strict=%v: engine options %+v", strict, got)
		}
	}
}

// ⛔ A document can raise a heading at any int level through \@tocentry. The
// reviewer's probe put a real \section at -9223372036854775806 (an overflow)
// and, with a single entry at -100, every real heading at 6. Each extreme is
// clamped to the engine's -1..5 before the arithmetic: a forged level then
// weighs what a real \part (-1) or \subparagraph (5) would, and no more.
func TestAForgedLevelIsClamped(t *testing.T) {
	for _, c := range []struct {
		forged         string
		entry, section int
	}{
		{"-9223372036854775807", 1, 3}, // as a \part: section is two below
		{"-100", 1, 3},
		{"0", 1, 2},                   // as a \chapter
		{"9223372036854775807", 5, 1}, // as a \subparagraph under the section
	} {
		d := mustParse(t, `\documentclass{article}
\begin{document}
\makeatletter\@tocentry{toc}{`+c.forged+`}{}{x}\makeatother
\section{Real}
\end{document}`, Options{})
		same(t, d, &richdoc.Document{Blocks: []richdoc.Block{h(c.entry, "x"), h(c.section, "Real")}})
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
		{Kind: engine.StructCaption, Text: "untyped"},
		{Kind: engine.StructCaption, Float: "a b"},
		{Kind: engine.StructCaption, Float: `x"y`},
		{Kind: engine.StructCite, Keys: []string{"*"}, Nocite: true},
		{Kind: engine.StructCite, Keys: []string{"b"}, Nocite: true},
	})
	same(t, d, &richdoc.Document{
		Blocks: []richdoc.Block{
			h(3, "section"), h(1, "part"), h(6, "subparagraph"), h(6, "paragraph"),
			richdoc.Paragraph{Classes: []string{"caption", "table"}},
			richdoc.Paragraph{Inlines: []richdoc.Inline{richdoc.Text{Value: "untyped"}}, Classes: []string{"caption"}},
			richdoc.Paragraph{Classes: []string{"caption"}},
			richdoc.Paragraph{Classes: []string{"caption"}},
		},
		Meta: map[string]string{"nocite": "*,b"},
	})
	same(t, build(nil), &richdoc.Document{})
}

// The clamp at each bound, and just inside it: a level one past either end
// lands where the end does, and the extremes cannot overflow.
func TestBuildClampsTheEngineLevel(t *testing.T) {
	for _, c := range []struct {
		levels []int
		want   []int
	}{
		{[]int{math.MinInt, 1}, []int{1, 3}},
		{[]int{-2, 1}, []int{1, 3}},
		{[]int{-1, 1}, []int{1, 3}},
		{[]int{math.MaxInt, 1}, []int{5, 1}},
		{[]int{6, 1}, []int{5, 1}},
		{[]int{5, -1}, []int{6, 1}},
		{[]int{math.MaxInt, math.MinInt}, []int{6, 1}},
	} {
		var evs []engine.StructureEvent
		var want []richdoc.Block
		for i, l := range c.levels {
			evs = append(evs, engine.StructureEvent{Kind: engine.StructHeading, Level: l, Text: "t"})
			want = append(want, h(c.want[i], "t"))
		}
		same(t, build(evs), &richdoc.Document{Blocks: want})
	}
}
