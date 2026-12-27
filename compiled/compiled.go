// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

package compiled

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-richdoc/richdoc"
	"github.com/go-tex/engine"
)

// Options say how to compile.
type Options struct {
	// Strict aborts on the first thing the engine cannot do, as TeX does.
	//
	// The default is lenient, as in latex/pdf: a command outside the engine's
	// implemented set should cost the tree the construct it held, not the
	// whole document. A caller that wants to be told asks for strict.
	Strict bool
}

// Parse compiles a LaTeX document and returns the tree of what the engine
// raised while typesetting it. See the package documentation for what that
// tree holds today.
//
// A document the engine refuses returns the engine's error. A document that
// compiles and raises nothing — plain text, no heading, caption or citation —
// returns an empty document, not an error: that is what it contains.
//
// A lenient compile that STOPPED EARLY is an error too, although the engine
// returns none: a runaway expansion or the page-count backstop ends the
// document where it tripped, and a tree of what came before would read as the
// whole document. Losses that cost only the construct they hit — an undefined
// command, a group left open — are what lenient is for, and are not errors.
//
// ctx bounds the compilation in wall-clock time (engine.Options.Context): once
// it is done, expansion stops at the engine's next poll and Parse returns an
// error for which errors.Is(err, ctx.Err()) holds. The engine's ceilings bound
// WORK, not time, and a hostile document can spend tens of seconds before one
// fires, so a caller compiling documents it did not write must pass a context
// with a deadline. context.Background() sets none.
func Parse(ctx context.Context, src []byte, opt Options) (*richdoc.Document, error) {
	var rec recorder
	diag, err := compile(src, engine.Options{
		Lenient:   !opt.Strict,
		Structure: &rec,
		Context:   ctx,
		// The engine's own ceilings are tuned for a caller exercising its loop
		// guard. For a whole document it asks for these: at its own, a
		// figure-heavy paper stops at page 7 of 18, which here would now be
		// an error rather than a short tree.
		StepLimit:       engine.StepLimitHeavy,
		NoProgressLimit: engine.NoProgressLimitHeavy,
	})
	switch {
	case err != nil:
		return nil, fmt.Errorf("compiled: the engine did not compile the document: %w", err)
	case diag.Runaway:
		return nil, errors.New("compiled: the engine stopped a runaway expansion, so the rest of the document is missing")
	case diag.PageCapHit:
		return nil, errors.New("compiled: the engine stopped at its page limit, so the rest of the document is missing")
	}
	return build(rec.events), nil
}

// recorder keeps the events, because a heading's richdoc level depends on the
// shallowest heading in the WHOLE document (see build), which is known only
// once the last event has arrived. The engine bounds how many it raises
// (maxStructureBytes, 32 MiB), so the slice is bounded with it.
type recorder struct{ events []engine.StructureEvent }

func (r *recorder) Structure(ev engine.StructureEvent) { r.events = append(r.events, ev) }

// compile is the seam a test replaces to watch a refusal. The engine is run
// for its events only: the pages are thrown away. There is no exported entry
// point that compiles without rendering, and NewDocument loads Plain TeX rather
// than LaTeX, so a Compile* entry point is the only public route to a LaTeX
// document's structure.
//
// The SVG one, not the PDF one: a PDF must have a page, and the PDF writer
// refuses a document that typeset nothing ("document has no pages") — an empty
// body, or one holding only \nocite or \addcontentsline. Such a document
// compiled, and its tree is empty or holds only what it raised; refusing it
// would lose Meta["nocite"]. The SVG route returns no page and no error, and
// the events were delivered before either renderer ran (engine compile).
var compile = func(src []byte, opt engine.Options) (engine.Diagnostics, error) {
	_, diag, err := engine.CompileToSVGPagesDiag(src, opt)
	return diag, err
}

// richdoc's heading levels run 1..6, as HTML's do.
const maxHeadingLevel = 6

// The engine's heading levels: -1 \part to 5 \subparagraph. Its own headings
// stay inside, but a document can raise any int through the toc-entry macro
// (\@tocentry{toc}{-9223372036854775807}{}{x}), and one such level must neither
// overflow the arithmetic below nor push every real heading to level 6.
const minEngineLevel, maxEngineLevel = -1, 5

// build turns the events into a tree.
//
// Heading levels. The engine nests headings as the contents list does, -1
// \part to 5 \subparagraph, and richdoc wants 1..6. A fixed mapping cannot
// serve both an article and a book: section must be level 1 in an article,
// which is what the parent package's Parse gives it, and chapter must be level
// 1 in a book, or every book starts at level 2 with nothing above it. So the
// SHALLOWEST heading the document has becomes level 1 and the rest keep their
// distance from it — pandoc's top-level-division, read off the document
// instead of asked for. A heading that would land below 6 is clamped to 6
// (a book that reaches \subparagraph spans seven levels).
//
// An engine level outside -1..5 is first clamped into it, so the result is
// always 1..6: the clamped level is never above top, and their distance is
// at most 6.
func build(events []engine.StructureEvent) *richdoc.Document {
	d := &richdoc.Document{}
	top, seen := 0, false
	for _, ev := range events {
		if l := engineLevel(ev); ev.Kind == engine.StructHeading && (!seen || l < top) {
			top, seen = l, true
		}
	}
	var nocite []string
	for _, ev := range events {
		switch ev.Kind {
		case engine.StructHeading:
			d.Blocks = append(d.Blocks, richdoc.Heading{
				Level:   min(engineLevel(ev)-top+1, maxHeadingLevel),
				Inlines: text(ev.Text),
			})
		case engine.StructCaption:
			classes := []string{"caption"}
			if isClassName(ev.Float) {
				// The float type is the document's text (\newfloat names it,
				// \@tocentry{<any>}{…} raises it): an empty one is not a class,
				// and one with a space or a quote would read as several classes,
				// or break out of an attribute, in a writer that emits it.
				classes = append(classes, ev.Float)
			}
			d.Blocks = append(d.Blocks, richdoc.Paragraph{
				Inlines: text(ev.Text),
				Classes: classes,
			})
		case engine.StructCite:
			if ev.Nocite {
				nocite = append(nocite, ev.Keys...)
				continue
			}
			refs := make([]richdoc.Inline, 0, len(ev.Keys))
			for _, k := range ev.Keys {
				refs = append(refs, richdoc.CrossRef{Target: k, Kind: richdoc.RefCite})
			}
			d.Blocks = append(d.Blocks, richdoc.Paragraph{Inlines: refs, Classes: []string{"citation"}})
		}
		// An event kind this version does not know is skipped: the engine adds
		// kinds (paragraphs, lists, …) before this package reads them, and a
		// newer engine must not break an older reader.
	}
	if len(nocite) > 0 {
		d.Meta = map[string]string{"nocite": strings.Join(nocite, ",")}
	}
	return d
}

// engineLevel is a heading's engine level, clamped to -1..5.
func engineLevel(ev engine.StructureEvent) int {
	return max(minEngineLevel, min(ev.Level, maxEngineLevel))
}

// isClassName reports whether s can be a class: non-empty, ASCII letters,
// digits, '-' and '_' only. Every float type LaTeX and its packages declare
// (figure, table, subfigure, algorithm, lstlisting, …) is one.
func isClassName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// text is a heading's or caption's text as inlines: none for an empty one, so
// an empty caption is an empty paragraph rather than one holding "".
func text(s string) []richdoc.Inline {
	if s == "" {
		return nil
	}
	return []richdoc.Inline{richdoc.Text{Value: s}}
}
