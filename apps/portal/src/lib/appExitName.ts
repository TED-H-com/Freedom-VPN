import { sha256Hex } from './sha256';

// The name the NetBird apps list an exit under.
//
// NetBird shows an exit by its route's network ID, not by the display name
// the operator gives it. Freedom VPN sets that ID to "fvpn-exit-" and the
// first 24 hex characters of the SHA-256 of the exit ID (stableName in
// internal/netbird/reconcile.go), so it stays the same across renames and
// retries. Both sides pin the same example: TestEXIT02_ in
// internal/netbird and lib/__tests__/app_exit_name.test.ts.
export function appExitName(exitId: string): string {
  return `fvpn-exit-${sha256Hex(exitId).slice(0, 24)}`;
}
