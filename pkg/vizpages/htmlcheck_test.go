package vizpages

import (
	"strings"
	"testing"
)

func TestValidateHTMLScriptsOK(t *testing.T) {
	html := `<!DOCTYPE html><html><head><script>
		const x = [1,2,3].map(v => v * 2);
		document.body.textContent = x.join(',');
	</script></head><body></body></html>`
	if err := ValidateHTMLScripts(html); err != nil {
		t.Fatalf("valid script rejected: %v", err)
	}
}

func TestValidateHTMLScriptsCatchesBraceError(t *testing.T) {
	// The exact failure mode seen from the model: an object literal inside a
	// call is missing a closing brace, so a later ')' is unexpected.
	html := "<html><body><script>\n" +
		"const o = base({\n" +
		"  plugins:{ tooltip:{ callbacks:{\n" +
		"    label: ct => { return [ct.x].filter(Boolean); } } },\n" +
		"  onClick: () => {}\n" +
		"})\n" +
		"});\n" +
		"</script></body></html>"
	err := ValidateHTMLScripts(html)
	if err == nil {
		t.Fatal("expected a syntax error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "syntax error") || !strings.Contains(msg, "HTML line") {
		t.Fatalf("error not actionable: %v", err)
	}
	// The offending source line must be included so the model can fix it precisely.
	if !strings.Contains(msg, "Line ") || !strings.Contains(msg, "is:") {
		t.Fatalf("error should quote the offending line: %v", err)
	}
}

func TestValidateHTMLScriptsSkipsNonJS(t *testing.T) {
	html := `<html><head>
	<script src="https://cdn.example.com/a.js"></script>
	<script type="application/json">{"a": 1,}</script>
	<script type="text/template"><div>{{not js}}</div></script>
	</head><body><script>const ok = 1;</script></body></html>`
	if err := ValidateHTMLScripts(html); err != nil {
		t.Fatalf("non-JS scripts should be skipped, got: %v", err)
	}
}

func TestValidateHTMLScriptsMultipleBlocks(t *testing.T) {
	html := "<html><body>\n<script>const a = 1;</script>\n<script>\nconst b = );\n</script>\n</body></html>"
	err := ValidateHTMLScripts(html)
	if err == nil {
		t.Fatal("expected an error in the second block")
	}
	if !strings.Contains(err.Error(), "HTML line 4") {
		t.Fatalf("expected absolute HTML line 4, got: %v", err)
	}
}
