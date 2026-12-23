import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '../../api';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { mailtoHref } from '../../lib/mailto';

const EMAIL_PLACEHOLDER = '{email}';

/**
 * The address the operator gives members for help (`connection.support_email`
 * on GET /member/me), or null when the operator configured none or the
 * server does not send it yet. It shares the member read the other member
 * pages make. It reads only when nothing has been read yet: a help line shown
 * because that read failed must not start it again, or the page would go back
 * to loading and the failure would show, and read, once more.
 */
export function useMemberSupportEmail(): string | null {
  const { persona } = useSession();
  const selfQuery = useQuery({
    queryKey: ['member', 'me', persona],
    queryFn: () => apiClient.getMemberSelf(),
    refetchOnMount: false,
    retryOnMount: false,
  });
  return selfQuery.data?.connection?.support_email ?? null;
}

/**
 * A translated sentence with the address in place of {email}, as a mail link
 * when it is a plain address.
 */
export function TextWithEmail({
  text,
  email,
}: {
  text: string;
  email: string;
}): React.ReactElement {
  const at = text.indexOf(EMAIL_PLACEHOLDER);
  if (at < 0) {
    return <>{text}</>;
  }
  const href = mailtoHref(email);
  return (
    <>
      {text.slice(0, at)}
      {href ? <a href={href}>{email}</a> : email}
      {text.slice(at + EMAIL_PLACEHOLDER.length)}
    </>
  );
}

/**
 * Where a member gets help: the operator's address when there is one,
 * otherwise the team that runs the service.
 */
export function MemberSupportContact({
  email,
}: {
  email: string | null;
}): React.ReactElement {
  const { t } = useI18n();
  return email ? (
    <TextWithEmail text={t('member.support.email')} email={email} />
  ) : (
    <>{t('member.support.noEmail')}</>
  );
}

/** The help line with the address from the member read, for any member screen. */
export function MemberSupportLine(): React.ReactElement {
  return <MemberSupportContact email={useMemberSupportEmail()} />;
}
