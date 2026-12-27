// Copyright (c) the go-richdoc authors.
// SPDX-License-Identifier: BSD-3-Clause

// Package compiled reads a LaTeX document into a richdoc tree by COMPILING it,
// rather than by parsing its source.
//
// The parent package parses a subset of LaTeX itself, and a subset parser sees
// only what the source names: a heading a document reaches through its own
// macro (\newcommand\mysec[1]{\section{#1}}) is, to it, an unknown command. This
// package hands the document to go-tex/engine, a pure-Go TeX engine that runs
// the genuine LaTeX classes, and builds the tree from the structural events the
// engine raises while it typesets (engine.StructureSink). What arrives is what
// TeX really ran: the macro's heading is a heading, with its accents resolved.
//
// The NUMBER the class gave a heading or a caption is not carried:
// [richdoc.Heading] has no field for one, and a writer numbers headings itself.
// Writing "2.1" into the heading's text would print it twice.
//
// # What this version reads
//
// The engine raises three kinds of event today, and the tree carries exactly
// those, in document order:
//
//   - a heading becomes a [richdoc.Heading];
//   - a float's caption becomes a [richdoc.Paragraph] with the classes
//     "caption" and the float's type ("figure", "table", …);
//   - a citation becomes a paragraph of its own, class "citation", holding one
//     [richdoc.CrossRef] of kind [richdoc.RefCite] per key; keys given only to
//     \nocite go to Document.Meta["nocite"] instead, since nothing of them is
//     typeset.
//
// Paragraph text, lists, emphasis, maths, labels and references are not events
// yet, so they are not in the tree: this is a document's skeleton, not its
// prose. Each later event the engine gains is a later version here.
//
// # Why a package rather than part of the parent
//
// For the reason latex/pdf gives: the engine is a six-megabyte TeX
// implementation, and Go links by package. Importing latex does not link it;
// importing this package does.
package compiled
