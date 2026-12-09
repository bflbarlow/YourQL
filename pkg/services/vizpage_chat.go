package services

import (
	"context"
	"fmt"
	"strings"

	"YourQL/pkg/models"
	"YourQL/pkg/vizpages"
)

// ListVizPageChatMessages returns a viz page's chat thread, oldest first.
func ListVizPageChatMessages(vizPageID int64) ([]*models.VizPageChatMessage, error) {
	rows, err := models.DB.Query(
		`SELECT id, viz_page_id, role, content, created_at
		 FROM viz_page_chat_messages WHERE viz_page_id = ? ORDER BY id`, vizPageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.VizPageChatMessage{}
	for rows.Next() {
		var m models.VizPageChatMessage
		if err := rows.Scan(&m.ID, &m.VizPageID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

// ClearVizPageChat deletes a viz page's chat thread.
func ClearVizPageChat(vizPageID int64) error {
	_, err := models.DB.Exec("DELETE FROM viz_page_chat_messages WHERE viz_page_id = ?", vizPageID)
	return err
}

func appendVizPageChat(vizPageID int64, role, content string) error {
	_, err := models.DB.Exec(
		"INSERT INTO viz_page_chat_messages (viz_page_id, role, content) VALUES (?, ?, ?)",
		vizPageID, role, content)
	return err
}

// VizPageChatResult is returned after a chat turn.
type VizPageChatResult struct {
	Page       *models.VizPage              `json:"page"`
	Messages   []*models.VizPageChatMessage `json:"messages"`
	Updated    bool                         `json:"updated"`
	Validation []vizpages.ValidationError   `json:"validation,omitempty"`
}

// VizPageChat runs one chat turn against a saved viz page. The user's message is
// appended to the page's thread, the builder is invoked in edit mode with the
// thread as history, and — when the result is a valid bundle — the page is
// updated and the assistant's reply is appended. No SQL is executed here beyond
// the builder's own previews.
func VizPageChat(ctx context.Context, vizPageID int64, providerID int64, userMessage, theme string, onEvent func(VizPageBuilderEvent)) (*VizPageChatResult, error) {
	page, err := GetVizPage(vizPageID)
	if err != nil {
		return nil, err
	}
	msg := strings.TrimSpace(userMessage)
	if msg == "" {
		return nil, fmt.Errorf("message cannot be empty")
	}

	history, err := ListVizPageChatMessages(vizPageID)
	if err != nil {
		return nil, err
	}
	turns := make([]VizPageBuilderTurn, 0, len(history))
	for _, h := range history {
		turns = append(turns, VizPageBuilderTurn{Role: h.Role, Content: h.Content})
	}

	if err := appendVizPageChat(vizPageID, "user", msg); err != nil {
		return nil, err
	}

	var pid *int64
	if providerID > 0 {
		pid = &providerID
	}

	cfg := VizPageBuilderConfig{
		DataSourceID: page.DataSourceID,
		ProviderID:   pid,
		Prompt:       msg,
		Theme:        theme,
		VizPageID:    vizPageID,
		History:      turns,
		Current: &VizPageInput{
			YAMLText: page.YAMLText,
			SQLText:  page.SQLText,
			HTMLText: page.HTMLText,
		},
	}
	res, err := BuildVizPage(ctx, cfg, onEvent)
	if err != nil {
		return nil, err
	}

	updated := false
	reply := ""
	valid := len(res.Validation) == 0 &&
		strings.TrimSpace(res.YAMLText) != "" &&
		strings.TrimSpace(res.SQLText) != "" &&
		strings.TrimSpace(res.HTMLText) != ""
	changed := res.YAMLText != page.YAMLText ||
		res.SQLText != page.SQLText ||
		res.HTMLText != page.HTMLText
	switch {
	case !valid:
		reply = "I couldn't make a valid change — the report still has problems:\n" +
			vizpages.FormatValidationErrors(vizpages.ValidationErrors(res.Validation))
	case !changed:
		reply = "No changes were made — the model did not produce a different report. Try telling me exactly what to change (for example, the control you want, or the layout problem), and I'll update it."
	default:
		if _, err := UpdateVizPage(vizPageID, VizPageInput{
			YAMLText:      res.YAMLText,
			SQLText:       res.SQLText,
			HTMLText:      res.HTMLText,
			LLMProviderID: pid,
		}); err != nil {
			reply = "I couldn't save the change: " + err.Error()
		} else {
			updated = true
		}
	}
	// Prefer the model's own summary only when it actually changed the report.
	if updated && strings.TrimSpace(res.Summary) != "" {
		reply = res.Summary
	}
	if reply == "" {
		if updated {
			reply = "Updated the report."
		} else {
			reply = "No changes were made."
		}
	}
	if err := appendVizPageChat(vizPageID, "assistant", reply); err != nil {
		return nil, err
	}

	msgs, _ := ListVizPageChatMessages(vizPageID)
	fresh, _ := GetVizPage(vizPageID)
	return &VizPageChatResult{Page: fresh, Messages: msgs, Updated: updated, Validation: res.Validation}, nil
}
