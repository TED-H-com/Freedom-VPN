/**
 * The systems the member setup guide gives steps for, and the one this browser
 * runs on. Members install NetBird's own app (§7.3); the steps follow the
 * official apps' screens as listed in `docs/poc/G1-app-checklist.md`, which
 * records them as not yet tested on real devices.
 */
export type MemberSystem = 'windows' | 'macos' | 'linux' | 'ios' | 'android';

export const MEMBER_SYSTEMS: readonly MemberSystem[] = [
  'windows',
  'macos',
  'linux',
  'ios',
  'android',
];

/** NetBird's own install page for each system; each links to the official app. */
export const NETBIRD_INSTALL_PAGES: Readonly<Record<MemberSystem, string>> = {
  windows: 'https://docs.netbird.io/get-started/install/windows',
  macos: 'https://docs.netbird.io/get-started/install/macos',
  linux: 'https://docs.netbird.io/get-started/install/linux',
  ios: 'https://docs.netbird.io/get-started/install/ios',
  android: 'https://docs.netbird.io/get-started/install/android',
};

export function isMemberSystem(value: string): value is MemberSystem {
  return (MEMBER_SYSTEMS as readonly string[]).includes(value);
}

/** What the guide reads from the browser; a plain object in tests. */
export interface BrowserSystemHints {
  userAgent?: string;
  maxTouchPoints?: number;
  userAgentData?: { platform?: string };
}

const PLATFORM_NAMES: Readonly<Record<string, MemberSystem>> = {
  windows: 'windows',
  macos: 'macos',
  linux: 'linux',
  ios: 'ios',
  android: 'android',
};

/**
 * The system this browser runs on, or null when it cannot tell (for example
 * ChromeOS, which the guide has no steps for). iPadOS asks for desktop pages
 * and names itself a Mac, so a Mac with a touch screen counts as iOS.
 */
export function systemFromBrowser(hints: BrowserSystemHints): MemberSystem | null {
  const platform = hints.userAgentData?.platform?.trim().toLowerCase();
  if (platform) {
    return PLATFORM_NAMES[platform] ?? null;
  }
  const agent = hints.userAgent ?? '';
  if (/iPhone|iPad|iPod/i.test(agent)) return 'ios';
  if (/Android/i.test(agent)) return 'android';
  if (/Macintosh|Mac OS X/i.test(agent)) {
    return (hints.maxTouchPoints ?? 0) > 1 ? 'ios' : 'macos';
  }
  if (/Windows/i.test(agent)) return 'windows';
  if (/CrOS/i.test(agent)) return null;
  if (/Linux|X11/i.test(agent)) return 'linux';
  return null;
}

/** The system of the browser showing the page, read once when the page opens. */
export function currentBrowserSystem(): MemberSystem | null {
  if (typeof navigator === 'undefined') return null;
  const nav = navigator as Navigator & { userAgentData?: { platform?: string } };
  return systemFromBrowser({
    userAgent: nav.userAgent,
    maxTouchPoints: nav.maxTouchPoints,
    userAgentData: nav.userAgentData,
  });
}

/** A value as one shell word: quoted only when it holds anything unusual. */
export function shellWord(value: string): string {
  return /^[A-Za-z0-9:/._~%@+=,-]+$/.test(value)
    ? value
    : `'${value.replace(/'/g, `'\\''`)}'`;
}

/**
 * NetBird's own command for a self-hosted server: it points the client at the
 * address and starts the browser sign-in when the device is not signed in.
 */
export function netbirdUpCommand(managementUrl: string): string {
  return `netbird up --management-url ${shellWord(managementUrl)}`;
}
