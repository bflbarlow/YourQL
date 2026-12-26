package services

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"YourQL/pkg/models"
)

// newPromptTestDB installs a fresh in-memory SQLite database with an empty
// agent_loop_config table as models.DB, so GetAgentLoopConfig() returns the
// hardcoded defaults without touching the developer's real database.
func newPromptTestDB(t *testing.T) {
	t.Helper()
	prev := models.DB

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE agent_loop_config (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	models.DB = db
	t.Cleanup(func() {
		models.DB = prev
		db.Close()
	})
}

// wideSchema builds a schema with the given number of tables, each with the
// given number of long-named columns, so a test can force the inlined schema
// past the system-prompt budget.
func wideSchema(tables, cols int) *DataSchema {
	schema := &DataSchema{}
	for ti := 0; ti < tables; ti++ {
		table := TableInfo{Name: fmt.Sprintf("wide_table_%d", ti), RowCount: 1234}
		for ci := 0; ci < cols; ci++ {
			table.Columns = append(table.Columns, ColumnInfo{
				Name:     fmt.Sprintf("a_very_long_column_name_%d_%d", ti, ci),
				DataType: "VARCHAR(255)",
			})
		}
		schema.Tables = append(schema.Tables, table)
	}
	return schema
}

// A schema too large to inline must be replaced by the on-demand schema tools,
// not truncated from the tail — the instructions that follow the schema have to
// survive.
func TestLargeSchemaFallsBackToSchemaTools(t *testing.T) {
	newPromptTestDB(t)
	cfg, err := GetAgentLoopConfig()
	if err != nil {
		t.Fatalf("GetAgentLoopConfig: %v", err)
	}
	conn := &models.DataSource{Type: "sqlite"}
	schema := wideSchema(3, 120)

	if !schemaShouldUseTools(cfg, schema, conn, true, "") {
		t.Fatalf("expected a %d-table wide schema to switch to the on-demand schema tools", len(schema.Tables))
	}

	prompt := buildToolSystemPrompt(schema, true, conn, true, "")
	if len(prompt) > maxSystemPromptChars {
		t.Errorf("prompt is %d chars, over the %d budget", len(prompt), maxSystemPromptChars)
	}
	if !strings.Contains(prompt, "## Available Tables") {
		t.Error("expected the Available Tables section when the schema is not inlined")
	}
	if strings.Contains(prompt, "## Database Schema") {
		t.Error("expected the column-level schema to be omitted")
	}
	if !strings.Contains(prompt, "wide_table_0") {
		t.Error("expected the table list to name the tables")
	}
	if !strings.Contains(prompt, "list_tables") || !strings.Contains(prompt, "describe_table") {
		t.Error("expected the prompt to point at the on-demand schema tools")
	}
	if !strings.Contains(prompt, "## Instructions") {
		t.Error("expected the instructions section to survive (it used to be truncated away)")
	}
}

// A schema that fits must still be inlined, with the schema tools left out.
func TestSmallSchemaIsInlined(t *testing.T) {
	newPromptTestDB(t)
	cfg, err := GetAgentLoopConfig()
	if err != nil {
		t.Fatalf("GetAgentLoopConfig: %v", err)
	}
	conn := &models.DataSource{Type: "sqlite"}
	schema := wideSchema(1, 3)

	if schemaShouldUseTools(cfg, schema, conn, true, "") {
		t.Fatal("a small schema must be inlined, not replaced by tools")
	}

	prompt := buildToolSystemPrompt(schema, true, conn, true, "")
	if !strings.Contains(prompt, "## Database Schema") {
		t.Error("expected the column-level schema to be inlined")
	}
	if strings.Contains(prompt, "## Available Tables") {
		t.Error("did not expect the tools section when the schema is inlined")
	}
	if !strings.Contains(prompt, "a_very_long_column_name_0_0") {
		t.Error("expected the inlined schema to list the columns")
	}
}

// When even the non-schema prose overflows the budget, the prompt is truncated
// with an honest note instead of the old "schema truncated / the user's
// question follows below" message that misled the model.
func TestOversizedBusinessRulesTruncatedHonestly(t *testing.T) {
	newPromptTestDB(t)
	conn := &models.DataSource{Type: "sqlite"}
	if err := conn.SetConfig(&models.DataSourceConfig{
		SystemPrompt: strings.Repeat("This is a long business rule. ", 2000),
	}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	schema := wideSchema(1, 3)

	prompt := buildToolSystemPrompt(schema, true, conn, true, "")
	if len(prompt) > maxSystemPromptChars {
		t.Errorf("prompt is %d chars, over the %d budget", len(prompt), maxSystemPromptChars)
	}
	if !strings.Contains(prompt, "[Note: this system prompt was truncated") {
		t.Error("expected the honest truncation note")
	}
	if strings.Contains(prompt, "the user's question follows below") {
		t.Error("the old misleading truncation note must be gone")
	}
}
