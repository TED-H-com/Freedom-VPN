import React, { useEffect, useRef, useState } from 'react';
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom';
import { useSession, type MockPersona } from '../../context/SessionContext';
import { useI18n, type Locale, type TranslationKey } from '../../i18n';
import { documentTitle, pageTitleKey, PRODUCT_NAME } from '../../lib/pageTitles';
import { ApiErrorAlert } from '../common/ApiErrorAlert';
import { BrandMark } from './BrandMark';

// Typed, so every option names a persona the mock server knows.
const PERSONA_OPTIONS: ReadonlyArray<readonly [MockPersona, TranslationKey]> = [
  ['admin', 'app.mockSwitcher.admin'],
  ['admin_no_mfa', 'app.mockSwitcher.adminNoMfa'],
  ['anonymous', 'app.mockSwitcher.anonymous'],
  ['member_active', 'app.mockSwitcher.memberActive'],
  ['member_throttled', 'app.mockSwitcher.memberThrottled'],
  ['member_pending_payment', 'app.mockSwitcher.memberPending'],
  ['member_cancel_at_period_end', 'app.mockSwitcher.memberCancelEnd'],
  ['member_grace', 'app.mockSwitcher.memberGrace'],
  ['member_expired', 'app.mockSwitcher.memberExpired'],
  ['member_suspended', 'app.mockSwitcher.memberSuspended'],
];

export function AppLayout(): React.ReactElement {
  const { t, locale, setLocale } = useI18n();
  const {
    session,
    persona,
    switchPersona,
    sessionExpired,
    simulateSessionExpired,
    recoverSession,
    logout,
  } = useSession();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [logoutError, setLogoutError] = useState<unknown>(null);

  // A sign-out that did not finish leaves the browser signed in, so it says so.
  const handleLogout = (): void => {
    setLogoutError(null);
    logout().catch((err: unknown) => {
      setLogoutError(err);
    });
  };

  // The browser tab names the page in the chosen language.
  useEffect(() => {
    const key = pageTitleKey(pathname);
    document.title = documentTitle(key ? t(key) : null);
  }, [pathname, t]);

  // Moving to another page puts focus at the start of the new page, so a
  // keyboard or screen reader user is not left on a link that is no longer
  // what they are reading. The first page, and the start address that only
  // sends the reader on, keep the browser's own focus.
  const mainRef = useRef<HTMLElement>(null);
  const previousPathname = useRef<string | null>(null);
  useEffect(() => {
    const previous = previousPathname.current;
    previousPathname.current = pathname;
    if (previous === null || previous === '/' || previous === pathname) {
      return;
    }
    mainRef.current?.focus();
  }, [pathname]);

  const handlePersonaChange = async (e: React.ChangeEvent<HTMLSelectElement>) => {
    const next = e.target.value as MockPersona;
    await switchPersona(next);
    if (next === 'admin' || next === 'admin_no_mfa') {
      navigate('/admin');
    } else if (next !== 'anonymous') {
      navigate('/member');
    }
  };

  const isAdmin = Boolean(session?.authenticated && session.role === 'admin');

  // On a narrow screen the menu folds behind its Menu button, so a member on a
  // phone sees the page first. The stylesheet decides when it folds; here the
  // button only says whether it is open. Choosing a page closes it.
  const [menuOpen, setMenuOpen] = useState(false);
  const menuButtonRef = useRef<HTMLButtonElement>(null);
  const navRef = useRef<HTMLElement>(null);
  const closeMenu = (): void => setMenuOpen(false);
  useEffect(() => {
    setMenuOpen(false);
  }, [pathname]);
  // Escape from inside the open menu closes it and returns to its button.
  useEffect(() => {
    if (!menuOpen) return undefined;
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== 'Escape') return;
      if (!navRef.current?.contains(document.activeElement)) return;
      setMenuOpen(false);
      menuButtonRef.current?.focus();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [menuOpen]);

  return (
    <div className="app-shell">
      <a href="#main-content" className="skip-link">
        {t('app.skipToMain')}
      </a>

      <header className="top-bar">
        <div className="top-bar-brand">
          <span className="brand-name" data-testid="brand-name">
            <BrandMark />
            {PRODUCT_NAME}
          </span>
          {session?.authenticated && session.role && (
            <span
              className={`badge ${isAdmin ? 'badge-info' : 'badge-success'}`}
              data-testid="session-role-badge"
            >
              {isAdmin ? t('app.role.admin') : t('app.role.member')}
            </span>
          )}
          {session?.authenticated && session.display_label && (
            <span className="mono top-bar-label" data-testid="session-display-label">
              {session.display_label}
            </span>
          )}
        </div>

        <div className="top-bar-controls">
          {!import.meta.env.PROD &&
            (import.meta.env.VITE_API_MOCK === '1' ||
              import.meta.env.MODE === 'test') && (
              <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                <label htmlFor="persona-select" style={{ fontSize: '0.8rem' }}>
                  {t('app.mockSwitcher.label')}
                </label>
                <select
                  id="persona-select"
                  data-testid="persona-switcher"
                  value={persona}
                  onChange={(e) => void handlePersonaChange(e)}
                  style={{ width: 'auto', padding: '0.25rem 0.5rem', fontSize: '0.8rem' }}
                >
                  {PERSONA_OPTIONS.map(([value, label]) => (
                    <option key={value} value={value}>
                      {t(label)}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="simulate-401-btn"
                  onClick={simulateSessionExpired}
                  style={{ padding: '0.25rem 0.5rem', fontSize: '0.75rem' }}
                >
                  {t('app.mockSwitcher.trigger401')}
                </button>
              </div>
            )}

          <div style={{ display: 'flex', alignItems: 'center', gap: '0.4rem' }}>
            <label htmlFor="locale-select" style={{ fontSize: '0.8rem' }}>
              {t('app.language.label')}
            </label>
            <select
              id="locale-select"
              data-testid="locale-switcher"
              value={locale}
              onChange={(e) => setLocale(e.target.value as Locale)}
              style={{ width: 'auto', padding: '0.25rem 0.5rem', fontSize: '0.8rem' }}
            >
              <option value="zh-TW">{t('app.language.zhTW')}</option>
              <option value="en">{t('app.language.en')}</option>
            </select>
          </div>

          {session?.authenticated && (
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="logout-btn"
              onClick={handleLogout}
              style={{ padding: '0.25rem 0.6rem', fontSize: '0.8rem' }}
            >
              {t('app.logout')}
            </button>
          )}
        </div>
      </header>

      {logoutError != null && (
        <div data-testid="logout-failed" style={{ margin: '1rem 1.5rem 0' }}>
          <p className="text-danger" style={{ margin: '0 0 0.5rem', fontWeight: 700 }}>
            {t('app.logoutFailed')}
          </p>
          <ApiErrorAlert
            error={logoutError}
            testId="logout-error"
            onRetry={handleLogout}
          />
        </div>
      )}

      {sessionExpired && (
        <div
          className="alert alert-danger"
          role="alert"
          data-testid="session-expired-banner"
          style={{ margin: '1rem 1.5rem 0' }}
        >
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              flexWrap: 'wrap',
              gap: '0.75rem',
            }}
          >
            <div>
              <strong>{t('auth.sessionExpired.title')}</strong>
              <div>{t('auth.sessionExpired.description')}</div>
            </div>
            <button
              type="button"
              className="btn btn-primary"
              data-testid="relogin-btn"
              onClick={() => void recoverSession()}
            >
              {t('auth.sessionExpired.reloginBtn')}
            </button>
          </div>
        </div>
      )}

      <div className="app-body">
        <nav
          className={menuOpen ? 'sidebar nav-open' : 'sidebar'}
          aria-label={t('app.nav.primary')}
          ref={navRef}
        >
          <button
            type="button"
            className="nav-toggle"
            aria-expanded={menuOpen}
            aria-controls="primary-menu"
            data-testid="menu-toggle"
            ref={menuButtonRef}
            onClick={() => setMenuOpen((open: boolean) => !open)}
          >
            <span className="nav-toggle-icon" aria-hidden="true" />
            {t('app.nav.menu')}
          </button>
          <div id="primary-menu" className="nav-menu">
            {isAdmin && (
              <>
                <div className="nav-section-title">{t('nav.admin.heading')}</div>
                <ul className="nav-list">
                  <li>
                    <NavLink onClick={closeMenu} to="/admin" end>
                      {t('nav.admin.overview')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/nodes" end>
                      {t('nav.admin.nodes')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink
                      onClick={closeMenu}
                      to="/admin/groups"
                      data-testid="nav-admin-groups"
                    >
                      {t('nav.admin.groups')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/nodes/new">
                      {t('nav.admin.addNode')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/updates">
                      {t('nav.admin.updates')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/members">
                      {t('nav.admin.members')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink
                      onClick={closeMenu}
                      to="/admin/devices"
                      data-testid="nav-admin-devices"
                    >
                      {t('nav.admin.devices')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/policies/fup">
                      {t('nav.admin.fup')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/policies/dns">
                      {t('nav.admin.dns')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink onClick={closeMenu} to="/admin/audit">
                      {t('nav.admin.audit')}
                    </NavLink>
                  </li>
                  <li>
                    <NavLink
                      onClick={closeMenu}
                      to="/admin/settings"
                      data-testid="nav-admin-settings"
                    >
                      {t('nav.admin.settings')}
                    </NavLink>
                  </li>
                </ul>
              </>
            )}

            <div className="nav-section-title">{t('nav.member.heading')}</div>
            <ul className="nav-list">
              <li>
                <NavLink onClick={closeMenu} to="/member" end>
                  {t('nav.member.service')}
                </NavLink>
              </li>
              <li>
                <NavLink onClick={closeMenu} to="/member/getting-started">
                  {t('nav.member.gettingStarted')}
                </NavLink>
              </li>
              <li>
                <NavLink onClick={closeMenu} to="/member/exits">
                  {t('nav.member.exits')}
                </NavLink>
              </li>
              <li>
                <NavLink onClick={closeMenu} to="/member/devices">
                  {t('nav.member.devices')}
                </NavLink>
              </li>
              <li>
                <NavLink onClick={closeMenu} to="/member/usage">
                  {t('nav.member.usage')}
                </NavLink>
              </li>
              <li>
                <NavLink onClick={closeMenu} to="/member/billing">
                  {t('nav.member.billing')}
                </NavLink>
              </li>
              <li>
                <NavLink onClick={closeMenu} to="/member/dns-protection">
                  {t('nav.member.dnsProtection')}
                </NavLink>
              </li>
            </ul>
          </div>
        </nav>

        <main id="main-content" className="main-content" tabIndex={-1} ref={mainRef}>
          <Outlet />
        </main>
      </div>

      <footer className="app-footer">{t('app.footer.securityNote')}</footer>
    </div>
  );
}
