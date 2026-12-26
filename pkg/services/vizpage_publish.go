package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"YourQL/pkg/models"
)

// Sentinel errors the UI maps to specific affordances.
var (
	ErrNotConnected = errors.New("not connected to YourQL Online")
	ErrNoCurrentRun = errors.New("the report has no current data — run it before publishing")
)

// PublishOptions controls a publish.
type PublishOptions struct {
	Visibility string // private | unlisted | public (default private)
	Mode       string // snapshot (default) | live
	Consent    bool   // user affirmed the data-upload consent (required for snapshot)
	// OrganizationID targets a specific YourQL Online organization (R12,
	// agreement §2.10). Empty ⇒ the server uses the token's active org.
	OrganizationID string
}

// PublishResult is the outcome surfaced to the UI.
type PublishResult struct {
	RemoteID     string `json:"remote_id"`
	RemoteURL    string `json:"remote_url"`
	BundleHash   string `json:"bundle_hash"`
	Version      int    `json:"version"`
	Status       string `json:"status"` // created | updated
	Mode         string `json:"mode"`
	Visibility   string `json:"visibility"`
	DataUploaded bool   `json:"data_uploaded"`
}

// PublishVizPage builds the bundle and uploads it to YourQL Online. Snapshot
// mode requires consent and a *current* successful run (see
// getCurrentVizPageResult); a stale/no-run page returns ErrNoCurrentRun so the
// caller re-runs before publishing rather than shipping stale rows.
func PublishVizPage(ctx context.Context, id int64, opts PublishOptions) (*PublishResult, error) {
	vp, err := GetVizPage(id)
	if err != nil {
		return nil, err
	}
	// Fail fast when not connected (the publish itself goes through
	// DoAuthedOnline, which also handles refresh-on-401).
	if tok, err := GetOnlineToken(); err != nil {
		return nil, err
	} else if strings.TrimSpace(tok) == "" {
		return nil, ErrNotConnected
	}

	mode := strings.TrimSpace(opts.Mode)
	if mode == "" {
		mode = "snapshot"
	}
	visibility := strings.TrimSpace(opts.Visibility)
	if visibility == "" {
		visibility = "private"
	}

	includeData := mode == "snapshot"
	if includeData {
		if !opts.Consent {
			return nil, errors.New("publishing this report's data requires consent")
		}
		if payload, _ := getCurrentVizPageResult(vp); payload == nil {
			return nil, ErrNoCurrentRun
		}
	}

	// hostShell=true: publish a DATA-FREE shell (see BuildVizPageBundle). Online
	// injects the payload at serve time, so a refresh rewrites data.json only.
	// redactDataSources=true: the published manifest's datasource descriptors carry
	// driver/dialect + prompts only, never host/database (§8.9.9).
	zipData, err := BuildVizPageBundle(id, includeData, true, true)
	if err != nil {
		return nil, err
	}

	var res *PublishBundleResult
	err = DoAuthedOnline(ctx, func(token string) error {
		client := NewOnlineClient(GetOnlineBaseURL(), token)
		var perr error
		res, perr = client.PublishBundle(ctx, vp.BundleHash, slugify(vp.Name)+".zip", opts.OrganizationID, zipData)
		return perr
	})
	if err != nil {
		recordPublication(vp.ID, "", "", vp.BundleHash, mode, visibility, "failed", err.Error())
		return nil, err
	}

	// remote_url is authoritative and org-qualified (agreement R11); do NOT
	// fabricate a flat /p/{id} URL. PublishBundle already errors on an empty one.
	remoteURL := res.RemoteURL
	// The server echoes the recomputed hash (R7); fall back to ours if omitted.
	bundleHash := res.BundleHash
	if bundleHash == "" {
		bundleHash = vp.BundleHash
	}
	recordPublication(vp.ID, res.RemoteID, remoteURL, vp.BundleHash, mode, visibility, "published", "")

	return &PublishResult{
		RemoteID:     res.RemoteID,
		RemoteURL:    remoteURL,
		BundleHash:   bundleHash,
		Version:      res.Version,
		Status:       res.Status,
		Mode:         mode,
		Visibility:   visibility,
		DataUploaded: includeData,
	}, nil
}

// recordPublication upserts the latest publication row for a viz page. Failures
// are recorded too (remote_id ""), so the UI can surface the last error.
func recordPublication(vizPageID int64, remoteID, remoteURL, bundleHash, mode, visibility, status, errMsg string) {
	now := time.Now().UTC()
	var publishedAt any
	if status == "published" {
		publishedAt = now
	}
	var em any
	if errMsg != "" {
		em = errMsg
	}
	_, _ = models.DB.Exec(`
		INSERT INTO viz_page_publications
			(viz_page_id, remote_id, remote_url, bundle_hash, mode, visibility, status, error_message, published_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(viz_page_id, remote_id) DO UPDATE SET
			remote_url = excluded.remote_url,
			bundle_hash = excluded.bundle_hash,
			mode = excluded.mode,
			visibility = excluded.visibility,
			status = excluded.status,
			error_message = excluded.error_message,
			published_at = excluded.published_at,
			updated_at = excluded.updated_at`,
		vizPageID, remoteID, remoteURL, bundleHash, mode, visibility, status, em, publishedAt, now)
}

// GetLatestVizPagePublication returns the most recent publication record for a
// viz page, or nil if it has never been published.
func GetLatestVizPagePublication(vizPageID int64) (*models.VizPagePublication, error) {
	row := models.DB.QueryRow(`
		SELECT id, viz_page_id, remote_url, remote_id, bundle_hash, mode, visibility, status, error_message, published_at, updated_at
		FROM viz_page_publications WHERE viz_page_id = ? ORDER BY updated_at DESC, id DESC LIMIT 1`, vizPageID)
	var p models.VizPagePublication
	err := row.Scan(&p.ID, &p.VizPageID, &p.RemoteURL, &p.RemoteID, &p.BundleHash, &p.Mode, &p.Visibility, &p.Status, &p.ErrorMessage, &p.PublishedAt, &p.UpdatedAt)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return nil, nil
		}
		return nil, fmt.Errorf("get publication: %w", err)
	}
	return &p, nil
}
