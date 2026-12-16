import { describe, expect, it } from 'vitest';
import { mailtoHref } from '../mailto';

describe('TestMEM01_MailLinkOnlyForAPlainAddress', () => {
  it('links a plain address as it is', () => {
    expect(mailtoHref('support@example.com')).toBe('mailto:support@example.com');
    expect(mailtoHref('help.desk@vpn.example.net')).toBe(
      'mailto:help.desk@vpn.example.net',
    );
  });

  it('keeps characters that would start the link fields inside the address', () => {
    expect(mailtoHref('a+b@example.com')).toBe('mailto:a%2Bb@example.com');
    expect(mailtoHref('help?subject=x@example.com')).toBe(
      'mailto:help%3Fsubject%3Dx@example.com',
    );
    expect(mailtoHref('a&b@example.com')).toBe('mailto:a%26b@example.com');
  });

  it('gives no link for an address a mail link cannot carry as it is', () => {
    for (const address of [
      '',
      'support',
      '@example.com',
      'support@',
      'support@localhost',
      '"quoted name"@example.com',
      'support@exa mple.com',
      'support@-example.com',
      'support@example.com?cc=other@example.com',
      'javascript:alert(1)@example.com',
    ]) {
      expect(mailtoHref(address), address).toBeNull();
    }
  });
});
