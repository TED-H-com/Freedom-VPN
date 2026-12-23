// A mail link for an address the operator configured, or null when the
// address is not a plain one that a mail link can carry as it is.

const LOCAL_PART = /^[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+$/;
const DOMAIN =
  /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$/;

export function mailtoHref(address: string): string | null {
  const at = address.lastIndexOf('@');
  if (at <= 0) {
    return null;
  }
  const local = address.slice(0, at);
  const domain = address.slice(at + 1);
  if (!LOCAL_PART.test(local) || !DOMAIN.test(domain)) {
    return null;
  }
  // A ? or & in the local part would otherwise start the link's own fields.
  return `mailto:${encodeURIComponent(local)}@${domain}`;
}
