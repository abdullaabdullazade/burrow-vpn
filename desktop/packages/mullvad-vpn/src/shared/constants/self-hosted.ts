// Burrow talks to a self-hosted backend instead of Mullvad's. Features that
// only make sense against Mullvad's services are hidden behind these flags
// rather than removed, so upstream merges stay simple.
export const selfHosted = {
  // "Buy more credit", vouchers and purchase links in notifications.
  hidePurchase: true,
  // Public account creation (accounts are issued with `burrow-admin add`).
  hideAccountCreation: true,
  // Update / unsupported-version notifications that link to Mullvad releases.
  hideUpdateNotifications: true,
  // "New version installed" banner; the bundled changelog is Mullvad's.
  hideChangelogNotification: true,
} as const;
