package models

import (
	"path/filepath"
	"testing"
)

// The database must live under $HOME, not the home getpwuid reports. Under the
// macOS App Sandbox the sandbox redirects $HOME into the app container while
// os/user still reports the real (unwritable) home — using the latter produced
// "unable to open database file (14)". This asserts we follow $HOME.
func TestDefaultDBPathFollowsHomeEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	got := DefaultDBPath()
	want := filepath.Join(dir, ".yourql", "yourql.db")
	if got != want {
		t.Fatalf("DefaultDBPath() = %q, want %q", got, want)
	}
}

func TestActiveDBPointerPathFollowsHomeEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	got := activeDBPointerPath()
	want := filepath.Join(dir, ".yourql", "active_db_path.json")
	if got != want {
		t.Fatalf("activeDBPointerPath() = %q, want %q", got, want)
	}
}

func TestRewriteRBSKeyToHDVB(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		want   string
		wantOK bool
	}{
		{
			name:   "legacy top-level key is rewritten",
			in:     "rbs: 1\nname: Monthly revenue\nqueries:\n  - name: q\n",
			want:   "hdvb: 1\nname: Monthly revenue\nqueries:\n  - name: q\n",
			wantOK: true,
		},
		{
			name:   "already-hdvb manifest is untouched",
			in:     "hdvb: 1\nname: X\n",
			want:   "hdvb: 1\nname: X\n",
			wantOK: false,
		},
		{
			name:   "indented key is not a top-level key",
			in:     "hdvb: 1\nmeta:\n  rbs: keepme\n",
			want:   "hdvb: 1\nmeta:\n  rbs: keepme\n",
			wantOK: false,
		},
		{
			name:   "only the first top-level key is rewritten",
			in:     "rbs: 1\nname: X\nrbs: 2\n",
			want:   "hdvb: 1\nname: X\nrbs: 2\n",
			wantOK: true,
		},
		{
			name:   "key without a space is handled",
			in:     "rbs:1\nname: X\n",
			want:   "hdvb:1\nname: X\n",
			wantOK: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := rewriteRBSKeyToHDVB(tc.in)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
