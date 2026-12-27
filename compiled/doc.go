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
// A heading's and a caption's TEXT is the one the contents list and the PDF
// bookmark carry, which is what the engine records: the short form where the
// document gives one (\section[Short]{The Long Title} is "Short", as is
// \caption[Short]{…}), and the argument flattened to plain text otherwise, so a
// citation inside a heading (\section{Intro \cite{k}}) leaves its key in the
// text ("Intro k") as well as raising a citation of its own. The parent
// package's Parse keeps the long title.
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
// # A document that stops early is an error
//
// The engine bounds every compilation: Parse asks for its Heavy step ceilings
// (engine.StepLimitHeavy, engine.NoProgressLimitHeavy), so an expansion that
// never ends (\def\a{\a}\a) is stopped instead of hanging. Those ceilings count
// work, not time: how long a document takes to reach one depends on what each
// step costs, and a hostile one can take tens of seconds. Parse's context is the
// bound in time. A compilation stopped by a ceiling, or at the engine's page limit,
// has lost everything after the stop, and a tree of what came before would
// pass for the whole document: Parse returns an error instead. Losses the
// engine recovers from — a group left open, an argument that ran away, a
// skipped construct — cost only that construct, and the tree is returned.
//
// # Compiling a document you did not write
//
// A LaTeX document is a program, and compiling one runs it. What it may read is
// the engine's policy (go-tex/engine#551), the same as TeX Live's
// openin_any=p:
//
//   - \input, \include, \usepackage, \documentclass, \bibliography and \openin
//     read only under the working directory and the TEXINPUTS and GOTEX_TEXMF
//     entries; a path outside them is refused as if it did not exist.
//     GOTEX_READ_ANY=1 lifts that limit for the whole process: never set it
//     in a service that compiles documents it did not write.
//   - \font and \includegraphics are NOT limited: they decode their file as a
//     font or an image, so a file that is neither puts nothing on the page, but
//     the shape of the error still tells whether a path EXISTS.
//
// The limit compares path names and does not resolve symbolic links, so a link
// under the working directory that points outside it is followed. A service
// that parses uploaded LaTeX should therefore run Parse in a working directory
// holding nothing but the upload, with no links, and pass Parse a context with
// a deadline: it is the only bound on how long an input that loops can run.
// The deadline is polled during macro expansion; line breaking and rendering,
// once begun, run to their end.
//
// A deadline bounds time, not memory: an expansion loop can grow the heap by
// hundreds of megabytes a second before it expires (go-tex/engine#1121). A
// service should also bound the process's memory (GOMEMLIMIT and an
// operating-system limit), or compile in a process of its own.
//
// # Why a package rather than part of the parent
//
// For the reason latex/pdf gives: the engine is a six-megabyte TeX
// implementation, and Go links by package. Importing latex does not link it;
// importing this package does.
package compiled
