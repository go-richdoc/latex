// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

package compiled

import (
	"fmt"
	"io"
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
func Parse(src []byte, opt Options) (*richdoc.Document, error) {
	var rec recorder
	if err := compile(src, engine.Options{Lenient: !opt.Strict, Structure: &rec}); err != nil {
		return nil, fmt.Errorf("compiled: the engine did not compile the document: %w", err)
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
// for its events only: the PDF goes nowhere. There is no exported entry point
// that compiles without rendering, and NewDocument loads Plain TeX rather than
// LaTeX, so this is the cheapest public route to a LaTeX document's structure.
var compile = func(src []byte, opt engine.Options) error {
	_, err := engine.CompileToPDF(src, opt, io.Discard)
	return err
}

// richdoc's heading levels run 1..6, as HTML's do.
const maxHeadingLevel = 6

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
func build(events []engine.StructureEvent) *richdoc.Document {
	d := &richdoc.Document{}
	top, seen := 0, false
	for _, ev := range events {
		if ev.Kind == engine.StructHeading && (!seen || ev.Level < top) {
			top, seen = ev.Level, true
		}
	}
	var nocite []string
	for _, ev := range events {
		switch ev.Kind {
		case engine.StructHeading:
			d.Blocks = append(d.Blocks, richdoc.Heading{
				Level:   min(ev.Level-top+1, maxHeadingLevel),
				Inlines: text(ev.Text),
			})
		case engine.StructCaption:
			d.Blocks = append(d.Blocks, richdoc.Paragraph{
				Inlines: text(ev.Text),
				Classes: []string{"caption", ev.Float},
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

// text is a heading's or caption's text as inlines: none for an empty one, so
// an empty caption is an empty paragraph rather than one holding "".
func text(s string) []richdoc.Inline {
	if s == "" {
		return nil
	}
	return []richdoc.Inline{richdoc.Text{Value: s}}
}
