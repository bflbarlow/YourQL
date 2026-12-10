package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"YourQL/pkg/models"
	"YourQL/pkg/services"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ---- YourQL Online: account (token-paste auth, agreement R2) ----

// VerifyOnlineToken validates a pasted yql_... token via GET /api/v1/me and, on
// success, stores it plus the non-secret account profile. Emits
// onlineAccountChanged.
func (a *App) VerifyOnlineToken(token string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	state, err := services.VerifyOnlineToken(ctx, token)
	if err != nil {
		if services.IsOnlineCode(err, services.OnlineErrUnauthenticated) {
			// The stored token (if any) is bad/revoked — reflect that to the UI.
			a.emitOnlineAccountChanged()
		}
		return nil, err
	}
	a.emitOnlineAccountChanged()
	return onlineStateMap(state), nil
}

// GetOnlineAccount returns the cached connection state. Never returns the token.
func (a *App) GetOnlineAccount() (map[string]any, error) {
	state, err := services.GetOnlineAccount()
	if err != nil {
		return nil, err
	}
	return onlineStateMap(state), nil
}

// SignInOnline runs the interactive OAuth (PKCE) sign-in flow. It opens the
// system browser and blocks until the loopback redirect completes, the user
// cancels (CancelOnlineSignIn), or it times out. On success it stores the tokens
// + account profile and emits onlineAccountChanged.
func (a *App) SignInOnline() (map[string]any, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	state, err := services.StartOnlineSignIn(ctx, func(authURL string) {
		runtime.BrowserOpenURL(a.ctx, authURL)
	})
	if err != nil {
		a.emitOnlineAccountChanged()
		return nil, err
	}
	a.emitOnlineAccountChanged()
	return onlineStateMap(state), nil
}

// CancelOnlineSignIn aborts an in-progress interactive sign-in, if any.
func (a *App) CancelOnlineSignIn() error {
	services.CancelOnlineSignIn()
	return nil
}

// SignOutOnline revokes the refresh token (best-effort) and clears all local
// online credentials. Emits onlineAccountChanged.
func (a *App) SignOutOnline() error {
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	// Best-effort server-side revoke; sign-out must succeed even if offline.
	_ = services.RevokeOnlineTokens(ctx)
	if err := services.SignOutOnline(); err != nil {
		return err
	}
	a.emitOnlineAccountChanged()
	return nil
}

// OpenOnlineTokenPage opens the web Account page (token creation) in the system
// browser.
func (a *App) OpenOnlineTokenPage() error {
	base := strings.TrimRight(services.GetOnlineBaseURL(), "/")
	runtime.BrowserOpenURL(a.ctx, base+"/account")
	return nil
}

// SetOnlineBaseURL sets/validates a self-host service URL (advanced).
func (a *App) SetOnlineBaseURL(url string) error {
	return services.SetOnlineBaseURL(url)
}

// GetOnlineKeychainSettings reports whether an OS keychain backend exists on this
// platform and whether the user has it enabled for token storage.
func (a *App) GetOnlineKeychainSettings() map[string]any {
	return map[string]any{
		"available": services.OnlineKeychainAvailable(),
		"enabled":   services.OnlineKeychainEnabled(),
	}
}

// SetOnlineKeychainEnabled toggles OS-keychain token storage (macOS opt-out),
// migrating the stored token between the keychain and the local database.
func (a *App) SetOnlineKeychainEnabled(enabled bool) error {
	if err := services.SetOnlineKeychainEnabled(enabled); err != nil {
		return err
	}
	a.emitOnlineAccountChanged()
	return nil
}

// ---- YourQL Online: publishing (agreement §2, §3) ----

// PublishVizPage uploads a snapshot bundle. If the page has no *current* run it
// re-runs the queries first (so a stale page never ships stale rows), then
// builds and uploads the bundle. Emits onlinePublishProgress throughout.
//
// organizationID (R12, agreement §2.10) targets a specific YourQL Online org;
// empty ⇒ the server uses the token's active org.
func (a *App) PublishVizPage(id int64, visibility string, consent bool, organizationID string) (map[string]any, error) {
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()

	if _, err := services.GetOnlineToken(); err != nil {
		return nil, err
	}

	vp, err := services.GetVizPage(id)
	if err != nil {
		return nil, err
	}

	// Ensure a current run for snapshot publishing.
	if !services.VizPageHasCurrentRun(vp) {
		runtime.EventsEmit(a.ctx, "onlinePublishProgress", map[string]any{"viz_page_id": id, "phase": "running"})
		res, rerr := a.RefreshVizPage(id, nil, "publish")
		if rerr != nil {
			runtime.EventsEmit(a.ctx, "onlinePublishProgress", map[string]any{"viz_page_id": id, "phase": "error", "message": rerr.Error()})
			return nil, rerr
		}
		if res != nil && res.Error != nil {
			msg := res.Error.Message
			if msg == "" {
				msg = res.Error.Category
			}
			err := fmt.Errorf("run failed: %s", msg)
			runtime.EventsEmit(a.ctx, "onlinePublishProgress", map[string]any{"viz_page_id": id, "phase": "error", "message": err.Error()})
			return nil, err
		}
	}

	runtime.EventsEmit(a.ctx, "onlinePublishProgress", map[string]any{"viz_page_id": id, "phase": "uploading"})
	pub, err := services.PublishVizPage(ctx, id, services.PublishOptions{
		Visibility:     visibility,
		Mode:           "snapshot",
		Consent:        consent,
		OrganizationID: organizationID,
	})
	if err != nil {
		runtime.EventsEmit(a.ctx, "onlinePublishProgress", map[string]any{"viz_page_id": id, "phase": "error", "message": err.Error()})
		return nil, err
	}
	runtime.EventsEmit(a.ctx, "onlinePublishProgress", map[string]any{"viz_page_id": id, "phase": "done", "remote_url": pub.RemoteURL})
	return map[string]any{
		"remote_id":     pub.RemoteID,
		"remote_url":    pub.RemoteURL,
		"bundle_hash":   pub.BundleHash,
		"version":       pub.Version,
		"status":        pub.Status,
		"mode":          pub.Mode,
		"visibility":    pub.Visibility,
		"data_uploaded": pub.DataUploaded,
	}, nil
}

// GetVizPagePublication returns the latest publish record (URL/status) for the UI.
func (a *App) GetVizPagePublication(id int64) (*models.VizPagePublication, error) {
	return services.GetLatestVizPagePublication(id)
}

// ---- helpers ----

func (a *App) emitOnlineAccountChanged() {
	state, err := services.GetOnlineAccount()
	if err != nil || state == nil {
		runtime.EventsEmit(a.ctx, "onlineAccountChanged", map[string]any{"connected": false})
		return
	}
	payload := map[string]any{"connected": state.Connected}
	if state.Email != "" {
		payload["email"] = state.Email
	}
	if state.Organization != nil {
		payload["organization"] = state.Organization
	}
	if len(state.Organizations) > 0 {
		payload["organizations"] = state.Organizations
	}
	runtime.EventsEmit(a.ctx, "onlineAccountChanged", payload)
}

func onlineStateMap(s *services.OnlineAccountState) map[string]any {
	m := map[string]any{
		"connected":   s.Connected,
		"email":       s.Email,
		"name":        s.Name,
		"role":        s.Role,
		"scopes":      s.Scopes,
		"verified_at": s.VerifiedAt,
		"base_url":    s.BaseURL,
	}
	if s.Organization != nil {
		m["organization"] = s.Organization
	}
	if len(s.Organizations) > 0 {
		m["organizations"] = s.Organizations
	}
	return m
}
