package services

import (
	"path/filepath"
	"testing"

	"YourQL/pkg/models"
)

// setupArchiveTestDB spins up an isolated app database for the archive tests.
func setupArchiveTestDB(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := models.ConnectDatabaseAt(filepath.Join(dir, "app.db")); err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	t.Cleanup(func() { models.DB.Close() })
}

func TestArchiveDataSourceLifecycle(t *testing.T) {
	setupArchiveTestDB(t)

	ds, err := CreateDataSource("demo", "sqlite", "", 0, "file.db", "", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// A freshly created data source is not archived.
	fresh, err := GetDataSourceByID(ds.ID)
	if err != nil {
		t.Fatalf("get after create: %v", err)
	}
	if fresh.Archived {
		t.Fatalf("new data source should not be archived")
	}

	// Archive → flag set, and it is still resolvable (existing conversations
	// keep working; only the UI hides it).
	if err := SetDataSourceArchived(ds.ID, true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	got, err := GetDataSourceByID(ds.ID)
	if err != nil {
		t.Fatalf("get after archive: %v", err)
	}
	if !got.Archived {
		t.Fatalf("data source should be archived")
	}

	// The list returns everything (with the flag) so pickers can decide.
	list, err := ListDataSourcesByWorkspace()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || !list[0].Archived {
		t.Fatalf("archived source missing or not flagged in list: %+v", list)
	}

	// An archived source cannot be made the default.
	if err := SetDefaultDataSource(ds.ID); err == nil {
		t.Fatalf("expected SetDefaultDataSource on an archived source to fail")
	}

	// Unarchive → usable again.
	if err := SetDataSourceArchived(ds.ID, false); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if err := SetDefaultDataSource(ds.ID); err != nil {
		t.Fatalf("set default after unarchive: %v", err)
	}

	// ...and the default cannot be archived.
	if err := SetDataSourceArchived(ds.ID, true); err == nil {
		t.Fatalf("expected archiving the default data source to fail")
	}
}

func TestArchiveLLMProviderLifecycle(t *testing.T) {
	setupArchiveTestDB(t)

	p, err := CreateLLMProvider("demo-model", "openai", "gpt-4", "", "", false, "", nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	freshP, err := GetLLMProviderByID(p.ID)
	if err != nil {
		t.Fatalf("get after create: %v", err)
	}
	if freshP.Archived {
		t.Fatalf("new provider should not be archived")
	}

	if err := SetLLMProviderArchived(p.ID, true); err != nil {
		t.Fatalf("archive: %v", err)
	}
	got, err := GetLLMProviderByID(p.ID)
	if err != nil {
		t.Fatalf("get after archive: %v", err)
	}
	if !got.Archived {
		t.Fatalf("provider should be archived")
	}

	list, err := ListLLMProvidersByWorkspace()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || !list[0].Archived {
		t.Fatalf("archived provider missing or not flagged in list: %+v", list)
	}

	if err := SetDefaultLLMProvider(p.ID); err == nil {
		t.Fatalf("expected SetDefaultLLMProvider on an archived provider to fail")
	}

	if err := SetLLMProviderArchived(p.ID, false); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if err := SetDefaultLLMProvider(p.ID); err != nil {
		t.Fatalf("set default after unarchive: %v", err)
	}
	if err := SetLLMProviderArchived(p.ID, true); err == nil {
		t.Fatalf("expected archiving the default provider to fail")
	}
}
