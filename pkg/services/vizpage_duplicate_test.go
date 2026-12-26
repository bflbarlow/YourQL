package services

import "testing"

// Duplicating a dashboard preserves the artifacts (and the rendered state) while
// giving the user a separate, independent dashboard to diverge from.
func TestVizPageDuplicatePreservesAndSeparates(t *testing.T) {
	dsID := setupVizPageTestDB(t)

	src, err := CreateVizPage(VizPageInput{
		YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML,
		Prompt: "revenue brief",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := AddTagToVizPage(src.ID, "finance"); err != nil {
		t.Fatalf("tag: %v", err)
	}
	if _, err := RefreshVizPage(src.ID, map[string]string{"start_month": "2025-01"}, "manual", "light"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	src, err = GetVizPage(src.ID)
	if err != nil {
		t.Fatalf("reload source: %v", err)
	}

	dup, err := DuplicateVizPage(src.ID)
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}

	// A distinct, clearly-named, active, unpinned, version-1 dashboard.
	if dup.ID == src.ID {
		t.Fatal("duplicate reused the source id")
	}
	if dup.Name != "Revenue (copy)" {
		t.Fatalf("name = %q, want %q", dup.Name, "Revenue (copy)")
	}
	if dup.Status != "active" || dup.Pinned || dup.Version != 1 {
		t.Fatalf("copy metadata wrong: status=%q pinned=%v version=%d", dup.Status, dup.Pinned, dup.Version)
	}

	// Artifacts, bindings, prompt, tags, parameters carried over.
	if dup.YAMLText != src.YAMLText || dup.SQLText != src.SQLText || dup.HTMLText != src.HTMLText {
		t.Fatal("artifacts were not copied verbatim")
	}
	if dup.BundleHash != src.BundleHash {
		t.Fatalf("bundle hash = %q, want %q", dup.BundleHash, src.BundleHash)
	}
	if dup.DataSourceID != src.DataSourceID || dup.RefreshMode != src.RefreshMode {
		t.Fatal("data source binding or refresh mode not copied")
	}
	if dup.Prompt != "revenue brief" {
		t.Fatalf("prompt = %q, want %q", dup.Prompt, "revenue brief")
	}
	if len(dup.Tags) != 1 || dup.Tags[0] != "finance" {
		t.Fatalf("tags = %v, want [finance]", dup.Tags)
	}
	params, err := GetVizPageParameters(dup.ID)
	if err != nil {
		t.Fatalf("parameters: %v", err)
	}
	if len(params) != 1 || params[0].Name != "start_month" {
		t.Fatalf("parameters = %+v, want [start_month]", params)
	}

	// The last successful run is cloned so the copy renders without a re-run.
	if dup.LastRunStatus != "success" || dup.LastRunID == nil {
		t.Fatalf("last run not cloned: status=%q id=%v", dup.LastRunStatus, dup.LastRunID)
	}
	if src.LastRunID != nil && *dup.LastRunID == *src.LastRunID {
		t.Fatal("duplicate shares the source's run row")
	}
	if _, err := GetVizPageDocument(dup.ID, "light"); err != nil {
		t.Fatalf("duplicate should render from the cloned run: %v", err)
	}

	// The source is untouched.
	again, err := GetVizPage(src.ID)
	if err != nil {
		t.Fatalf("reload source: %v", err)
	}
	if again.Name != src.Name || again.Status != src.Status {
		t.Fatalf("source dashboard was modified: %+v", again)
	}
}

func TestVizPageDuplicateNamesAreUnique(t *testing.T) {
	dsID := setupVizPageTestDB(t)
	src, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	first, err := DuplicateVizPage(src.ID)
	if err != nil {
		t.Fatalf("duplicate 1: %v", err)
	}
	if first.Name != "Revenue (copy)" {
		t.Fatalf("first copy name = %q", first.Name)
	}

	second, err := DuplicateVizPage(src.ID)
	if err != nil {
		t.Fatalf("duplicate 2: %v", err)
	}
	if second.Name != "Revenue (copy 2)" {
		t.Fatalf("second copy name = %q", second.Name)
	}

	// Duplicating a copy names it after the original root, never doubling the
	// suffix into "Revenue (copy) (copy)".
	third, err := DuplicateVizPage(first.ID)
	if err != nil {
		t.Fatalf("duplicate of a copy: %v", err)
	}
	if third.Name != "Revenue (copy 3)" {
		t.Fatalf("copy-of-copy name = %q, want %q", third.Name, "Revenue (copy 3)")
	}
}
