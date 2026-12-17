import React from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { buildFreshLoginUrl, buildLoginUrl } from '../../api';
import { MemberSupportContact } from '../../components/common/MemberSupportContact';
import { useI18n, type TranslationKey } from '../../i18n';

/** The reasons control names when it refuses a sign-in a browser started. */
export type SignInProblemReason =
  | 'not_finished'
  | 'not_admin'
  | 'admin_mfa'
  | 'too_many'
  | 'closed'
  | 'unavailable';

type NextStep = 'signInAgain' | 'signInAsAdmin' | 'memberPages' | 'none';

interface ProblemText {
  title: TranslationKey;
  body: TranslationKey;
  next: NextStep;
  help: boolean;
}

const PROBLEMS: Record<SignInProblemReason, ProblemText> = {
  not_finished: {
    title: 'signInProblem.notFinished.title',
    body: 'signInProblem.notFinished.body',
    next: 'signInAgain',
    help: false,
  },
  not_admin: {
    title: 'signInProblem.notAdmin.title',
    body: 'signInProblem.notAdmin.body',
    next: 'memberPages',
    help: false,
  },
  admin_mfa: {
    title: 'signInProblem.adminMfa.title',
    body: 'signInProblem.adminMfa.body',
    next: 'signInAsAdmin',
    help: false,
  },
  too_many: {
    title: 'signInProblem.tooMany.title',
    body: 'signInProblem.tooMany.body',
    next: 'signInAgain',
    help: false,
  },
  closed: {
    title: 'signInProblem.closed.title',
    body: 'signInProblem.closed.body',
    next: 'none',
    help: true,
  },
  unavailable: {
    title: 'signInProblem.unavailable.title',
    body: 'signInProblem.unavailable.body',
    next: 'signInAgain',
    help: true,
  },
};

const UNKNOWN_PROBLEM: ProblemText = {
  title: 'signInProblem.notFinished.title',
  body: 'signInProblem.unknown.body',
  next: 'signInAgain',
  help: false,
};

const REQUEST_ID_PATTERN =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function isReason(value: string | null): value is SignInProblemReason {
  return value !== null && Object.prototype.hasOwnProperty.call(PROBLEMS, value);
}

/**
 * Where control sends a browser whose sign-in it refused: what happened, in
 * the reader's language, and the one step that can help. Control passes the
 * reason and its request ID in the address; anything else in the address is
 * ignored, and a reason the portal does not know gets the general answer.
 */
export function SignInProblemPage(): React.ReactElement {
  const { t } = useI18n();
  const [params] = useSearchParams();
  const reason = params.get('reason');
  const problem = isReason(reason) ? PROBLEMS[reason] : UNKNOWN_PROBLEM;
  const request = params.get('request');
  const requestId = request !== null && REQUEST_ID_PATTERN.test(request) ? request : null;

  return (
    <div data-testid="sign-in-problem-page">
      <div className="page-header">
        <div>
          <h1>{t(problem.title)}</h1>
          <p className="page-subtitle" data-testid="sign-in-problem-body">
            {t(problem.body)}
          </p>
        </div>
      </div>
      {problem.help && (
        <p data-testid="sign-in-problem-help">
          <MemberSupportContact email={null} />
        </p>
      )}
      {requestId !== null && (
        <p className="text-muted" data-testid="sign-in-problem-reference">
          {t('api.error.requestIdLabel', { requestId })}
        </p>
      )}
      {problem.next === 'signInAgain' && (
        <a
          href={buildFreshLoginUrl()}
          className="btn btn-primary"
          data-testid="sign-in-problem-next"
        >
          {t('signInProblem.signInAgain')}
        </a>
      )}
      {problem.next === 'signInAsAdmin' && (
        <a
          href={buildLoginUrl('/admin', undefined, 'admin')}
          className="btn btn-primary"
          data-testid="sign-in-problem-next"
        >
          {t('signInProblem.signInAsAdmin')}
        </a>
      )}
      {problem.next === 'memberPages' && (
        <Link to="/member" className="btn btn-primary" data-testid="sign-in-problem-next">
          {t('signInProblem.memberPages')}
        </Link>
      )}
    </div>
  );
}
