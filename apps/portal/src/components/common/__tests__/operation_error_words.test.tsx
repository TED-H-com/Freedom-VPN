import { cleanup, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { OperationResource } from '../../../api';
import { I18nProvider } from '../../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../../mocks/data';
import { OperationBanner } from '../OperationBanner';

// A failed change first says what the failure means and what to do, then
// gives its error code and operation ID for looking it up (§18.3).
const SERVER_MESSAGE = 'Required operation step failed; quote the operation ID.';

function finishedChange(
  status: OperationResource['status'],
  code: NonNullable<OperationResource['error']>['code'] | null,
): OperationResource {
  const op = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation);
  op.kind = 'member.suspend';
  op.status = status;
  op.completed_at = '2026-10-28T16:01:00Z';
  op.steps = [
    {
      name: 'netbird',
      status: 'succeeded',
      required: true,
      observed_at: '2026-10-28T16:00:05Z',
      error_code: null,
      message: null,
    },
    {
      name: 'nodes',
      status: code ? 'failed' : 'succeeded',
      required: true,
      observed_at: '2026-10-28T16:01:00Z',
      error_code: code,
      message: code ? 'Step failed; quote the operation ID.' : null,
    },
  ];
  op.error = code ? { code, message: SERVER_MESSAGE } : null;
  return op;
}

function renderBanner(
  op: OperationResource,
  locale: 'zh-TW' | 'en',
  scope: 'admin' | 'member' = 'admin',
  receiptOnly = false,
) {
  return render(
    <I18nProvider initialLocale={locale}>
      <OperationBanner operation={op} scope={scope} receiptOnly={receiptOnly} />
    </I18nProvider>,
  );
}

const WORDS: [
  locale: 'zh-TW' | 'en',
  dependency: string,
  node: string,
  codeLabel: string,
][] = [
  [
    'zh-TW',
    '相關服務暫時無法連線，請稍後再試。',
    '節點目前未通過服務可用性或安全檢查，無法提供轉送服務。',
    '錯誤代碼：',
  ],
  [
    'en',
    'A service we rely on is temporarily unavailable. Please try again shortly.',
    'Node is currently not serviceable and cannot forward member traffic.',
    'Error code: ',
  ],
];

describe('a failed change says what went wrong in words before its code', () => {
  for (const [locale, dependency, node, codeLabel] of WORDS) {
    it(`TestSEC01_AFailedChangeSaysWhatItMeansThenItsCodeAndOperationID_${locale}`, () => {
      const op = finishedChange('failed', 'DEPENDENCY_UNAVAILABLE');
      renderBanner(op, locale);
      const words = screen.getByTestId('operation-error-words');
      const code = screen.getByTestId('operation-error-code');
      expect(words.textContent).toBe(dependency);
      expect(code.textContent).toBe(`${codeLabel}DEPENDENCY_UNAVAILABLE`);

      // The words come first, then the code, then the operation ID.
      const banner = screen.getByTestId('operation-banner');
      const operationId = within(banner).getByText(op.operation_id);
      expect(
        words.compareDocumentPosition(code) & Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      expect(
        code.compareDocumentPosition(operationId) & Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      // The server's own English note is not repeated in words of its own.
      expect(banner).not.toHaveTextContent(SERVER_MESSAGE);
    });

    it(`TestSEC01_APartlyDoneChangeSaysWhatDidNotFinish_${locale}`, () => {
      renderBanner(finishedChange('partially_succeeded', 'NODE_NOT_SERVICEABLE'), locale);
      expect(screen.getByTestId('operation-error-words').textContent).toBe(node);
      expect(screen.getByTestId('operation-error-code').textContent).toBe(
        `${codeLabel}NODE_NOT_SERVICEABLE`,
      );
      // The failed step keeps its own code for reference.
      expect(screen.getByTestId('op-step-nodes')).toHaveTextContent(
        'NODE_NOT_SERVICEABLE',
      );
    });
  }

  it('TestSEC01_AServerFailureAsksForHelpWithTheReference', () => {
    renderBanner(finishedChange('failed', 'INTERNAL_ERROR'), 'en');
    expect(screen.getByTestId('operation-error-words').textContent).toBe(
      'Something went wrong on our side. Try again later, and if it keeps happening, ask for help and give the reference number.',
    );
  });

  it('TestSEC01_OnlyAFinishedFailureShowsAnError', () => {
    for (const status of ['pending', 'running', 'succeeded', 'superseded'] as const) {
      renderBanner(finishedChange(status, 'DEPENDENCY_UNAVAILABLE'), 'en');
      expect(screen.queryByTestId('operation-error')).toBeNull();
      cleanup();
    }
    // A failure the server gave no code for has nothing to look up.
    renderBanner(finishedChange('failed', null), 'en');
    expect(screen.queryByTestId('operation-error')).toBeNull();
    cleanup();
    // A reused receipt says nothing about this change's result.
    renderBanner(finishedChange('failed', 'DEPENDENCY_UNAVAILABLE'), 'en', 'admin', true);
    expect(screen.queryByTestId('operation-error')).toBeNull();
  });

  it('TestMEM01_AMemberSeesTheirOwnWordsAndNoErrorCode', () => {
    renderBanner(finishedChange('failed', 'NODE_NOT_SERVICEABLE'), 'en', 'member');
    const banner = screen.getByTestId('operation-banner');
    expect(screen.queryByTestId('operation-error')).toBeNull();
    expect(banner).not.toHaveTextContent('NODE_NOT_SERVICEABLE');
    expect(banner).not.toHaveTextContent('Node is currently not serviceable');
    expect(screen.getByTestId('operation-status-headline')).toHaveTextContent(
      'This change could not be completed.',
    );
  });
});
