import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { apiClient } from '../../api';
import { useSession } from '../../context/SessionContext';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n, type TranslationKey } from '../../i18n';
import { useCopyText } from '../../lib/copyText';
import { loadRetry } from '../../lib/loadRetry';
import {
  MEMBER_SYSTEMS,
  NETBIRD_INSTALL_PAGES,
  currentBrowserSystem,
  isMemberSystem,
  netbirdUpCommand,
  type MemberSystem,
} from '../../lib/memberSystem';

const SYSTEM_LABEL: Readonly<Record<MemberSystem, TranslationKey>> = {
  windows: 'member.gettingStarted.os.windows',
  macos: 'member.gettingStarted.os.macos',
  linux: 'member.gettingStarted.os.linux',
  ios: 'member.gettingStarted.os.ios',
  android: 'member.gettingStarted.os.android',
};

// Install, point the app at this service, sign in, choose an exit (§7.3).
const SYSTEM_STEPS: Readonly<
  Record<
    MemberSystem,
    readonly [TranslationKey, TranslationKey, TranslationKey, TranslationKey]
  >
> = {
  windows: [
    'member.gettingStarted.windows.install',
    'member.gettingStarted.windows.server',
    'member.gettingStarted.windows.connect',
    'member.gettingStarted.windows.exit',
  ],
  macos: [
    'member.gettingStarted.macos.install',
    'member.gettingStarted.macos.server',
    'member.gettingStarted.macos.connect',
    'member.gettingStarted.macos.exit',
  ],
  linux: [
    'member.gettingStarted.linux.install',
    'member.gettingStarted.linux.server',
    'member.gettingStarted.linux.connect',
    'member.gettingStarted.linux.exit',
  ],
  ios: [
    'member.gettingStarted.ios.install',
    'member.gettingStarted.ios.server',
    'member.gettingStarted.ios.connect',
    'member.gettingStarted.ios.exit',
  ],
  android: [
    'member.gettingStarted.android.install',
    'member.gettingStarted.android.server',
    'member.gettingStarted.android.connect',
    'member.gettingStarted.android.exit',
  ],
};

export function MemberGettingStartedPage(): React.ReactElement {
  const { t } = useI18n();
  const { persona } = useSession();
  // The system this browser runs on, read once; the member can choose another.
  const [browserSystem] = useState<MemberSystem | null>(currentBrowserSystem);
  const [selectedSystem, setSelectedSystem] = useState<MemberSystem | null>(
    browserSystem,
  );
  const urlCopy = useCopyText();
  const commandCopy = useCopyText();

  const selfQuery = useQuery({
    queryKey: ['member', 'me', persona],
    queryFn: () => apiClient.getMemberSelf(),
  });

  if (!selfQuery.data && selfQuery.error) {
    return (
      <div data-testid="member-getting-started-page">
        <div className="page-header">
          <div>
            <h1>{t('nav.member.gettingStarted')}</h1>
          </div>
        </div>
        <ApiErrorAlert
          error={selfQuery.error}
          testId="member-getting-started-error"
          onRetry={loadRetry(selfQuery.error, selfQuery.refetch)}
        />
      </div>
    );
  }

  if (selfQuery.isLoading || !selfQuery.data) {
    return (
      <div className="card" role="status">
        {t('member.gettingStarted.loading')}
      </div>
    );
  }

  // The operator's own NetBird management address; a server older than
  // contract revision 17 sends none (§7.3).
  const managementUrl = selfQuery.data.connection?.management_url;

  return (
    <div data-testid="member-getting-started-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.member.gettingStarted')}</h1>
          <p className="page-subtitle">{t('member.gettingStarted.subtitle')}</p>
        </div>
      </div>

      {/* Mandatory No Always-On / Kill-Switch Disclosure (§7.3) */}
      <div
        className="alert alert-warning"
        role="note"
        data-testid="no-kill-switch-disclosure"
      >
        <div style={{ fontWeight: 700 }}>
          {t('member.gettingStarted.killSwitchWarningTitle')}
        </div>
        <div style={{ marginTop: '0.25rem' }}>
          {t('member.gettingStarted.killSwitchWarningBody')}
        </div>
      </div>

      {/* Self-hosted Management URL */}
      <section className="card">
        <h2>{t('member.gettingStarted.mgmtUrlLabel')}</h2>
        {managementUrl ? (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: '0.75rem',
              flexWrap: 'wrap',
              marginTop: '0.75rem',
            }}
          >
            <code
              className="mono"
              style={{
                background: 'var(--bg-subtle)',
                padding: '0.5rem 0.75rem',
                borderRadius: 'var(--radius-sm)',
                fontWeight: 600,
              }}
              data-testid="management-url-code"
            >
              {managementUrl}
            </code>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="copy-mgmt-url-btn"
              onClick={() => void urlCopy.copy(managementUrl)}
            >
              {urlCopy.state === 'copied'
                ? t('common.copied')
                : t('member.gettingStarted.copyUrlBtn')}
            </button>
            {urlCopy.state === 'failed' && (
              <div
                className="alert alert-warning"
                role="alert"
                style={{ flexBasis: '100%' }}
                data-testid="copy-mgmt-url-failed"
              >
                {t('member.gettingStarted.copyUrlFailed')}
              </div>
            )}
          </div>
        ) : (
          <p data-testid="management-url-missing">
            {t('member.gettingStarted.mgmtUrlMissing')}
          </p>
        )}
      </section>

      {/* Steps for the system the member is setting up */}
      <section className="card" data-testid="setup-steps">
        <h2>{t('member.gettingStarted.stepsTitle')}</h2>
        <div className="form-group" style={{ maxWidth: '300px' }}>
          <label htmlFor="os-platform-select">
            {t('member.gettingStarted.osSelectLabel')}
          </label>
          <select
            id="os-platform-select"
            data-testid="os-platform-select"
            value={selectedSystem ?? ''}
            aria-describedby={
              selectedSystem !== null && selectedSystem === browserSystem
                ? 'os-picked-from-browser'
                : undefined
            }
            onChange={(e) => {
              const value = e.target.value;
              setSelectedSystem(isMemberSystem(value) ? value : null);
              commandCopy.reset();
            }}
          >
            {selectedSystem === null && (
              <option value="" disabled>
                {t('member.gettingStarted.osChoose')}
              </option>
            )}
            {MEMBER_SYSTEMS.map((system) => (
              <option key={system} value={system}>
                {t(SYSTEM_LABEL[system])}
              </option>
            ))}
          </select>
          {selectedSystem !== null && selectedSystem === browserSystem && (
            <p
              id="os-picked-from-browser"
              className="text-muted"
              data-testid="os-picked-from-browser"
            >
              {t('member.gettingStarted.osPickedFromBrowser')}
            </p>
          )}
        </div>

        {selectedSystem === null ? (
          <p data-testid="os-unknown">{t('member.gettingStarted.osUnknown')}</p>
        ) : (
          <>
            <ol
              style={{ paddingLeft: '1.25rem', lineHeight: 1.8 }}
              data-testid={`setup-steps-${selectedSystem}`}
            >
              {SYSTEM_STEPS[selectedSystem].map((key, index) => (
                <li key={key}>
                  {t(key)}
                  {index === 0 && (
                    <>
                      {' '}
                      <a
                        href={NETBIRD_INSTALL_PAGES[selectedSystem]}
                        target="_blank"
                        rel="noopener noreferrer"
                        data-testid="netbird-install-page-link"
                      >
                        {t('member.gettingStarted.installPage')}
                      </a>
                    </>
                  )}
                </li>
              ))}
            </ol>

            {selectedSystem === 'linux' && (
              <div data-testid="linux-command">
                <h3>{t('member.gettingStarted.linuxCommandLabel')}</h3>
                {managementUrl ? (
                  <>
                    <pre className="code-box" data-testid="linux-command-code">
                      {netbirdUpCommand(managementUrl)}
                    </pre>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      data-testid="copy-linux-command-btn"
                      onClick={() =>
                        void commandCopy.copy(netbirdUpCommand(managementUrl))
                      }
                    >
                      {commandCopy.state === 'copied'
                        ? t('common.copied')
                        : t('member.gettingStarted.copyCommandBtn')}
                    </button>
                    {commandCopy.state === 'failed' && (
                      <div
                        className="alert alert-warning"
                        role="alert"
                        style={{ marginTop: '0.75rem' }}
                        data-testid="copy-linux-command-failed"
                      >
                        {t('member.gettingStarted.copyCommandFailed')}
                      </div>
                    )}
                  </>
                ) : (
                  <p data-testid="linux-command-missing">
                    {t('member.gettingStarted.linuxCommandMissing')}
                  </p>
                )}
              </div>
            )}

            {/* The app lists exits by their route network ID (§18.5). */}
            <div data-testid="exit-names">
              <p data-testid="exit-names-note">{t('member.gettingStarted.exitNames')}</p>
              <Link
                to="/member/exits"
                className="btn btn-secondary"
                data-testid="exit-names-link"
              >
                {t('nav.member.exits')}
              </Link>
            </div>

            <p className="text-muted" data-testid="app-labels-note">
              {t('member.gettingStarted.appLabelsNote')}
            </p>
          </>
        )}

        {selectedSystem === 'android' && (
          <div
            className="alert alert-info"
            style={{ marginTop: '1rem', marginBottom: 0 }}
            data-testid="android-private-dns-warning"
          >
            {t('member.gettingStarted.androidPrivateDnsWarning')}
          </div>
        )}
      </section>

      {/* Revoking a lost or replaced device, then setting up the new one (§18.5) */}
      <section className="card" data-testid="device-replace">
        <h2>{t('member.gettingStarted.replaceTitle')}</h2>
        <p data-testid="device-replace-body">{t('member.gettingStarted.replaceBody')}</p>
        <Link
          to="/member/devices"
          className="btn btn-secondary"
          data-testid="device-replace-link"
        >
          {t('nav.member.devices')}
        </Link>
      </section>
    </div>
  );
}
