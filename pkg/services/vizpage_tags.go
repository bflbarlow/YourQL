package services

import (
	"database/sql"
	"fmt"
	"strings"

	"YourQL/pkg/models"
)

// validateTagName trims and validates a tag name using the same rules as
// conversation tags, so the two domains share one tag vocabulary.
func validateTagName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("tag name cannot be empty")
	}
	if len(name) > maxTagLength {
		return "", fmt.Errorf("tag name too long (max %d characters)", maxTagLength)
	}
	if strings.Contains(name, ",") || strings.Contains(name, "|") {
		return "", fmt.Errorf("tag name cannot contain commas or pipes")
	}
	return name, nil
}

// AddTagToVizPage adds a tag to a viz page, creating the tag if needed. Tag
// names are shared with conversation tags (one `tags` vocabulary).
func AddTagToVizPage(vizPageID int64, tagName string) error {
	name, err := validateTagName(tagName)
	if err != nil {
		return err
	}
	if _, err := models.DB.Exec("INSERT OR IGNORE INTO tags (name) VALUES (?)", name); err != nil {
		return fmt.Errorf("failed to create tag: %w", err)
	}
	var tagID int64
	if err := models.DB.QueryRow("SELECT id FROM tags WHERE name = ? COLLATE NOCASE", name).Scan(&tagID); err != nil {
		return fmt.Errorf("failed to find tag: %w", err)
	}
	if _, err := models.DB.Exec(
		"INSERT OR IGNORE INTO viz_page_tags (viz_page_id, tag_id) VALUES (?, ?)", vizPageID, tagID); err != nil {
		return fmt.Errorf("failed to associate tag with viz page: %w", err)
	}
	return nil
}

// RemoveTagFromVizPage removes a tag from a viz page and cleans up orphans.
func RemoveTagFromVizPage(vizPageID int64, tagName string) error {
	name := strings.TrimSpace(tagName)
	if name == "" {
		return nil
	}
	var tagID int64
	err := models.DB.QueryRow("SELECT id FROM tags WHERE name = ? COLLATE NOCASE", name).Scan(&tagID)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to find tag: %w", err)
	}
	if _, err := models.DB.Exec(
		"DELETE FROM viz_page_tags WHERE viz_page_id = ? AND tag_id = ?", vizPageID, tagID); err != nil {
		return fmt.Errorf("failed to remove tag from viz page: %w", err)
	}
	cleanupOrphanTags()
	return nil
}

// GetTagsForVizPage returns all tag names for a viz page, sorted.
func GetTagsForVizPage(vizPageID int64) ([]string, error) {
	rows, err := models.DB.Query(
		`SELECT t.name FROM tags t
		 JOIN viz_page_tags vt ON vt.tag_id = t.id
		 WHERE vt.viz_page_id = ?
		 ORDER BY t.name`, vizPageID)
	if err != nil {
		return nil, fmt.Errorf("failed to query viz page tags: %w", err)
	}
	defer rows.Close()
	tags := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		tags = append(tags, name)
	}
	return tags, rows.Err()
}

// SetVizPageTags replaces a viz page's tags with exactly the given set. Used to
// mirror the manifest's `tags` field at create/update time.
func SetVizPageTags(vizPageID int64, names []string) error {
	if _, err := models.DB.Exec("DELETE FROM viz_page_tags WHERE viz_page_id = ?", vizPageID); err != nil {
		return err
	}
	for _, n := range names {
		if err := AddTagToVizPage(vizPageID, n); err != nil {
			return err
		}
	}
	return nil
}

// vizPageTagsByID returns the tags for many viz pages in one query, keyed by id.
func vizPageTagsByID() (map[int64][]string, error) {
	rows, err := models.DB.Query(
		`SELECT vt.viz_page_id, t.name FROM viz_page_tags vt
		 JOIN tags t ON t.id = vt.tag_id
		 ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			continue
		}
		out[id] = append(out[id], name)
	}
	return out, rows.Err()
}
