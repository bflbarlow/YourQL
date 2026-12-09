# Viz Page `bundle_hash` — shared test vector

**Purpose.** Pin the canonical `bundle_hash` construction so YourQL Local and
YourQL Online compute **identical bytes** for identical artifacts. Both sides
MUST hardcode the expected value below in a test; if either implementation
drifts, that side's test fails before a bundle ever crosses the wire.

**Contract of record:** `YOURQL_ONLINE_RECEIVE_SPEC.md` §5 step 5.
**Producer:** `pkg/vizpages/bundle.go:BundleHash` (YourQL Local).
**Machine-readable copy:** `bundle_hash_test_vector.json`.

---

## 1. Recipe (exact bytes, fixed order)

```
sha256(  "yourql-vizpage-v1" 0x00
       ‖ vizpage.yaml
       ‖ 0x00
       ‖ vizpage.sql
       ‖ 0x00
       ‖ vizpage.html )
```

- The result is hex-encoded and prefixed with the literal `sha256:`.
- The separator is a single NUL byte (`0x00`), **not** a newline or space.
- The order is **yaml, sql, html** — always.
- Only these three artifacts are hashed. **Not** `manifest.json`, **not**
  `document.html`, **not** `data.json`, **not** the zip container. Adding files
  to the bundle does not change `bundle_hash`.

Reference (Go, this repo):

```go
h := sha256.New()
h.Write([]byte("yourql-vizpage-v1\x00"))
h.Write([]byte(yamlText))
h.Write([]byte("\x00"))
h.Write([]byte(sqlText))
h.Write([]byte("\x00"))
h.Write([]byte(htmlText))
return "sha256:" + hex.EncodeToString(h.Sum(nil))
```

---

## 2. The vector

Three artifacts. **Trailing newlines are part of the bytes** — include them
exactly.

`vizpage.yaml` (164 bytes):

```yaml
version: 1
name: Vector
queries:
  - name: main
    max_rows: 10
render:
  height: 300
  theme: light
  entry: page
publish:
  visibility: private
  mode: snapshot
```

`vizpage.sql` (35 bytes):

```sql
-- yourql:query main
SELECT 1 AS n
```

`vizpage.html` (21 bytes):

```html
<div id="app"></div>
```

## 3. Expected value

```
sha256:20ecdceb6c57db2f9a5dcad09f2dacc3609e55ea8e7d9b803576c2253941b818
```

## 4. Byte-exact representation (base64)

To remove any whitespace/newline ambiguity, the exact artifact bytes are also
given base64-encoded (and as `bundle_hash_test_vector.json`):

| Artifact | Bytes | base64 |
|---|---|---|
| `vizpage.yaml` | 164 | `dmVyc2lvbjogMQpuYW1lOiBWZWN0b3IKcXVlcmllczoKICAtIG5hbWU6IG1haW4KICAgIG1heF9yb3dzOiAxMApyZW5kZXI6CiAgaGVpZ2h0OiAzMDAKICB0aGVtZTogbGlnaHQKICBlbnRyeTogcGFnZQpwdWJsaXNoOgogIHZpc2liaWxpdHk6IHByaXZhdGUKICBtb2RlOiBzbmFwc2hvdAo=` |
| `vizpage.sql` | 35 | `LS0geW91cnFsOnF1ZXJ5IG1haW4KU0VMRUNUIDEgQVMgbgo=` |
| `vizpage.html` | 21 | `PGRpdiBpZD0iYXBwIj48L2Rpdj4K` |

## 5. Tests pinning this vector

**YourQL Local** — `pkg/vizpages/vizpages_test.go:TestBundleHashVector`:

```go
const (
	yaml = "version: 1\nname: Vector\nqueries:\n  - name: main\n    max_rows: 10\nrender:\n  height: 300\n  theme: light\n  entry: page\npublish:\n  visibility: private\n  mode: snapshot\n"
	sql  = "-- yourql:query main\nSELECT 1 AS n\n"
	html = "<div id=\"app\"></div>\n"
	want = "sha256:20ecdceb6c57db2f9a5dcad09f2dacc3609e55ea8e7d9b803576c2253941b818"
)
if got := BundleHash(yaml, sql, html); got != want {
	t.Fatalf("bundle_hash vector drift:\n got %s\nwant %s", got, want)
}
```

**YourQL Online** — add the equivalent assertion against the base64 bytes in
§4 (decode → concatenate per §1 → `sha256` → compare to §3). It must pass
unmodified; do not "fix" the expected value to match a divergent implementation.

## 6. Notes / gotchas

- `bundle_hash` is **not** a hash of the zip. Two zips with different
  `manifest.json.created_at` (which sits outside the hashed bytes) still share a
  `bundle_hash` iff the three artifacts are identical. That is intended:
  idempotent republish keys on the artifacts, not on zip bytes.
- Do not normalize or re-encode the artifacts before hashing (no YAML
  re-marshal, no SQL whitespace collapse, no HTML minify). Hash the **exact
  bytes** stored as `vizpage.yaml` / `vizpage.sql` / `vizpage.html` in the zip.
- The hash is case-sensitive; emit lowercase hex.
