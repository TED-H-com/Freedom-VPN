/**
 * Test-only controls (simulated conflicts, persona switching, mock fallback IDs)
 * exist only in the mock-API dev server and in unit tests. A production build
 * replaces `import.meta.env.PROD` with `true`, so this is `false` there and the
 * controls are never rendered for real members or admins.
 */
export const MOCK_TOOLS_ENABLED =
  !import.meta.env.PROD &&
  (import.meta.env.VITE_API_MOCK === '1' || import.meta.env.MODE === 'test');
