import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider, type Locale } from '../../../i18n';
import { ErrorBoundary } from '../ErrorBoundary';

function Fragile({ fail }: { fail: boolean }): React.ReactElement {
  if (fail) throw new Error('render failed: node list was undefined');
  return <p>Screen content</p>;
}

function screenWith(fail: boolean, locale?: Locale): React.ReactElement {
  return (
    <I18nProvider initialLocale={locale}>
      <ErrorBoundary>
        <Fragile fail={fail} />
      </ErrorBoundary>
    </I18nProvider>
  );
}

// The error screen speaks the reader's chosen language, keeps the raw message
// under a details toggle, and lets the reader try the screen again.
describe('TestLocaleParity_ErrorScreenUsesTheChosenLanguage', () => {
  beforeEach(() => {
    // React reports the caught error to the console; keep test output clean.
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows the error screen in Traditional Chinese by default', () => {
    render(screenWith(true));
    const fallback = screen.getByTestId('error-boundary-fallback');
    expect(fallback).toHaveTextContent('這個畫面出了問題');
    expect(fallback).toHaveTextContent('技術細節');
    expect(screen.getByRole('button', { name: '再試一次' })).toBeInTheDocument();
    expect(fallback).not.toHaveTextContent('Unexpected Error');
  });

  it('shows the error screen in English, with the raw message under details', () => {
    render(screenWith(true, 'en'));
    const fallback = screen.getByTestId('error-boundary-fallback');
    expect(fallback).toHaveTextContent('Something went wrong on this screen');
    const details = fallback.querySelector('details');
    expect(details).not.toBeNull();
    expect(details).toHaveTextContent('Technical details');
    expect(details).toHaveTextContent('render failed: node list was undefined');
    expect(fallback).not.toHaveTextContent('這個畫面出了問題');
  });

  it('shows the screen again after the reader tries again', async () => {
    const { rerender } = render(screenWith(true, 'en'));
    rerender(screenWith(false, 'en'));
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(screen.getByText('Screen content')).toBeInTheDocument();
    expect(screen.queryByTestId('error-boundary-fallback')).toBeNull();
  });
});
