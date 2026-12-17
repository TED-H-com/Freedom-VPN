import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '../../api';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { TextWithEmail } from '../../components/common/MemberSupportContact';

export function MemberDnsProtectionPage(): React.ReactElement {
  const { t } = useI18n();
  const { persona } = useSession();
  const selfQuery = useQuery({
    queryKey: ['member', 'me', persona],
    queryFn: () => apiClient.getMemberSelf(),
  });
  // The operator's contact address, when the operator configured one.
  const supportEmail = selfQuery.data?.connection?.support_email;

  return (
    <div data-testid="member-dns-protection-page">
      <header className="page-header">
        <h1>{t('nav.member.dnsProtection')}</h1>
      </header>

      <section
        className="card"
        aria-labelledby="dns-scope-heading"
        data-testid="dns-scope-card"
      >
        <h2 id="dns-scope-heading">{t('member.dns.scopeTitle')}</h2>
        <p>{t('member.dns.scopeBody')}</p>
      </section>

      <section
        className="card alert-warning"
        aria-labelledby="dns-limitations-heading"
        data-testid="dns-limitations-card"
      >
        <h2 id="dns-limitations-heading">{t('member.dns.limitationsTitle')}</h2>
        <p>{t('member.dns.limitationsBody')}</p>
      </section>

      <section className="card" aria-labelledby="dns-false-positive-heading">
        <h2 id="dns-false-positive-heading">{t('member.dns.falsePositiveTitle')}</h2>
        <p data-testid="dns-false-positive-body">
          {supportEmail ? (
            <TextWithEmail
              text={t('member.dns.falsePositiveBody')}
              email={supportEmail}
            />
          ) : (
            t('member.dns.falsePositiveBodyNoEmail')
          )}
        </p>
      </section>
    </div>
  );
}
