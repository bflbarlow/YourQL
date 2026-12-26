package vizpages

import (
	"encoding/base64"
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"
)

// UserAsset is an author-uploaded asset — an image, font, GeoJSON, or any other
// file linked from the page. It lives in the bundle under `assets/<Name>` and is
// referenced from the entry by a relative path (`<img src="assets/logo.svg">`,
// `<link href="assets/theme.css">`, `url(assets/bg.png)`), per HDVB §6.4. The
// host inlines it at assemble time because the sandbox has no network.
type UserAsset struct {
	// Name is the bundle-relative path under assets/ — e.g. "logo.svg" or
	// "data/world.geo.json". It MUST NOT start with "assets/" or contain "..".
	Name      string
	MediaType string
	Content   []byte
}

// runtimeAsset is the JSON shape the bridge exposes for one user asset. It
// carries the data URL (so a page can set an attribute) plus the raw text and,
// when the bytes parse as JSON, the decoded value (so a page can read GeoJSON
// without fetching).
type runtimeAsset struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Size      int    `json:"size"`
	DataURL   string `json:"data_url,omitempty"`
	Text      string `json:"text,omitempty"`
	JSON      any    `json:"json,omitempty"`
}

// assetTextExts are extensions treated as textual, so the bridge also exposes
// their bytes as `text` and (when valid) as parsed `json`.
var assetTextExts = map[string]bool{
	".json": true, ".geojson": true, ".csv": true, ".tsv": true,
	".txt": true, ".md": true, ".svg": true, ".yaml": true, ".yml": true,
}

func assetIsText(name, mediaType string) bool {
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/json", "application/geo+json", "application/ld+json", "image/svg+xml":
		return true
	}
	return assetTextExts[strings.ToLower(path.Ext(name))]
}

func assetDataURL(ua UserAsset) string {
	mt := ua.MediaType
	if mt == "" {
		mt = "application/octet-stream"
	}
	return "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(ua.Content)
}

// buildRuntimeAssets returns the JS-object-literal JSON the bridge exposes and a
// name -> data URL map used to rewrite relative references in the entry.
func buildRuntimeAssets(userAssets []UserAsset) (string, map[string]string) {
	objs := make(map[string]runtimeAsset, len(userAssets))
	durls := make(map[string]string, len(userAssets))
	for _, ua := range userAssets {
		name := strings.TrimPrefix(ua.Name, "assets/")
		du := assetDataURL(ua)
		ra := runtimeAsset{Name: name, MediaType: ua.MediaType, Size: len(ua.Content), DataURL: du}
		if assetIsText(ua.Name, ua.MediaType) {
			ra.Text = string(ua.Content)
			var v any
			if json.Unmarshal(ua.Content, &v) == nil {
				ra.JSON = v
			}
		}
		objs[name] = ra
		durls[name] = du
	}
	b, err := json.Marshal(objs)
	if err != nil || len(objs) == 0 {
		return "{}", durls
	}
	return string(b), durls
}

// assetRefRe builds a boundary-aware matcher for `assets/<name>` (optionally
// `./assets/<name>`): the match must not be flanked by characters that could
// extend the path, so `assets/logo.svg` inside `xassets/logo.svgx` never matches.
func assetRefRe(name string) *regexp.Regexp {
	pat := `(^|[^A-Za-z0-9._~%/-])(?:\./)?assets/` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9._~%/-])`
	return regexp.MustCompile(pat)
}

// RewriteAssetRefs replaces every relative `assets/<name>` reference in the
// entry document with the asset's data URL, so the assembled document renders
// in a network-less sandbox. Names longer than their prefixes are rewritten
// first so a name that is a prefix of another cannot clip it.
func RewriteAssetRefs(htmlText string, durls map[string]string) string {
	if len(durls) == 0 {
		return htmlText
	}
	names := make([]string, 0, len(durls))
	for n := range durls {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	for _, name := range names {
		du := durls[name]
		re := assetRefRe(name)
		htmlText = re.ReplaceAllString(htmlText, "${1}"+du+"${2}")
	}
	return htmlText
}
