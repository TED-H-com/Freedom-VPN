import { describe, expect, it } from 'vitest';
import { buildInitialPolicyDefinitions } from '../../mocks/data';
import type { DomainRuleSetPayload, PolicyDefinition, PolicyRevision } from '../types';
import { buildDnsPolicyViewModel, dnsRuleSetTargets } from '../view-models';

const REV_10 = '0a98841d-bd48-4a11-97a4-87c59517157a';
const REV_11 = '1198841d-bd48-4a11-97a4-87c59517157a';
const REV_12 = '2398841d-bd48-4a11-97a4-87c59517157b';
const REV_13 = '3398841d-bd48-4a11-97a4-87c59517157c';

/** The mock rule set: revision 12 active and newest, revision 11 before it. */
function ruleSet(): PolicyDefinition {
  const def = buildInitialPolicyDefinitions().items.find(
    (d) => d.type === 'domain_rule_set',
  );
  if (!def) throw new Error('the mock has no domain rule set');
  return def;
}

function withPendingRevision13(def: PolicyDefinition): PolicyDefinition {
  const active = def.active_revision as PolicyRevision;
  def.latest_revision = {
    ...structuredClone(active),
    revision_id: REV_13,
    revision: '13',
  };
  const summary = def.revisions[0];
  if (!summary) throw new Error('the mock rule set has no revisions');
  def.revisions.unshift({ ...summary, revision_id: REV_13, revision: '13' });
  return def;
}

describe('src/api/view-models dnsRuleSetTargets', () => {
  it('TestDNS_NothingToPublishWhenTheNewestRevisionIsActive', () => {
    expect(dnsRuleSetTargets(ruleSet())).toEqual({
      publish: null,
      rollback: { revision_id: REV_11, revision: '11' },
    });
  });

  it('TestDNS_PublishTargetIsTheNewerPendingRevision', () => {
    expect(dnsRuleSetTargets(withPendingRevision13(ruleSet()))).toEqual({
      publish: { revision_id: REV_13, revision: '13' },
      rollback: { revision_id: REV_11, revision: '11' },
    });
  });

  it('TestDNS_RollBackTargetIsTheNewestRevisionOlderThanTheActiveOne', () => {
    const def = withPendingRevision13(ruleSet());
    const oldest = def.revisions[def.revisions.length - 1];
    if (!oldest) throw new Error('no oldest revision');
    // Listed out of order: the target is chosen by number, never by position.
    def.revisions.push({ ...oldest, revision_id: REV_10, revision: '10' });
    def.revisions.reverse();
    expect(dnsRuleSetTargets(def).rollback).toEqual({
      revision_id: REV_11,
      revision: '11',
    });
  });

  it('TestDNS_NoActiveRevisionMeansNothingToRollBackTo', () => {
    const def = ruleSet();
    def.active_revision_id = null;
    delete def.active_revision;
    expect(dnsRuleSetTargets(def)).toEqual({
      publish: { revision_id: REV_12, revision: '12' },
      rollback: null,
    });
  });

  it('TestDNS_OnlyRevisionHasNothingToRollBackTo', () => {
    const def = ruleSet();
    def.revisions = def.revisions.filter((r) => r.revision_id === REV_12);
    expect(dnsRuleSetTargets(def)).toEqual({ publish: null, rollback: null });
  });
});

describe('src/api/view-models buildDnsPolicyViewModel', () => {
  it('TestDNS_PendingRulesComeFromTheRevisionWaitingToBePublished', () => {
    const policies = buildInitialPolicyDefinitions();
    const plain = buildDnsPolicyViewModel(policies);
    expect(plain?.pending_rules).toBeNull();

    const def = policies.items.find((d) => d.type === 'domain_rule_set');
    if (!def) throw new Error('the mock has no domain rule set');
    withPendingRevision13(def);
    const pending = def.latest_revision?.payload as DomainRuleSetPayload;
    const first = pending.rules[0];
    if (!first) throw new Error('the mock rule set has no rules');
    pending.rules = [{ ...first, rule_id: REV_13, domain: 'tracker.example.org' }];

    const vm = buildDnsPolicyViewModel(policies);
    expect(vm?.pending_rules?.map((r) => r.domain)).toEqual(['tracker.example.org']);
    // The rules in use stay those of the active revision.
    expect(vm?.rules.map((r) => r.domain)).not.toContain('tracker.example.org');
  });

  it('TestDNS_FreshInstallHasNoRuleSetToPublishOrRollBack', () => {
    const policies = buildInitialPolicyDefinitions();
    policies.items = policies.items.filter(
      (d) => d.type !== 'domain_rule_set' && d.type !== 'dns_profile',
    );
    const vm = buildDnsPolicyViewModel(policies);
    expect(vm.rule_set_definition_id).toBeNull();
    expect(vm.rule_set_resource_version).toBeNull();
    expect(vm.desired_revision).toBeNull();
    expect(vm.rules).toEqual([]);
    expect(vm.pending_rules).toBeNull();
    expect(vm.publish_target).toBeNull();
    expect(vm.rollback_target).toBeNull();
    expect(vm.profile_code).toBeNull();
    // Threat feeds are their own policies and still show.
    expect(vm.threat_feeds.length).toBeGreaterThan(0);
  });

  it('TestDNS_RulesWithoutAProfileApplyToEveryProfile', () => {
    const policies = buildInitialPolicyDefinitions();
    policies.items = policies.items.filter((d) => d.type !== 'dns_profile');
    expect(buildDnsPolicyViewModel(policies).profile_code).toBeNull();
  });
});
