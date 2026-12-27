# latex

A **LaTeX ⇄ [richdoc](https://github.com/go-richdoc/richdoc)** converter, written
in pure Go (CGO-free, including `GOOS=js`).

`latex` parses a practical subset of LaTeX into the neutral `richdoc` document
model, and emits a minimal, compilable LaTeX article from a `richdoc.Document`.
The two directions are designed as a faithful round-trip.

```go
d, err := latex.Parse(src)   // LaTeX subset -> *richdoc.Document
out, err := latex.Write(d)   // *richdoc.Document -> compilable LaTeX article
```

## API

```go
func Parse(src []byte) (*richdoc.Document, error)
func ParseWithLimits(src []byte, lim Limits) (*richdoc.Document, error)  // v0.8.0+
func Write(d *richdoc.Document) ([]byte, error)

// package latex/compiled: the structure the engine raised, after expansion
func compiled.Parse(ctx context.Context, src []byte, opt compiled.Options) (*richdoc.Document, error)
```

`Parse` reads only the body of the `document` environment when one is present
(the preamble is mined for metadata); a bare fragment with no `document`
environment is parsed whole. Anything the model has no node for is preserved
verbatim through `RawInline`/`RawBlock` with `Format: "latex"`, so nothing is
lost. `Write` loads only the packages the document needs and escapes LaTeX
specials in text.

## Construct mapping

The supported subset maps to `richdoc` as follows (both directions):

| LaTeX | richdoc |
| --- | --- |
| `\section` / `\subsection` / `\subsubsection` / `\paragraph` / `\subparagraph` | `Heading` (level 1–5) |
| blank-line-separated text | `Paragraph` |
| `\textbf{}` | `Strong` |
| `\textit{}`, `\emph{}` | `Emph` |
| `\texttt{}` | `Code` (inline) |
| `\sout{}` (ulem) | `Strikethrough` |
| `\\`, `\newline` | `LineBreak` |
| `itemize` / `enumerate` (`\item`) | `List` (ordered for `enumerate`) |
| `verbatim` / `lstlisting` | `CodeBlock` (`lstlisting[language=…]` sets the language) |
| `quote` / `quotation` | `BlockQuote` |
| `tabular` | `Table` (`&` cells, `\\` rows, `l\|c\|r` spec → alignment, `\hline` dropped) |
| `table` float | the `Table` inside it, with `\caption` as `Table.Caption` |
| `\href{url}{text}`, `\url{}` | `Link` |
| `\includegraphics[…]{path}` | `Image`, with graphicx's `width`, `height` and `scale` keys (see below) |
| `\footnote{…}` | `Footnote` (inline arg wrapped in one `Paragraph`) |
| `\label{id}` | `Anchor` (point target); hoisted onto `Heading.ID` right after a `\section…` |
| `\ref{id}`, `\eqref{id}` | `CrossRef` (`RefLabel`) |
| `\cite{key}` | `CrossRef` (`RefCite`) |
| `$…$`, `\(…\)` | `Math` (inline) |
| `\[…\]`, `equation`, `align`, … | `MathBlock` |
| `\hrulefill`, `\rule…` | `ThematicBreak` |
| `\documentclass`, `\title`, `\author`, `\date` | `Document.Meta` |
| `\maketitle` | dropped (title comes from `Meta`) |
| unknown command / environment | `RawInline` / `RawBlock` (`Format: "latex"`) |

`Write` emits `\documentclass{article}` plus only the packages in use
(`fontenc`, `graphicx`, `hyperref`, `amsmath`, `ulem`, `listings`), maps
`Meta` title/author/date onto `\title`/`\author`/`\maketitle`, and renders each
block and inline node back to LaTeX.

Two mappings normalise on the way back to LaTeX. A `\section…` (any level)
immediately followed by `\label{id}` (only whitespace or comments between) is
folded into a single `Heading` with that `ID`, and `Write` re-emits the
`\label` right after the section command — so the pair round-trips as one
`Heading`. Both `\ref` and `\eqref` parse to a `CrossRef` of kind `RefLabel`,
and `Write` always emits `\ref`; an `\eqref` source therefore round-trips as
`\ref` (a benign normalisation, since both denote the same labelled reference).
`\footnote`, `\label`, `\ref` and `\cite` are all core LaTeX, so the emitted
output typesets with no extra package. A `\label` that does not immediately
follow a heading stays a point `Anchor` in the inline stream. Only genuinely
unrecognised commands and environments still fall back to `RawInline` /
`RawBlock`.

An inline `RawInline` with `Format: "latex"` is written with a trailing
newline, since adjacent inline nodes are concatenated with no separator of
their own: raw content ending in a bare control word (e.g. `\bfseries`, no
argument or trailing space) run directly into the next inline's text would
otherwise be swallowed into the same, now-undefined, control sequence name
and fail to compile — a real, previously-latent bug, since nothing produced
an inline `RawInline` end-to-end until `go-richdoc/rst` gained a role
registry (v0.16.0). TeX treats the inserted newline as ordinary whitespace,
which a control word silently consumes, so this is invisible in the typeset
output; the one cosmetic cost is that re-`Parse`-ing such output can pick up
one extra leading space on whatever inline immediately followed the raw
content in source that had none of its own — round-trip-exact whenever the
author's own markup already had a separating space there, which is the
common case. `RawBlock` needs no equivalent since `Write` always joins
blocks (and list items) with at least one newline already.

## Parsing

`richdoc` is a document model with no parser. `latex` ships its own focused,
well-tested LaTeX-subset parser (no full TeX macro expander, no non-Go
dependency): it reads the source as written, in microseconds, and keeps what it
does not know as raw LaTeX. The go-tex engine is used to **prove** the
round-trip: a test compiles `Write`'s output with the engine and asserts it
typesets.

A document that builds its structure through its own macros — a `\mysec`
defined as `\section`, a class that redefines sectioning — is out of reach of a
reader that does not run the document. For that, `latex/compiled` (below) asks
the engine itself.

## ⛔ The nesting limit, and why the cost of nesting is not linear

An environment's body is found by scanning forward to its matching `\end`
(`matchEnvBody`) and then **parsed** — so the innermost text is scanned once
per enclosing level. That is O(n × depth), and it is measurable:

| document | size | time |
|---|---|---|
| 2000 nested `\begin{itemize}` | 68 KB | **2.9 s** |
| the SAME 68 KB flat, 2000 siblings | 70 KB | **2 ms** |
| 68 KB of plain text | 68 KB | 2 ms |

Same bytes, same construct count, **1450× the time**: the cost is the nesting.
And the curve is superlinear — 250 levels took 157 ms, 500 took 298 ms, 1000
took 1.0 s, 2000 took 6.5 s — so a half-megabyte document would have held a
CPU for half an hour. Any service parsing LaTeX it did not write was exposed to
that, and this package had **no limits at all**.

`Limits{MaxDepth}` bounds it, and **the default is picked from a measurement
rather than a taste**. `depthprobe` (beside the corpus) walked the **97,689
real `.tex` files** on the machine this was written on and counted
`\begin`/`\end` nesting:

| nesting depth | files |
|---|---|
| ≤ 4 | 92,729 |
| ≤ 8 | 4,878 |
| ≤ 16 | 78 |
| ≤ 32 | 3 |
| ≤ 64 | **1** |

The deepest real document in a 17 GB corpus nests **64**, and the next deepest
is 26. The default of **256** clears the real maximum four times over, is the
same value `go-richdoc/html` uses so the family stays consistent, and refuses
the 2000-level attack in 300 ms with an error that names the limit. Zero means
the default; a **negative** value means no limit, the convention
`go-richdoc/rst`'s `LineLengthLimit` already uses.

There is deliberately no `MaxNodes` here, though the `html` and `epub` readers
have one: the defect measured was depth, and a bound nothing has asked for is
a bound nobody can tune.

The deepest real document — 259 KB, 64 levels — parses in **9 ms**, and that
is the control the default is chosen against. The other control is that flat
document: the limit must count depth, not size or construct count.

## This parser is fuzzed, and it is the one that needed it most

Every other reader in the family delegates its tokenising — goldmark,
`x/net/html`, `encoding/xml`, `archive/zip` — while this one is a hand-written
recursive parser over runes, with its own cursor, its own brace matching and
its own environment stack. `FuzzParse` (v0.8.0) asserts no panic, a document OR
an error and never neither, determinism (the `meta` map is threaded through
every sub-parser), and that the **tree depth** respects `MaxDepth`, which is
how a limit counted in the wrong place would show. Seeded with what this parser
answers with an error rather than a panic: an unclosed environment, an
unbalanced brace, unterminated math, a stray `\end`, `\begin{}`.

1.16M executions over 324 interesting inputs found nothing.

## A cell that holds blocks (richdoc v0.5.0)

A LaTeX cell can hold a list, a verbatim block or several paragraphs, and
`richdoc.Cell` can now carry that: `Blocks` holds the real content and `Inlines`
the flattened view a consumer that predates the field still reads. This converter
writes and reads both.

What makes it legal is the COLUMN SPEC, not the cell. An `l` column is a single
line, and a list inside one is an error — compiled with tectonic, the same table
with `ll` fails at the itemize:

```
! LaTeX Error: Something's wrong--perhaps a missing \item.
```

and with a `p` column it produces a PDF. So a column holding block content is
written as `p{\dimexpr\linewidth/<ncols>-2\tabcolsep\relax}` — an equal share of
the line, minus the padding LaTeX puts on both sides of every cell.

The reference answers the same question the same way. Asked for the LaTeX of a grid
table whose cell holds a bullet list, docutils emits

```latex
\begin{longtable*}{|p{0.051\DUtablewidth}|p{0.179\DUtablewidth}|}
a & \begin{itemize}\item one \item two\end{itemize} \\
```

a `p` column with the itemize **directly inside it**, no parbox and no minipage.
Its widths come from the colspecs docutils' own parser computes, which this model
does not carry, so an equal share is the honest default.

A table with only inline cells keeps the `ll…` spec it always had, which
`TestAPlainTableKeepsItsLColumns` holds.

### Where a caption goes

`\caption` outside a float is an error, so a captioned table is wrapped in the
`table` environment with the caption after the tabular, and the parse side reads
that float back into `Table.Caption`. A table without a caption gets no float.

## The graphicx keys

`\includegraphics`'s option list used to be read and **discarded**: `richdoc.Image`
had no field for any of it, so every `width`, `height` and `scale` a LaTeX author
wrote was lost on the way in, and a bare `\includegraphics` came out. Since
richdoc v0.4.0 the three keys richdoc can hold survive the trip.

The **unit travels with the length**, because that is what a length is in TeX:
`5cm` and `0.5\linewidth` are both legal and mean different things, and a
converter that dropped the unit would have to invent one.

`scale` is the one conversion. graphicx's `scale` is a **factor** (`scale=0.5`)
and `richdoc.Scale` is a **percentage**, matching reST's `:scale: 50` — docutils'
own latex2e writer makes exactly that translation in the other direction. Keeping
the model on the percentage means one converter does the arithmetic instead of
every reader of the model guessing which convention it holds.

The keys are written back in latex2e's own order (height, scale, width), so output
from this package and from [go-docutils/docutils](https://github.com/go-docutils/docutils)
reads the same way. A `scale` this package cannot read as a number — graphicx
accepts an expression where a factor is expected — leaves `Scale` alone rather than
setting it to 0 percent, which would be indistinguishable from "not given".

Not carried: `angle`, `trim`, `clip`, `viewport` and the rest of graphicx's keys,
and the `\noindent\makebox` wrappers docutils emits for `:align:` — richdoc has
`Image.Align`, but recognising those wrappers on the way in is a separate piece of
work from reading a key list.

## Toolchain

Requires **Go 1.27.2**, which is the version the CI workflow pins. The two were out of
step — the module asked for 1.26.4 while CI already ran 1.27.1 — and that difference
decides two things a reader of this repository should not have to guess: 1.27 counts
statements more finely, so a coverage figure from an older toolchain is an upper bound
rather than a measurement, and its `gofmt` reindents a composite literal inside a
multi-value return, which an older local `gofmt` reports as clean. Both were checked
with 1.27.1 here: coverage is unchanged at 100%, and the tree needs no reformatting.

## License

BSD-3-Clause. Copyright (c) the go-richdoc authors.

## From a compiled document

`latex/compiled` reads a document the way LaTeX does, by running it:

```go
doc, err := compiled.Parse(ctx, src, compiled.Options{})   // LaTeX -> *richdoc.Document
```

It compiles the source with [go-tex/engine](https://github.com/go-tex/engine)
and keeps the structure the engine raised through its `StructureSink`
([go-tex/engine#1059](https://github.com/go-tex/engine/pull/1059)) on the final
pass, after every macro was expanded. A heading reached through the document's
own macro is therefore a heading, where `latex.Parse` keeps `\mysec` as raw
LaTeX.

| Engine event | richdoc |
| --- | --- |
| numbered heading, `\addcontentsline{toc}` | `Heading`, the shallowest level in the document at 1 (`\section` in an article, `\chapter` in a book), deeper levels capped at 6 |
| `\caption` | `Paragraph` with classes `caption` and the float (`figure`, `table`) |
| `\cite{a,b}` | `Paragraph` with class `citation`, one `CrossRef` (`RefCite`) per key |
| `\nocite{a,b}` | `Meta["nocite"]`, the keys joined by commas |

What it reads is what the engine raises today: headings, captions and
citations. Heading and caption numbers are not carried (`richdoc.Heading` has no
field for one), and an unnumbered `\section*` appears only when the class lists
it in the table of contents. Body text, lists, emphasis and maths come in later
event families.

A heading's or caption's text is the one the contents list and the PDF bookmark
carry: `\section[Short]{The Long Title}` gives "Short" (so does
`\caption[Short]{…}`), and `\section{Intro \cite{k}}` gives "Intro k" plus a
citation paragraph. `latex.Parse` keeps the long title. A float type that is
not a plain name (letters, digits, `-`, `_`) is left out of the caption's
classes. A document that typesets nothing — an empty body, only `\nocite` —
gives an empty tree (with its `Meta["nocite"]`), not an error.

`Options.Strict` refuses a document the engine would otherwise compile
leniently, skipping what it cannot run (an undefined command, say). The default
is lenient, like the engine's own.

A compilation the engine had to stop — an expansion that never ends
(`\def\a{\a}\a`, stopped by the engine's Heavy step ceilings), or its page
limit — is an error, not a partial tree: what came after the stop is missing,
and a tree of the rest would pass for the whole document. A group left open or
a skipped construct costs only that construct.

The ceilings count work, not time, and a hostile document can take tens of
seconds to reach one. The context bounds the time: once it is done, expansion
stops at the engine's next poll and `Parse` returns an error that wraps
`ctx.Err()`. **A service that compiles documents it did not write must pass a
context with a deadline.** The engine polls it during macro expansion; line
breaking and rendering, once begun, run to their end (both work only on what
expansion built, which the paragraph and page limits bound). A deadline bounds
time, not memory: an expansion loop can grow the heap by hundreds of megabytes
a second until it expires
([go-tex/engine#1121](https://github.com/go-tex/engine/issues/1121)), so bound
the process's memory too (`GOMEMLIMIT` and an operating-system limit), or
compile in a process of its own.

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
doc, err := compiled.Parse(ctx, src, compiled.Options{})
```

**Compiling a document you did not write runs it.** The engine reads `\input`,
`\include`, `\usepackage`, `\documentclass`, `\bibliography` and `\openin`
only under the working directory, `TEXINPUTS` and `GOTEX_TEXMF`
([go-tex/engine#551](https://github.com/go-tex/engine/issues/551));
`GOTEX_READ_ANY=1` lifts that limit and must never be set in a service.
`\font` and `\includegraphics` are not limited: they put nothing of a non-font,
non-image file on the page, but their error tells whether a path exists. The
limit compares path names and follows symbolic links, so a service should run
`Parse` in a directory holding only the upload, with no links.

**The price is a whole compilation.** On a small article, single core
(EPYC 7702, 2026-12-27):

| reader | time | allocations |
| --- | --- | --- |
| `compiled.Parse` | 31 ms | 72 463 |
| `latex.Parse` | 7.7 µs | 96 |

The engine has no entry point that stops before rendering, so the pages are
rendered (as SVG, which unlike a PDF may have none) and thrown away. Against
the PDF route it replaced, measured interleaved on the same core, SVG is about
7 % faster (31 ms against 33 ms) and allocates 0.47 MB less per call, but makes
4 062 more allocations (+6 %); an engine entry point that stops after
typesetting would remove both. It is a separate package for the same reason as
`latex/pdf`: importing `latex` does not link the engine.

## To a PDF

`latex/pdf` typesets a document rather than writing source for one:

```go
data, err := pdf.Write(doc, pdf.Options{})   // *richdoc.Document -> PDF bytes
```

It typesets nothing itself. The document goes out as LaTeX through `Write` above
and is compiled by [go-tex/engine](https://github.com/go-tex/engine), a pure-Go
TeX engine that runs the genuine LaTeX classes — so what comes back is a page
TeX laid out, with TeX's line breaking, rather than an approximation of one.

That composition worked before the package existed; what was missing was
somewhere to put it. Every converter in this organisation reaches `richdoc`, so
every one of them now reaches a PDF.

**It is a package rather than a module, and not part of this one.** The engine
is a six-megabyte TeX implementation. This module already names it, but only
from a test — checking that the LaTeX it emits actually typesets — so importing
`latex` does not link it. Putting `Write` beside the LaTeX writer would link it
into every consumer that only wanted LaTeX text. A separate module would avoid
that and bring another repository, another set of shared defaults and another
release to keep in step, for thirty-five lines composing two libraries. Go links
by package, so a package here costs neither.

What survives the whole way, read back out of the finished PDF with `pdftotext`
rather than trusted: headings, emphasis, bold, bulleted and numbered lists,
inline and block code, a quotation, a table, a link, a rule and accented text.

⛔ **`pdftotext` proves the words arrive, not the face they arrive in**, and
those are different questions. The face is read off the PDF's own `/BaseFont`
entries instead, one cause per document, and as of engine v0.271.0 the answer
is split:

| markup | face embedded |
|---|---|
| plain | `Lora-Regular` |
| `\emph` / `Emph` | `Lora-Italic` |
| `\textbf` / `Strong` | `Lora-Regular` — **not bold** |

So emphasis now reaches a reader as a genuine italic, and **bold does not**: it
is set in the roman, with nothing raised anywhere. This package supplies all
three faces (`Font`, `BoldFont`, `ItalicFont`, each a distinct and non-empty
font), so the remaining half is upstream — [go-tex/engine#590](https://github.com/go-tex/engine/issues/590).

It is deliberately not worked around here. A synthetic bold drawn in this
package would mask the day the engine honours `BoldFont`, so instead
`TestBoldStillComesBackRoman` asserts that no bold face is embedded today and
fails on the day that changes, which is the day to delete it.
