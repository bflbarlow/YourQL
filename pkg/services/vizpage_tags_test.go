package services

import (
	"strings"
	"testing"
)

func newTestVizPage(t *testing.T) (int64, int64) {
	t.Helper()
	dsID := setupVizPageTestDB(t)
	vp, err := CreateVizPage(VizPageInput{YAMLText: vizPageYAML(dsID), SQLText: vizPageSQL, HTMLText: vizPageHTML})
	if err != nil {
		t.Fatalf("create viz page: %v", err)
	}
	return vp.ID, dsID
}

func TestVizPageTags(t *testing.T) {
	vpID, _ := newTestVizPage(t)

	if err := AddTagToVizPage(vpID, "finance"); err != nil {
		t.Fatalf("add tag: %v", err)
	}
	if err := AddTagToVizPage(vpID, "finance"); err != nil {
		t.Fatalf("duplicate tag should be idempotent: %v", err)
	}
	if err := AddTagToVizPage(vpID, "revenue"); err != nil {
		t.Fatalf("add second tag: %v", err)
	}

	tags, err := GetTagsForVizPage(vpID)
	if err != nil {
		t.Fatalf("get tags: %v", err)
	}
	if len(tags) != 2 || tags[0] != "finance" || tags[1] != "revenue" {
		t.Fatalf("unexpected tags: %v", tags)
	}

	// GetVizPage and ListVizPages must both surface the tags.
	vp, err := GetVizPage(vpID)
	if err != nil {
		t.Fatalf("get viz page: %v", err)
	}
	if len(vp.Tags) != 2 {
		t.Fatalf("GetVizPage did not populate tags: %v", vp.Tags)
	}
	list, err := ListVizPages(false)
	if err != nil {
		t.Fatalf("list viz pages: %v", err)
	}
	if len(list) != 1 || len(list[0].Tags) != 2 {
		t.Fatalf("ListVizPages did not populate tags: %+v", list)
	}

	if err := RemoveTagFromVizPage(vpID, "finance"); err != nil {
		t.Fatalf("remove tag: %v", err)
	}
	tags, _ = GetTagsForVizPage(vpID)
	if len(tags) != 1 || tags[0] != "revenue" {
		t.Fatalf("tag not removed: %v", tags)
	}
}

func TestVizPageTagValidation(t *testing.T) {
	vpID, _ := newTestVizPage(t)
	if err := AddTagToVizPage(vpID, "  "); err == nil {
		t.Fatal("expected empty tag to be rejected")
	}
	if err := AddTagToVizPage(vpID, "a,b"); err == nil {
		t.Fatal("expected comma tag to be rejected")
	}
	long := strings.Repeat("x", maxTagLength+1)
	if err := AddTagToVizPage(vpID, long); err == nil {
		t.Fatal("expected over-long tag to be rejected")
	}
}

func TestUpdateVizPageSettings(t *testing.T) {
	vpID, _ := newTestVizPage(t)

	page, err := UpdateVizPageSettings(vpID, VizPageSettingsInput{
		Name:                   "Renamed Report",
		Description:            "A new description",
		RefreshMode:            "interval",
		RefreshIntervalSeconds: 300,
		Status:                 "archived",
	})
	if err != nil {
		t.Fatalf("update settings: %v", err)
	}
	if page.Name != "Renamed Report" {
		t.Fatalf("name not updated: %q", page.Name)
	}
	if page.Description != "A new description" {
		t.Fatalf("description not updated: %q", page.Description)
	}
	if page.RefreshMode != "interval" || page.RefreshIntervalSeconds != 300 {
		t.Fatalf("refresh not updated: %s/%d", page.RefreshMode, page.RefreshIntervalSeconds)
	}
	if page.Status != "archived" {
		t.Fatalf("status not updated: %q", page.Status)
	}

	// The manifest (canonical) must reflect the change too.
	reloaded, err := GetVizPage(vpID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !strings.Contains(reloaded.YAMLText, "Renamed Report") {
		t.Fatalf("manifest not rewritten with new name:\n%s", reloaded.YAMLText)
	}
}

func TestVizPageChatPersistence(t *testing.T) {
	vpID, _ := newTestVizPage(t)

	if err := appendVizPageChat(vpID, "user", "add a trend chart"); err != nil {
		t.Fatalf("append user msg: %v", err)
	}
	if err := appendVizPageChat(vpID, "assistant", "done"); err != nil {
		t.Fatalf("append assistant msg: %v", err)
	}
	msgs, err := ListVizPageChatMessages(vpID)
	if err != nil {
		t.Fatalf("list chat: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("unexpected chat thread: %+v", msgs)
	}

	if err := ClearVizPageChat(vpID); err != nil {
		t.Fatalf("clear chat: %v", err)
	}
	msgs, _ = ListVizPageChatMessages(vpID)
	if len(msgs) != 0 {
		t.Fatalf("chat not cleared: %+v", msgs)
	}
}

func TestSetVizPageStatus(t *testing.T) {
	vpID, _ := newTestVizPage(t)
	if err := SetVizPageStatus(vpID, "archived"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	// Archived pages are excluded from the default list but present with includeArchived.
	active, _ := ListVizPages(false)
	if len(active) != 0 {
		t.Fatalf("archived page should not appear in the active list: %+v", active)
	}
	all, _ := ListVizPages(true)
	if len(all) != 1 || all[0].Status != "archived" {
		t.Fatalf("archived page missing from includeArchived list: %+v", all)
	}
	if err := SetVizPageStatus(vpID, "bogus"); err == nil {
		t.Fatal("expected invalid status to be rejected")
	}
}
