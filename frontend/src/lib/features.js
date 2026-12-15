// Feature flags for the current release.
//
// YourQL Online is built into the app but is NOT launched yet. While
// ONLINE_AVAILABLE is false:
//   * the Account page shows a "Coming Soon" notice instead of sign-in, and
//   * Online-only actions (e.g. the dashboard Publish button) are shown
//     grayed out and disabled.
//
// Flip this to true when YourQL Online ships — no other change is required in
// the UI for the Account page and the publish button to reappear.
export const ONLINE_AVAILABLE = false
