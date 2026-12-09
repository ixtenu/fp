# AGENTS.md

This file provides guidance to AI/LLM coding agents when working with code in
this repository.

## Commands

```sh
go build -o fp .          # build
go test ./...             # run unit tests
bash tests/run.sh         # run all tests
bash tests/run.sh <name>  # run a single test (e.g. bash tests/run.sh list-nested)
```

There is no linter configured; `go vet ./...` is sufficient for static checks.

## Architecture

The entire program is a single file, `main.go`.  Processing parses all chunks
into `outputItem` values first (so `-s0` can autodetect sentence spacing across
the whole input), then renders paragraphs:

1. **`main`** reads raw stdin, detects the newline style (LF vs CRLF),
   normalizes to LF, then calls `process`.
2. **`process`** splits lines into blank runs (passed through) and non-blank
   paragraph chunks.  Within a prefixed block it also recognizes bare-prefix
   lines (e.g., `//`) as paragraph separators.  After parsing all chunks into
   `outputItem`s, it resolves autodetected sentence spacing (when `-s0` is
   active) and renders each paragraph via `renderParagraph`.
3. **`processChunk`** detects indentation, then a prefix token (via
   `detectPrefix`), then a list token (via `detectListToken`), and dispatches to
   `processTextChunk` or `processListChunk`.
4. **`processTextChunk`** collects words across all lines in the chunk, passes
   through any line that lacks the expected prefix, and emits paragraph items.
5. **`processListChunk`** iterates over lines, collecting each list item's
   words.  When it finds a line indented more deeply that starts with a list
   token, it recurses for nested lists.
6. **`renderParagraph`** calls `wrap` (greedy or Knuth–Plass), then assembles
   output lines with the appropriate `firstPrefix` / `contPrefix`.

### Key data structures

- **`word`** — a single whitespace-delimited token with its column width (via
  `go-runewidth`) and a `sentenceBreak` flag.
- **`config`** — width, sentence spaces, sentence-space fallback (the
  highest-precedence nonzero setting for `-s0` fallback and tie-breaking), tab
  stop, and aesthetic flag; populated from (in this priority) hard-coded
  defaults, user INI, project INI, env vars, and command-line flags.
- **`outputItem`** — either a literal pass-through/blank line or a parsed
  paragraph (`words`, `firstPrefix`, `contPrefix`) ready for rendering.

### Sentence spacing

`wordEndsSentence` strips trailing closing quotes and parentheses, checks for
`.?!`, then consults the `abbreviations` map (ignoring any leading opening
quotes or parentheses).  Closing characters recognized: `"`, `'`, `”` (U+201D),
`’` (U+2019), and `)`.

When `sentenceSpaces == 0`, `extractWords` calls `countSentenceSpaces` on each
parsed prose line to tally inline ASCII space counts after sentence-ending
words, and `resolveSentenceSpaces` picks the most frequent count (falling back
to `sentenceSpacesFallback` when no counts are found or on a tie).

### Wrapping

- **Greedy** (`wrapGreedy`): standard left-to-right bin-packing.
- **Knuth–Plass** (`wrapKnuthPlass`): O(n²) DP minimising Σ(slack³) over
  non-final lines; the last line carries no penalty.  A word that exceeds
  `maxWidth` alone is forced onto its own line as a fallback.

Both return a `[]int` of line-start word indices.

### Prefix detection

`detectPrefix` iterates `prefixTokens` in longest-first order (`///` before
`//`, `##` before `#`).  The `rem` token is matched case-insensitively.
Indentation before the token is stripped first and then re-prepended to the full
prefix that propagates through the rest of processing.

### Tests

Each test case in `tests/` is a `.in` file, a `.out` file (expected output), and
an optional `.flags` file (command-line arguments).  `tests/run.sh` runs them
all.  To add a test: write the `.in` and `.flags` files, run `./fp $(cat
tests/<name>.flags) < tests/<name>.in > tests/<name>.out`, verify the output
looks correct, then commit both files.

## Prose and comments

Follow these conventions in documentation and code comments:

- Use American spellings (e.g., `color`, `behavior`, `canceled`).
- Use the serial (Oxford) comma.
- Put two spaces between sentences.
- Wrap lines greedily at 80 columns, counting a tab stop every 8 columns.
  Exceptions: you may wrap early to keep an inline command intact on one line,
  and you do not need to wrap end-of-line comments that follow code, compiler
  directives, or formatted tables and code blocks.

## Commit messages

- Follow the 50/72 rule: keep the title line within a 50-column soft limit,
  separate it from the body with a blank line, and wrap the body at 72 columns.
  The 72-column limit applies only to prose; code and program output may use
  longer lines.
- Coding agents should add a `Co-Authored-By:` trailer to commit messages they
  author, using the model's own name and email address (e.g.,
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`).
