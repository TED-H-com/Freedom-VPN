import type { NodeCheck } from '../api';
import type { TranslationKey } from '../i18n';

// Record makes a check name added to the contract later fail typecheck until
// it has words. The three checks an agent also runs after an update share
// the words the fleet update page already uses for them.
const NODE_CHECK_LABELS: Readonly<Record<NodeCheck['name'], TranslationKey>> = {
  internet_only: 'admin.updates.healthCheck.internetOnly',
  source_binding: 'admin.nodeDetail.checkName.sourceBinding',
  meter_path: 'admin.nodeDetail.checkName.meterPath',
  qos: 'admin.nodeDetail.checkName.qos',
  dns_policy: 'admin.updates.healthCheck.dnsPolicy',
  lease: 'admin.nodeDetail.checkName.lease',
  policy_signature: 'admin.nodeDetail.checkName.policySignature',
  release_supported: 'admin.nodeDetail.checkName.releaseSupported',
  tunnel_probe: 'admin.updates.healthCheck.tunnelProbe',
  storage: 'admin.nodeDetail.checkName.storage',
};

/**
 * The words for one of a node's own checks. A name the portal does not know
 * gives null, and the page then shows the name as control reports it.
 */
export function nodeCheckLabel(code: string): TranslationKey | null {
  return Object.hasOwn(NODE_CHECK_LABELS, code)
    ? (NODE_CHECK_LABELS[code as NodeCheck['name']] ?? null)
    : null;
}
