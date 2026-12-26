package vizpages

import (
	"strings"
	"testing"
)

func TestRewriteAssetRefs(t *testing.T) {
	durls := map[string]string{
		"logo.svg":            "data:image/svg+xml;base64,PHN2Zy8+",
		"data/world.geo.json": "data:application/geo+json;base64,e30=",
	}
	in := `<img src="assets/logo.svg">` +
		`<a href="./assets/logo.svg">x</a>` +
		`<div style="background:url(assets/logo.svg)"></div>` +
		`<span data-x="xassets/logo.svgx"></span>` +
		`<script>load("assets/data/world.geo.json")</script>`
	got := RewriteAssetRefs(in, durls)
	if strings.Contains(got, `"assets/logo.svg"`) || strings.Contains(got, `"assets/data/world.geo.json"`) {
		t.Fatalf("relative refs not rewritten: %s", got)
	}
	// The near-miss (xassets/logo.svgx) must be left untouched by the boundary.
	if !strings.Contains(got, "xassets/logo.svgx") {
		t.Fatalf("boundary guard failed, near-miss rewritten: %s", got)
	}
	if !strings.Contains(got, "data:image/svg+xml;base64,") {
		t.Fatalf("image data URL missing: %s", got)
	}
	// CRLF-normalizing text extension for a binary-ish name is fine.
	if _, ok := durls["data/world.geo.json"]; !ok {
		t.Fatal("setup")
	}
}

func TestBuildRuntimeAssets(t *testing.T) {
	json, durls := buildRuntimeAssets([]UserAsset{
		{Name: "world.geo.json", MediaType: "application/geo+json", Content: []byte(`{"type":"FeatureCollection"}`)},
		{Name: "logo.svg", MediaType: "image/svg+xml", Content: []byte("<svg/>")},
	})
	if !strings.Contains(json, `"json":{"type":"FeatureCollection"}`) {
		t.Fatalf("geo+json not exposed as parsed json: %s", json)
	}
	if !strings.Contains(json, `"text":"\u003csvg/\u003e"`) {
		t.Fatalf("svg text not exposed: %s", json)
	}
	if len(durls) != 2 {
		t.Fatalf("durls = %d", len(durls))
	}
	if empty, _ := buildRuntimeAssets(nil); empty != "{}" {
		t.Fatalf("empty assets should marshal to {}, got %q", empty)
	}
}

func TestAssembleInlinesUserAssets(t *testing.T) {
	b := &Bundle{
		Manifest: &Manifest{Name: "x", Render: RenderSpec{}},
		HTMLText: `<html><head></head><body><img src="assets/logo.svg"></body></html>`,
	}
	doc, err := Assemble(b, nil, nil, AssembleOptions{
		UserAssets: []UserAsset{{Name: "logo.svg", MediaType: "image/svg+xml", Content: []byte("<svg/>")}},
	})
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if !strings.Contains(doc, `src="data:image/svg+xml;base64,`) {
		t.Fatalf("user asset not inlined: %s", doc)
	}
	for _, api := range []string{"api.asset =", "api.assetText =", "api.assetDataURL =", "api.assets ="} {
		if !strings.Contains(doc, api) {
			t.Fatalf("bridge asset API missing %q", api)
		}
	}
	if !strings.Contains(doc, `var ASSETS = {"logo.svg"`) {
		t.Fatalf("bridge ASSETS map missing: %s", doc)
	}
}

// TestAssembleReadyDeferredToDOMContentLoaded locks HDVB §6.2.1: the runtime
// `ready` promise must not settle while the document is still parsing, so a
// page may `await DataVizBundle.ready` and then call helpers defined in later
// <script> blocks. (The old bridge resolved it synchronously in apply().)
func TestAssembleReadyDeferredToDOMContentLoaded(t *testing.T) {
	b := &Bundle{
		Manifest: &Manifest{Name: "x", Render: RenderSpec{}},
		HTMLText: `<html><head></head><body></body></html>`,
	}
	doc, err := Assemble(b, nil, nil, AssembleOptions{})
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if strings.Contains(doc, "if (resolveReady) { var r = resolveReady") {
		t.Fatal("bridge still settles ready synchronously during parsing")
	}
	for _, want := range []string{
		"function settleReady()",
		"if (!data || !resolveReady || !documentParsed) return;",
		`document.addEventListener("DOMContentLoaded", function () { documentParsed = true; settleReady(); })`,
		"if (resolveReady) { settleReady(); }",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("ready-timing guard missing %q", want)
		}
	}
}
