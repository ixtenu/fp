package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// ---- configuration ----------------------------------------------------------

type config struct {
	maxWidth               int
	sentenceSpaces         int
	sentenceSpacesFallback int
	tabStop                int
	aesthetic              bool
}

func (c *config) setSentenceSpaces(n int) {
	c.sentenceSpaces = n
	if n > 0 {
		c.sentenceSpacesFallback = n
	}
}

type sentenceSpacesFlag struct {
	cfg *config
}

func (f sentenceSpacesFlag) String() string {
	if f.cfg == nil {
		return ""
	}
	return strconv.Itoa(f.cfg.sentenceSpaces)
}

func (f sentenceSpacesFlag) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	f.cfg.setSentenceSpaces(n)
	return nil
}

var abbreviations = map[string]bool{
	// Honorifics, civic, and military titles.
	"Mr.": true, "Ms.": true, "Mrs.": true, "Dr.": true, "Prof.": true,
	"Rev.": true, "Sen.": true, "Rep.": true, "Gov.": true, "Pres.": true,
	"Hon.": true, "Gen.": true, "Col.": true, "Lt.": true, "Sgt.": true,
	"Capt.": true, "Maj.": true, "Adm.": true, "Cmdr.": true,
	// Geographic prefixes.
	"St.": true, "Mt.": true, "Ft.": true,
	// Scholarly and discourse abbreviations.
	"vs.": true, "Vs.": true, "approx.": true, "Approx.": true,
	"e.g.": true, "E.g.": true, "i.e.": true, "I.e.": true,
	"viz.": true, "Viz.": true, "cf.": true, "Cf.": true,
	"ca.": true, "esp.": true, "incl.": true, "excl.": true,
	// Document and technical references.
	"fig.": true, "Fig.": true, "vol.": true, "Vol.": true,
	"pp.": true, "Ch.": true, "chap.": true, "Chap.": true,
	"Sec.": true, "sect.": true, "Sect.": true,
	"eq.": true, "Eq.": true, "para.": true, "Para.": true,
	"est.": true, "Est.": true, "ver.": true, "Ver.": true,
}

// prefixTokens in longest-first order so longest match wins.
var prefixTokens = []string{"///", "//", "--", "##", "rem", ">", "#", "%", "!", "*"}

var numberedRe = regexp.MustCompile(`^[0-9]+\. `)

func parseConfig(args []string) config {
	// 1. Hard-coded defaults.
	cfg := config{
		maxWidth:               80,
		sentenceSpaces:         2,
		sentenceSpacesFallback: 2,
		tabStop:                8,
		aesthetic:              false,
	}

	// 2. INI file (~/.config/fp/fp.ini).
	loadIni(&cfg)

	// 3. Project INI file (.fp.ini, searched upward from CWD).
	loadProjectIni(&cfg)

	// 4. Environment variables.
	if v := os.Getenv("FP_LINE_WIDTH"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.maxWidth = n
		}
	}
	if v := os.Getenv("FP_SENTENCE_SPACES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.setSentenceSpaces(n)
		}
	}
	if v := os.Getenv("FP_TAB_STOP"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.tabStop = n
		}
	}
	if v := os.Getenv("FP_AESTHETIC_WRAP"); v != "" {
		switch strings.ToLower(v) {
		case "true", "1", "yes", "on":
			cfg.aesthetic = true
		case "false", "0", "no", "off":
			cfg.aesthetic = false
		}
	}

	// 5. Command-line flags.
	// Pre-process args: expand -wN, -sN, and -tN into -w=N, -s=N, and -t=N
	// so that the standard flag package can parse them.
	expanded := make([]string, 0, len(args))
	for _, a := range args {
		if len(a) > 2 && a[0] == '-' && (a[1] == 'w' || a[1] == 's' || a[1] == 't') && a[2] != '=' {
			expanded = append(expanded, "-"+string(a[1])+"="+a[2:])
		} else {
			expanded = append(expanded, a)
		}
	}
	fs := flag.NewFlagSet("fp", flag.ExitOnError)
	w := fs.Int("w", cfg.maxWidth, "max line width")
	fs.Var(sentenceSpacesFlag{cfg: &cfg}, "s", "spaces after sentence end (0 to autodetect)")
	t := fs.Int("t", cfg.tabStop, "tab stop interval")
	a := fs.Bool("a", cfg.aesthetic, "aesthetic wrap (use -a=false to disable)")
	fs.Parse(expanded) //nolint:errcheck // ExitOnError handles it
	cfg.maxWidth = *w
	cfg.tabStop = *t
	cfg.aesthetic = *a
	return cfg
}

// loadIni reads $XDG_CONFIG_HOME/fp/fp.ini (or ~/.config/fp/fp.ini if
// XDG_CONFIG_HOME is unset) and applies any recognised settings to cfg.
func loadIni(cfg *config) {
	var configDir string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		configDir = xdg
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		configDir = filepath.Join(home, ".config")
	}
	parseIniFile(filepath.Join(configDir, "fp", "fp.ini"), cfg)
}

// loadProjectIni walks up from the current working directory looking for a
// .fp.ini file and applies the first one found to cfg.
func loadProjectIni(cfg *config) {
	dir, err := os.Getwd()
	if err != nil {
		return
	}
	for {
		path := filepath.Join(dir, ".fp.ini")
		if _, err := os.Stat(path); err == nil {
			parseIniFile(path, cfg)
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return // reached filesystem root
		}
		dir = parent
	}
}

// parseIniFile reads an INI file at path and applies recognised settings to
// cfg.  If the file does not exist, is unreadable, or contains invalid content,
// cfg is left unchanged.
func parseIniFile(path string, cfg *config) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}

	tmp := *cfg // parse into a copy; only commit if the whole file is valid
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || line[0] == '#' || line[0] == ';' || line[0] == '[' {
			continue // blank lines, comments, section headers: skip
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			return // not a key=value line: file is invalid, abort
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		switch key {
		case "line_width":
			n, err := strconv.Atoi(val)
			if err != nil {
				return
			}
			tmp.maxWidth = n
		case "sentence_spaces":
			n, err := strconv.Atoi(val)
			if err != nil {
				return
			}
			tmp.setSentenceSpaces(n)
		case "tab_stop":
			n, err := strconv.Atoi(val)
			if err != nil {
				return
			}
			tmp.tabStop = n
		case "aesthetic_wrap":
			switch strings.ToLower(val) {
			case "true", "1", "yes", "on":
				tmp.aesthetic = true
			case "false", "0", "no", "off":
				tmp.aesthetic = false
			default:
				return
			}
		default:
			// Unknown keys are silently ignored (forward-compatible).
		}
	}
	*cfg = tmp
}

// ---- column width -----------------------------------------------------------

// colWidth returns the display column width of s, expanding tabs using the
// given tab stop interval.
func colWidth(s string, tabStop int) int {
	col := 0
	for _, r := range s {
		if r == '\t' {
			col = (col/tabStop + 1) * tabStop
		} else {
			col += runewidth.RuneWidth(r)
		}
	}
	return col
}

// ---- prefix detection -------------------------------------------------------

// detectPrefix returns (prefixWithTrailingSpace, restOfLine).
// If no prefix is found both values equal ("", line).
func detectPrefix(line string) (string, string) {
	for _, tok := range prefixTokens {
		var candidate string
		if strings.EqualFold(tok, "rem") {
			if len(line) >= 4 && strings.EqualFold(line[:3], "rem") && line[3] == ' ' {
				candidate = line[:4]
			}
		} else {
			candidate = tok + " "
		}
		if candidate != "" && strings.HasPrefix(line, candidate) {
			return candidate, line[len(candidate):]
		}
	}
	return "", line
}

// stripPrefix removes the expected prefix from line.
// Returns (stripped, true) if the prefix was present, or ("", false) if not.
func stripPrefix(line, prefix string) (string, bool) {
	if prefix == "" {
		return line, true
	}
	// Also accept the bare prefix token (without trailing space) for paragraph breaks.
	tok := strings.TrimRight(prefix, " ")
	if strings.TrimRight(line, " \t") == tok {
		return "", true // blank prefixed line
	}
	if strings.HasPrefix(line, prefix) {
		return line[len(prefix):], true
	}
	return line, false
}

// ---- list token detection ---------------------------------------------------

// detectListToken returns (token+space, rest) or ("", line).
func detectListToken(s string) (string, string) {
	for _, tok := range []string{"- ", "+ ", "#. "} {
		if strings.HasPrefix(s, tok) {
			return tok, s[len(tok):]
		}
	}
	if loc := numberedRe.FindStringIndex(s); loc != nil {
		tok := s[:loc[1]]
		return tok, s[loc[1]:]
	}
	return "", s
}

// ---- word / sentence handling -----------------------------------------------

type word struct {
	text          string
	width         int
	sentenceBreak bool // true if a sentence ends after this word
}

// openDelim returns true if r is an opening quotation mark or parenthesis.
func openDelim(r rune) bool {
	return r == '"' || r == '\'' || r == '\u201C' || r == '\u2018' || r == '('
}

// closeDelim returns true if r is a closing quotation mark or parenthesis that
// may follow a sentence-ending character.
func closeDelim(r rune) bool {
	return r == '"' || r == '\'' || r == '\u201D' || r == '\u2019' || r == ')'
}

// sentenceEndChar returns true if r ends a sentence (.?!).
func sentenceEndChar(r rune) bool {
	return r == '.' || r == '?' || r == '!'
}

// wordEndsSentence decides whether this word ends a sentence.
func wordEndsSentence(w string) bool {
	if len(w) == 0 {
		return false
	}
	// Strip trailing closing quotes and parentheses to inspect the
	// sentence-end character.
	base := w
	for len(base) > 0 {
		r, size := lastRune(base)
		if closeDelim(r) {
			base = base[:len(base)-size]
		} else {
			break
		}
	}
	if len(base) == 0 {
		return false
	}
	r, _ := lastRune(base)
	if !sentenceEndChar(r) {
		return false
	}
	// Check abbreviations (case-sensitive), ignoring any leading opening
	// quotes or parentheses (e.g., "(approx.)" or "(e.g.").
	abbrev := base
	for len(abbrev) > 0 {
		r, size := utf8.DecodeRuneInString(abbrev)
		if openDelim(r) {
			abbrev = abbrev[size:]
		} else {
			break
		}
	}
	if abbreviations[abbrev] {
		return false
	}
	return true
}

func lastRune(s string) (rune, int) {
	r, size := utf8.DecodeLastRuneInString(s)
	return r, size
}

// countSentenceSpaces scans a line of prose text and tallies the number of
// ASCII spaces following each sentence-ending word that is followed by another
// word on the same line.
func countSentenceSpaces(text string, counts map[int]int) {
	i := 0
	n := len(text)
	// Skip leading whitespace.
	for i < n {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	for i < n {
		// Read one non-whitespace token.
		wStart := i
		for i < n {
			r, size := utf8.DecodeRuneInString(text[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += size
		}
		w := text[wStart:i]

		// Read the following whitespace run.
		wsStart := i
		onlySpaces := true
		for i < n {
			r, size := utf8.DecodeRuneInString(text[i:])
			if !unicode.IsSpace(r) {
				break
			}
			if r != ' ' {
				onlySpaces = false
			}
			i += size
		}
		// Only count gaps followed by another word on the same line
		// that consist solely of ASCII spaces.
		if i < n && onlySpaces && wordEndsSentence(w) {
			counts[i-wsStart]++
		}
	}
}

// resolveSentenceSpaces chooses the most frequent sentence spacing count from
// counts.  If counts is empty or there is a tie for the highest frequency, it
// returns fallback.
func resolveSentenceSpaces(counts map[int]int, fallback int) int {
	bestSpaces := fallback
	bestCount := 0
	tied := false
	for spaces, count := range counts {
		if count > bestCount {
			bestSpaces = spaces
			bestCount = count
			tied = false
		} else if count == bestCount {
			tied = true
		}
	}
	if bestCount == 0 || tied {
		return fallback
	}
	return bestSpaces
}

// extractWords splits text into words, preserving sentence-break information.
// If counts is non-nil, it also tallies inter-sentence space counts on this
// line for sentence spacing autodetection.
func extractWords(text string, tabStop int, counts map[int]int) []word {
	if counts != nil {
		countSentenceSpaces(text, counts)
	}
	raw := strings.Fields(text)
	words := make([]word, len(raw))
	for i, w := range raw {
		words[i] = word{
			text:          w,
			width:         colWidth(w, tabStop),
			sentenceBreak: wordEndsSentence(w),
		}
	}
	return words
}

// spaceAfter returns the number of spaces to insert after words[i].
func spaceAfter(words []word, i, sentenceSpaces int) int {
	if words[i].sentenceBreak && sentenceSpaces > 1 {
		return sentenceSpaces
	}
	return 1
}

// ---- line wrapping ----------------------------------------------------------

func joinWords(words []word, start, end, sentenceSpaces int) string {
	if start >= end {
		return ""
	}
	var b strings.Builder
	b.WriteString(words[start].text)
	for i := start + 1; i < end; i++ {
		sp := spaceAfter(words, i-1, sentenceSpaces)
		for range sp {
			b.WriteByte(' ')
		}
		b.WriteString(words[i].text)
	}
	return b.String()
}

// wrapGreedy returns line break indices: each element is the start index of a line.
func wrapGreedy(words []word, maxWidth, sentenceSpaces int) []int {
	if len(words) == 0 {
		return nil
	}
	starts := []int{0}
	lineW := words[0].width
	for i := 1; i < len(words); i++ {
		sp := spaceAfter(words, i-1, sentenceSpaces)
		needed := lineW + sp + words[i].width
		if needed > maxWidth {
			starts = append(starts, i)
			lineW = words[i].width
		} else {
			lineW = needed
		}
	}
	return starts
}

// wrapKnuthPlass returns line-start indices using the Knuth-Plass algorithm
// (without hyphenation). Badness = (slack)^3 per line; last line free.
func wrapKnuthPlass(words []word, maxWidth, sentenceSpaces int) []int {
	n := len(words)
	if n == 0 {
		return nil
	}
	const inf = math.MaxFloat64 / 2
	opt := make([]float64, n+1)
	from := make([]int, n+1)
	for i := range opt {
		opt[i] = inf
	}
	opt[0] = 0

	for i := 1; i <= n; i++ {
		w := 0
		for j := i - 1; j >= 0; j-- {
			if j < i-1 {
				w += spaceAfter(words, j, sentenceSpaces)
			}
			w += words[j].width
			if w > maxWidth {
				break
			}
			if opt[j] >= inf {
				continue
			}
			var pen float64
			if i == n {
				pen = 0 // no penalty for last line
			} else {
				slack := float64(maxWidth - w)
				pen = slack * slack * slack
			}
			if total := opt[j] + pen; total < opt[i] {
				opt[i] = total
				from[i] = j
			}
		}
		// Fallback: if no fit found, force a break (one word per line).
		if opt[i] >= inf {
			opt[i] = inf - 1
			from[i] = i - 1
		}
	}

	// Backtrack.
	var starts []int
	for i := n; i > 0; {
		starts = append(starts, from[i])
		i = from[i]
	}
	// Reverse.
	for l, r := 0, len(starts)-1; l < r; l, r = l+1, r-1 {
		starts[l], starts[r] = starts[r], starts[l]
	}
	return starts
}

func wrap(words []word, maxWidth, sentenceSpaces int, aesthetic bool) []int {
	if aesthetic {
		return wrapKnuthPlass(words, maxWidth, sentenceSpaces)
	}
	return wrapGreedy(words, maxWidth, sentenceSpaces)
}

// ---- paragraph rendering ----------------------------------------------------

// renderParagraph reflows words into lines, prepending firstPrefix on the first
// line and contPrefix on subsequent lines. Returns output lines.
func renderParagraph(words []word, firstPrefix, contPrefix string, cfg config) []string {
	if len(words) == 0 {
		// Emit a line with just the first prefix (e.g., blank prefixed line).
		line := strings.TrimRight(firstPrefix, " \t")
		return []string{line}
	}

	fpW := colWidth(firstPrefix, cfg.tabStop)
	cpW := colWidth(contPrefix, cfg.tabStop)

	// We must account for the prefix width when wrapping.
	// The available text width on the first line may differ from continuation
	// lines if prefix widths differ — but since our tokens are constructed so
	// that both prefixes have the same width, we use the max to be safe.
	textWidth := cfg.maxWidth - fpW
	if cpW > fpW {
		textWidth = cfg.maxWidth - cpW
	}
	if textWidth < 1 {
		textWidth = 1
	}

	starts := wrap(words, textWidth, cfg.sentenceSpaces, cfg.aesthetic)

	var lines []string
	for k, start := range starts {
		var end int
		if k+1 < len(starts) {
			end = starts[k+1]
		} else {
			end = len(words)
		}
		prefix := contPrefix
		if k == 0 {
			prefix = firstPrefix
		}
		line := prefix + joinWords(words, start, end, cfg.sentenceSpaces)
		lines = append(lines, strings.TrimRight(line, " \t"))
	}
	return lines
}

// ---- chunk processing -------------------------------------------------------

// outputItem represents either a literal line passed through unchanged or a
// parsed paragraph ready to be reflowed once sentence spacing is finalized.
type outputItem struct {
	literal     bool
	line        string
	words       []word
	firstPrefix string
	contPrefix  string
}

// A chunk is a contiguous run of non-blank lines (a paragraph).
// processChunk parses a chunk into output items.
func processChunk(lines []string, cfg config, counts map[int]int) []outputItem {
	if len(lines) == 0 {
		return nil
	}

	// Detect indentation first, then prefix within the indented text.
	indent := leadingWS(lines[0])
	afterIndent := lines[0][len(indent):]
	prefix, afterPrefix := detectPrefix(afterIndent)

	// Preserve any extra indentation between the prefix token and the text.
	afterPrefixIndent := leadingWS(afterPrefix)
	fullPrefix := indent + prefix + afterPrefixIndent

	// Detect list token from first line (after indent, prefix, and extra indent).
	listTok, _ := detectListToken(afterPrefix[len(afterPrefixIndent):])

	if listTok != "" {
		return processListChunk(lines, fullPrefix, "", cfg, counts)
	}
	return processTextChunk(lines, fullPrefix, "", cfg, counts)
}

// processTextChunk parses a simple (non-list) paragraph into output items.
func processTextChunk(lines []string, prefix, indent string, cfg config, counts map[int]int) []outputItem {
	var out []outputItem
	var words []word

	for _, line := range lines {
		stripped, ok := stripPrefix(line, prefix)
		if !ok {
			// Pass through: flush pending words first.
			if len(words) > 0 {
				out = append(out, outputItem{
					words:       words,
					firstPrefix: prefix + indent,
					contPrefix:  prefix + indent,
				})
				words = nil
			}
			out = append(out, outputItem{literal: true, line: strings.TrimRight(line, " \t")})
			continue
		}
		// A line that is blank after stripping prefix ends the paragraph
		// (shouldn't happen since we split on blank lines, but just in case).
		if strings.TrimSpace(stripped) == "" {
			continue
		}
		// Strip per-line indentation (we always use first-line indent).
		text := strings.TrimLeft(stripped, " \t")
		words = append(words, extractWords(text, cfg.tabStop, counts)...)
	}

	if len(words) > 0 {
		out = append(out, outputItem{
			words:       words,
			firstPrefix: prefix + indent,
			contPrefix:  prefix + indent,
		})
	}
	return out
}

// processListChunk parses a list paragraph into output items.  It handles
// nesting: a list token that is indented more than the outer list starts a
// nested list.
func processListChunk(lines []string, prefix, baseIndent string, cfg config, counts map[int]int) []outputItem {
	// Strip prefix from all lines, passing through any that lack it.
	type parsedLine struct {
		raw      string
		stripped string
		passThru bool
	}
	parsed := make([]parsedLine, len(lines))
	for i, l := range lines {
		stripped, ok := stripPrefix(l, prefix)
		if !ok {
			parsed[i] = parsedLine{raw: l, passThru: true}
		} else {
			parsed[i] = parsedLine{raw: l, stripped: stripped}
		}
	}

	var out []outputItem
	i := 0
	for i < len(parsed) {
		pl := parsed[i]
		if pl.passThru {
			out = append(out, outputItem{literal: true, line: strings.TrimRight(pl.raw, " \t")})
			i++
			continue
		}
		// Blank stripped line: pass through as bare prefix.
		if strings.TrimSpace(pl.stripped) == "" {
			out = append(out, outputItem{literal: true, line: strings.TrimRight(prefix+pl.stripped, " \t")})
			i++
			continue
		}
		lineIndent := leadingWS(pl.stripped)
		afterInd := pl.stripped[len(lineIndent):]
		tok, firstText := detectListToken(afterInd)
		if tok == "" {
			// Not a list line (shouldn't happen in first iteration, may happen
			// in continuation). Treat as plain text under baseIndent.
			var words []word
			words = append(words, extractWords(afterInd, cfg.tabStop, counts)...)
			i++
			for i < len(parsed) && !parsed[i].passThru {
				next := parsed[i].stripped
				nextInd := leadingWS(next)
				nextAfter := next[len(nextInd):]
				nextTok, _ := detectListToken(nextAfter)
				if nextTok != "" {
					break
				}
				words = append(words, extractWords(strings.TrimSpace(next), cfg.tabStop, counts)...)
				i++
			}
			fp := prefix + lineIndent
			out = append(out, outputItem{words: words, firstPrefix: fp, contPrefix: fp})
			continue
		}

		// We have a list token. Collect this item's lines.
		itemIndent := lineIndent // indentation before the token
		var itemWords []word
		itemWords = append(itemWords, extractWords(firstText, cfg.tabStop, counts)...)
		i++

		// contIndent: spaces to align continuation with text after token.
		contPad := strings.Repeat(" ", colWidth(tok, cfg.tabStop))

		// Collect continuation lines (and nested lists).
		var nestedLines []string
		for i < len(parsed) {
			if parsed[i].passThru {
				break
			}
			next := parsed[i].stripped
			if strings.TrimSpace(next) == "" {
				break
			}
			nextInd := leadingWS(next)
			nextAfter := next[len(nextInd):]
			nextTok, _ := detectListToken(nextAfter)

			if nextTok != "" && len(nextInd) <= len(itemIndent) {
				// New item at same or outer level: stop.
				break
			}
			if nextTok != "" && len(nextInd) > len(itemIndent) {
				// Nested list: collect remaining lines for recursive processing.
				for i < len(parsed) && !parsed[i].passThru {
					n2 := parsed[i].stripped
					if strings.TrimSpace(n2) == "" {
						break
					}
					n2Ind := leadingWS(n2)
					n2After := n2[len(n2Ind):]
					n2Tok, _ := detectListToken(n2After)
					if n2Tok != "" && len(n2Ind) <= len(itemIndent) {
						break
					}
					// Reconstruct line with prefix removed but content kept.
					nestedLines = append(nestedLines, n2)
					i++
				}
				break
			}
			// Continuation: strip indentation to itemIndent+contPad level.
			text := strings.TrimLeft(next, " \t")
			itemWords = append(itemWords, extractWords(text, cfg.tabStop, counts)...)
			i++
		}

		// Emit this item.
		firstPrefix := prefix + itemIndent + tok
		contPrefix := prefix + itemIndent + contPad
		out = append(out, outputItem{
			words:       itemWords,
			firstPrefix: firstPrefix,
			contPrefix:  contPrefix,
		})

		// Recursively handle nested list lines.
		if len(nestedLines) > 0 {
			// Re-add prefix for recursive call (processListChunk expects full lines).
			var nestedFull []string
			for _, nl := range nestedLines {
				nestedFull = append(nestedFull, prefix+nl)
			}
			out = append(out, processListChunk(nestedFull, prefix, baseIndent, cfg, counts)...)
		}
	}
	return out
}

// leadingWS returns the leading whitespace of s.
func leadingWS(s string) string {
	for i, r := range s {
		if r != ' ' && r != '\t' {
			return s[:i]
		}
	}
	return s
}

// ---- top-level processing ---------------------------------------------------

func process(lines []string, cfg config) []string {
	var counts map[int]int
	if cfg.sentenceSpaces == 0 {
		counts = make(map[int]int)
	}

	var items []outputItem
	i := 0
	for i < len(lines) {
		// Blank line: pass through.
		if strings.TrimSpace(lines[i]) == "" {
			items = append(items, outputItem{literal: true, line: ""})
			i++
			continue
		}

		// Detect prefix from the first line of this paragraph.
		// The prefix token may follow indentation.
		firstIndent := leadingWS(lines[i])
		prefix, _ := detectPrefix(lines[i][len(firstIndent):])
		prefix = firstIndent + prefix // full prefix including indent

		// Collect a paragraph chunk.  Within a prefixed block a bare-prefix
		// line (containing only the token, with optional trailing whitespace)
		// acts as a paragraph separator, just like a blank line.
		j := i
		for j < len(lines) {
			line := lines[j]
			if strings.TrimSpace(line) == "" {
				break
			}
			if prefix != "" && j > i {
				stripped, ok := stripPrefix(line, prefix)
				if ok && strings.TrimSpace(stripped) == "" {
					break // bare-prefix line: end the current chunk
				}
			}
			j++
		}

		chunk := lines[i:j]
		items = append(items, processChunk(chunk, cfg, counts)...)
		i = j

		// If we stopped at a bare-prefix line, emit it and advance.
		if i < len(lines) && prefix != "" && strings.TrimSpace(lines[i]) != "" {
			stripped, ok := stripPrefix(lines[i], prefix)
			if ok && strings.TrimSpace(stripped) == "" {
				items = append(items, outputItem{literal: true, line: strings.TrimRight(lines[i], " \t")})
				i++
			}
		}
	}

	if cfg.sentenceSpaces == 0 {
		fallback := cfg.sentenceSpacesFallback
		if fallback <= 0 {
			fallback = 2
		}
		cfg.sentenceSpaces = resolveSentenceSpaces(counts, fallback)
	}

	var out []string
	for _, item := range items {
		if item.literal {
			out = append(out, item.line)
		} else {
			out = append(out, renderParagraph(item.words, item.firstPrefix, item.contPrefix, cfg)...)
		}
	}
	return out
}

// ---- main -------------------------------------------------------------------

func main() {
	cfg := parseConfig(os.Args[1:])

	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fp: %v\n", err)
		os.Exit(1)
	}

	// Detect newline style from first newline.
	newline := "\n"
	for i, b := range raw {
		if b == '\n' {
			if i > 0 && raw[i-1] == '\r' {
				newline = "\r\n"
			}
			break
		}
	}

	// Normalise to \n for processing.
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	// If input ends with a newline, Split produces a trailing empty string; remove it.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	out := process(lines, cfg)

	w := bufio.NewWriter(os.Stdout)
	for _, line := range out {
		fmt.Fprint(w, strings.TrimRight(line, " \t"))
		fmt.Fprint(w, newline)
	}
	w.Flush()
}
