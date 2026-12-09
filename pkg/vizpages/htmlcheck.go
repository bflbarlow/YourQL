package vizpages

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

// inlineScriptTagRe matches an inline <script ...>…</script> block. The first
// capture group is the attribute list, the second the script body.
var inlineScriptTagRe = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)

var scriptSrcAttrRe = regexp.MustCompile(`(?i)\bsrc\s*=`)
var scriptTypeAttrRe = regexp.MustCompile(`(?i)\btype\s*=\s*["']?\s*([a-z0-9/+._-]+)`)
var jsParsePosRe = regexp.MustCompile(`on line (\d+) and column (\d+)`)

// isJSExecutableType reports whether an inline <script type="..."> body should
// be parsed as JavaScript. Empty type (classic script), "module", and the
// JavaScript MIME types are executable; everything else (application/json,
// text/template, text/x-handlebars, …) is data and is left alone.
func isJSExecutableType(attrs string) bool {
	m := scriptTypeAttrRe.FindStringSubmatch(attrs)
	if m == nil {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(m[1]))
	if t == "" {
		return true
	}
	switch t {
	case "module", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		return true
	}
	return strings.HasSuffix(t, "/javascript") || strings.HasSuffix(t, "+javascript")
}

// ValidateHTMLScripts parses every inline, executable <script> in the HTML
// artifact and returns the first JavaScript syntax error found, or nil. This
// catches malformed, model-authored JavaScript (e.g. an unbalanced brace in a
// chart options object) at build time so the builder can have the model fix it
// instead of saving a page that fails at runtime with "Unexpected token".
//
// External scripts (<script src=…>) and non-JS types (JSON/templates) are
// skipped; library JavaScript is inlined by the engine at assembly time and is
// not part of the artifact under test.
func ValidateHTMLScripts(htmlText string) error {
	for _, loc := range inlineScriptTagRe.FindAllStringSubmatchIndex(htmlText, -1) {
		attrs := htmlText[loc[2]:loc[3]]
		if scriptSrcAttrRe.MatchString(attrs) {
			continue
		}
		if !isJSExecutableType(attrs) {
			continue
		}
		bodyStart := loc[4]
		body := htmlText[bodyStart:loc[5]]
		if strings.TrimSpace(body) == "" {
			continue
		}
		if _, err := js.Parse(parse.NewInputString(body), js.Options{}); err != nil {
			startLine := 1 + strings.Count(htmlText[:bodyStart], "\n")
			return scriptSyntaxError(htmlText, startLine, err)
		}
	}
	return nil
}

// scriptSyntaxError turns a parser error into an actionable message: the
// absolute HTML line/column, the offending source line, and the most likely
// cause (an unbalanced brace/paren in a chart options object).
func scriptSyntaxError(htmlText string, startLine int, err error) error {
	msg := err.Error()
	desc := msg
	if i := strings.IndexByte(desc, '\n'); i >= 0 {
		desc = desc[:i]
	}
	desc = strings.TrimSpace(strings.ReplaceAll(jsParsePosRe.ReplaceAllString(desc, ""), "and column", ""))

	absLine, col := startLine, 0
	if m := jsParsePosRe.FindStringSubmatch(msg); m != nil {
		if n, e := strconv.Atoi(m[1]); e == nil {
			absLine = startLine + n - 1
		}
		if c, e := strconv.Atoi(m[2]); e == nil {
			col = c
		}
	}

	hint := "This is almost always an unbalanced { } ( ) or [ ] in a chart options object. Re-check the offending line and the lines just before it, counting opening and closing braces. For a one-line fix, call edit_artifact with the exact offending text as `find` and the corrected text as `replace`; otherwise call write_html again with the full corrected document (in chunks with append=true if it is large)."
	if src := htmlLineAt(htmlText, absLine); src != "" {
		return fmt.Errorf("JavaScript syntax error in inline <script> at HTML line %d, column %d: %s. Line %d is: \"%s\". %s", absLine, col, desc, absLine, src, hint)
	}
	return fmt.Errorf("JavaScript syntax error in inline <script> at HTML line %d, column %d: %s. %s", absLine, col, desc, hint)
}

// htmlLineAt returns the trimmed text of a 1-based line in htmlText, or "".
func htmlLineAt(htmlText string, line int) string {
	if line <= 0 {
		return ""
	}
	lines := strings.Split(htmlText, "\n")
	if line > len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[line-1])
}
