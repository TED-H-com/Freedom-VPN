-- +goose Up
-- §16.4: closing an account revokes its eligibility and devices first, then
-- clears its personal fields under the retention policy while the member UUID,
-- ledger, usage and audit links stay. purge_retained gains a closed_members
-- target that does the second half once closed_at is older than the cutoff,
-- and retention_config.closed_member_days is its database minimum.
-- personal_data_cleared_at records the clear; it cannot be unset, and the
-- check keeps a cleared member's personal fields empty.
ALTER TABLE retention_config ADD COLUMN closed_member_days INTEGER NOT NULL DEFAULT 30 CHECK(closed_member_days > 0);
ALTER TABLE members ADD COLUMN personal_data_cleared_at TIMESTAMPTZ,
 ADD CONSTRAINT members_personal_data_cleared CHECK(personal_data_cleared_at IS NULL OR (
  status='closed' AND closed_at IS NOT NULL AND email IS NULL AND display_name='' AND notes='' AND suspension_reason IS NULL));
CREATE TRIGGER members_personal_data_cleared_at BEFORE UPDATE ON members FOR EACH ROW EXECUTE FUNCTION irreversible_timestamps('personal_data_cleared_at');
-- CREATE OR REPLACE preserves the existing owner, EXECUTE grants and function OID.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.purge_retained(target TEXT, cutoff TIMESTAMPTZ, reason TEXT) RETURNS BIGINT
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
DECLARE n BIGINT; earliest TIMESTAMPTZ; column_name TEXT; policy public.retention_config; fleet public.fleet_config; previous TEXT;
BEGIN
 IF reason IS NULL OR length(trim(reason))=0 OR cutoff IS NULL OR NOT isfinite(cutoff) THEN
  RAISE EXCEPTION 'finite cutoff and reason required' USING ERRCODE='22023';
 END IF;
 SELECT * INTO STRICT policy FROM public.retention_config WHERE id='00000000-0000-0000-0000-000000000002' FOR SHARE;
 CASE target
  WHEN 'usage_event_payloads' THEN earliest:=clock_timestamp()-make_interval(days=>policy.raw_usage_days); column_name:='created_at';
  WHEN 'audit_events' THEN earliest:=clock_timestamp()-make_interval(days=>policy.audit_days); column_name:='occurred_at';
  WHEN 'usage_rollups' THEN earliest:=clock_timestamp()-make_interval(months=>policy.rollup_months); column_name:='period_end';
  WHEN 'closed_members' THEN earliest:=clock_timestamp()-make_interval(days=>policy.closed_member_days); column_name:='closed_at';
  ELSE RAISE EXCEPTION 'retention target is not approved' USING ERRCODE='22023';
 END CASE;
 IF cutoff > earliest THEN RAISE EXCEPTION 'cutoff violates retention policy' USING ERRCODE='22023'; END IF;
 previous := current_setting('fvpn.retention_purge',true);
 PERFORM set_config('fvpn.retention_purge','on',true);
 IF target='usage_event_payloads' THEN
  -- Every record needs a complete interval covered by receipts and rollups in
  -- one projection generation/granularity. A single side of a month split is
  -- insufficient. The projector validates the allocation itself (§10.9).
  DELETE FROM public.usage_event_payloads p WHERE p.created_at < cutoff
   AND EXISTS(SELECT 1 FROM public.usage_events e WHERE e.id=p.event_id
    AND e.record_count=(SELECT count(*) FROM public.usage_samples s WHERE s.event_id=e.id)
    AND (e.record_count=0 OR EXISTS(
     SELECT 1 FROM public.usage_samples candidate
     JOIN public.projection_receipts cr ON cr.sample_id=candidate.id
     JOIN public.usage_rollups cu ON cu.member_id=candidate.member_id AND cu.period=cr.period
       AND cu.projection_generation=cr.generation AND cu.metering_version=candidate.metering_version
     WHERE candidate.event_id=e.id AND NOT EXISTS(
      SELECT 1 FROM public.usage_samples s WHERE s.event_id=e.id AND NOT EXISTS(
       SELECT 1 FROM public.projection_receipts r JOIN public.usage_rollups u
        ON u.member_id=s.member_id AND u.period=r.period AND u.projection_generation=r.generation AND u.metering_version=s.metering_version
       WHERE r.sample_id=s.id AND r.projection_name=cr.projection_name AND r.generation=cr.generation
        AND u.granularity=cu.granularity AND NOT u.reconciliation_in_progress AND NOT u.gap
       HAVING range_agg(tstzrange(u.period_start,u.period_end,'[)')) @> tstzrange(s.interval_start,s.interval_end,'[)')
      )
     )
    )));

 ELSIF target='closed_members' THEN
  -- §16.4: a closed account keeps its UUID, ledger, usage and audit links but
  -- loses its personal fields once closed_at is older than the cutoff. A member
  -- with a device still authorized is skipped, so a cleared member never keeps
  -- a device name. Deleting browser sessions is belt and braces: a closed
  -- member's session is already refused and expires on its idle limit.
  WITH cleared AS (
   UPDATE public.members m SET email=NULL, display_name='', notes='', suspension_reason=NULL,
    personal_data_cleared_at=clock_timestamp(), resource_version=m.resource_version+1
   WHERE m.status='closed' AND m.closed_at < cutoff AND m.personal_data_cleared_at IS NULL
    AND NOT EXISTS(SELECT 1 FROM public.member_devices d WHERE d.member_id=m.id AND d.status='authorized')
   RETURNING m.id
  ), devices AS (
   UPDATE public.member_devices d SET name='', resource_version=d.resource_version+1
   FROM cleared c WHERE d.member_id=c.id AND d.name<>''
   RETURNING d.id
  ), sessions AS (
   DELETE FROM public.browser_sessions s USING cleared c WHERE s.member_id=c.id
   RETURNING s.id
  )
  -- Data-modifying CTEs run to completion whether or not the outer query reads them.
  SELECT count(*) INTO n FROM cleared;
 ELSE
  EXECUTE format('DELETE FROM public.%I WHERE %I < $1',target,column_name) USING cutoff;
 END IF;
 IF target<>'closed_members' THEN GET DIAGNOSTICS n=ROW_COUNT; END IF;
 PERFORM set_config('fvpn.retention_purge',coalesce(previous,''),true);
 -- §15.4, §16.4: use the contract's fleet_config ResourceRef; retention_config
 -- is not a ResourceType. Preserve the exact retention settings in the diff.
 SELECT * INTO STRICT fleet FROM public.fleet_config WHERE id='00000000-0000-0000-0000-000000000001' FOR SHARE;
 INSERT INTO public.audit_events(actor,actor_type,action,resource,after_diff,result)
 VALUES('00000000-0000-0000-0000-000000000000','system','retention.purge','fleet_config:' || fleet.id::text,
  jsonb_build_object('schema_version',1,'table',target,'fleet_generation',fleet.generation::text,
   'retention_config',to_jsonb(policy),'cutoff',cutoff,'deleted_rows',n::text,'reason',reason),'succeeded');
 RETURN n;
END $$;
-- +goose StatementEnd

-- +goose Down
-- The previous body is 00006's. Cleared fields stay cleared.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.purge_retained(target TEXT, cutoff TIMESTAMPTZ, reason TEXT) RETURNS BIGINT
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
DECLARE n BIGINT; earliest TIMESTAMPTZ; column_name TEXT; policy public.retention_config; fleet public.fleet_config; previous TEXT;
BEGIN
 IF reason IS NULL OR length(trim(reason))=0 OR cutoff IS NULL OR NOT isfinite(cutoff) THEN
  RAISE EXCEPTION 'finite cutoff and reason required' USING ERRCODE='22023';
 END IF;
 SELECT * INTO STRICT policy FROM public.retention_config WHERE id='00000000-0000-0000-0000-000000000002' FOR SHARE;
 CASE target
  WHEN 'usage_event_payloads' THEN earliest:=clock_timestamp()-make_interval(days=>policy.raw_usage_days); column_name:='created_at';
  WHEN 'audit_events' THEN earliest:=clock_timestamp()-make_interval(days=>policy.audit_days); column_name:='occurred_at';
  WHEN 'usage_rollups' THEN earliest:=clock_timestamp()-make_interval(months=>policy.rollup_months); column_name:='period_end';
  ELSE RAISE EXCEPTION 'retention target is not approved' USING ERRCODE='22023';
 END CASE;
 IF cutoff > earliest THEN RAISE EXCEPTION 'cutoff violates retention policy' USING ERRCODE='22023'; END IF;
 previous := current_setting('fvpn.retention_purge',true);
 PERFORM set_config('fvpn.retention_purge','on',true);
 IF target='usage_event_payloads' THEN
  -- Every record needs a complete interval covered by receipts and rollups in
  -- one projection generation/granularity. A single side of a month split is
  -- insufficient. The projector validates the allocation itself (§10.9).
  DELETE FROM public.usage_event_payloads p WHERE p.created_at < cutoff
   AND EXISTS(SELECT 1 FROM public.usage_events e WHERE e.id=p.event_id
    AND e.record_count=(SELECT count(*) FROM public.usage_samples s WHERE s.event_id=e.id)
    AND (e.record_count=0 OR EXISTS(
     SELECT 1 FROM public.usage_samples candidate
     JOIN public.projection_receipts cr ON cr.sample_id=candidate.id
     JOIN public.usage_rollups cu ON cu.member_id=candidate.member_id AND cu.period=cr.period
       AND cu.projection_generation=cr.generation AND cu.metering_version=candidate.metering_version
     WHERE candidate.event_id=e.id AND NOT EXISTS(
      SELECT 1 FROM public.usage_samples s WHERE s.event_id=e.id AND NOT EXISTS(
       SELECT 1 FROM public.projection_receipts r JOIN public.usage_rollups u
        ON u.member_id=s.member_id AND u.period=r.period AND u.projection_generation=r.generation AND u.metering_version=s.metering_version
       WHERE r.sample_id=s.id AND r.projection_name=cr.projection_name AND r.generation=cr.generation
        AND u.granularity=cu.granularity AND NOT u.reconciliation_in_progress AND NOT u.gap
       HAVING range_agg(tstzrange(u.period_start,u.period_end,'[)')) @> tstzrange(s.interval_start,s.interval_end,'[)')
      )
     )
    )));

 ELSE
  EXECUTE format('DELETE FROM public.%I WHERE %I < $1',target,column_name) USING cutoff;
 END IF;
 GET DIAGNOSTICS n=ROW_COUNT;
 PERFORM set_config('fvpn.retention_purge',coalesce(previous,''),true);
 -- §15.4, §16.4: use the contract's fleet_config ResourceRef; retention_config
 -- is not a ResourceType. Preserve the exact retention settings in the diff.
 SELECT * INTO STRICT fleet FROM public.fleet_config WHERE id='00000000-0000-0000-0000-000000000001' FOR SHARE;
 INSERT INTO public.audit_events(actor,actor_type,action,resource,after_diff,result)
 VALUES('00000000-0000-0000-0000-000000000000','system','retention.purge','fleet_config:' || fleet.id::text,
  jsonb_build_object('schema_version',1,'table',target,'fleet_generation',fleet.generation::text,
   'retention_config',to_jsonb(policy),'cutoff',cutoff,'deleted_rows',n::text,'reason',reason),'succeeded');
 RETURN n;
END $$;
-- +goose StatementEnd
DROP TRIGGER members_personal_data_cleared_at ON members;
ALTER TABLE members DROP CONSTRAINT members_personal_data_cleared, DROP COLUMN personal_data_cleared_at;
ALTER TABLE retention_config DROP COLUMN closed_member_days;
