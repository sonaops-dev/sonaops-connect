BEGIN;
SET LOCAL TIME ZONE 'America/New_York';
DO $$
DECLARE
  today date := (now() AT TIME ZONE 'UTC')::date;
  cutoff timestamptz := now() - interval '24 hours';
  old_call timestamptz := cutoff - interval '48 hours';
  oldest_call timestamptz := old_call - interval '24 hours';
  developer uuid;
  boundary_removed integer;
  measured jsonb := '{"authentication_us":0,"authorization_us":null,"admission_us":null,
    "request_mapping_us":null,"response_mapping_us":null,"downstream_write_us":null,"attempts":[]}';
BEGIN
  IF EXISTS (
    SELECT today + day_offset FROM generate_series(-1,7) AS days(day_offset)
    EXCEPT SELECT utc_day FROM audit.call_partitions()
  ) THEN
    RAISE EXCEPTION 'Initial UTC partition coverage is missing';
  END IF;
  IF NOT has_function_privilege('sona_server','audit.prepare_call_partitions()','EXECUTE')
    OR NOT has_function_privilege('sona_server','audit.drop_expired_call_partition(integer)','EXECUTE')
    OR NOT has_function_privilege('sona_server','audit.prune_call_boundary(integer)','EXECUTE')
    OR has_function_privilege('sona_server','audit.create_call_partition(date)','EXECUTE')
    OR has_table_privilege('sona_server','audit.calls','DELETE')
    OR has_function_privilege('sona_gateway','audit.prepare_call_partitions()','EXECUTE')
    OR has_function_privilege('sona_gateway','audit.drop_expired_call_partition(integer)','EXECUTE')
    OR has_function_privilege('sona_gateway','audit.prune_call_boundary(integer)','EXECUTE') THEN
    RAISE EXCEPTION 'Call retention privileges are incorrect';
  END IF;

  UPDATE audit.call_retention SET oldest_intact_at=oldest_call;
  PERFORM audit.create_call_partition((oldest_call AT TIME ZONE 'UTC')::date);
  PERFORM audit.create_call_partition((old_call AT TIME ZONE 'UTC')::date);
  INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,
    response_format,latency_ms,outcome,service_observation,termination_reason,write_outcome_unknown)
  SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,v.at,v.id,'','','GET',
         404,'API_NOT_FOUND','unmatched',1,'rejected','ignored','request_rejected',false
  FROM (VALUES (oldest_call,'oldest_partition'), (old_call,'expired_partition'),
               (cutoff - interval '1 microsecond','expired_boundary'),
               (cutoff,'at_cutoff'), (now(),'recent')) AS v(at,id);

  IF NOT EXISTS (
    SELECT FROM audit.calls WHERE request_id='recent'
    AND tableoid = to_regclass('audit.calls_' || to_char(today,'YYYYMMDD'))
  ) THEN
    RAISE EXCEPTION 'Calls did not route to their UTC partition';
  END IF;
  PERFORM audit.drop_expired_call_partition(1);
  IF EXISTS (SELECT FROM audit.calls WHERE request_id='oldest_partition')
    OR NOT EXISTS (SELECT FROM audit.calls WHERE request_id='expired_partition') THEN
    RAISE EXCEPTION 'Partition cleanup must remove only the oldest eligible day';
  END IF;
  PERFORM audit.drop_expired_call_partition(1);
  IF EXISTS (SELECT FROM audit.call_partitions() WHERE utc_day = (old_call AT TIME ZONE 'UTC')::date)
    OR EXISTS (SELECT FROM audit.calls WHERE request_id='expired_partition') THEN
    RAISE EXCEPTION 'Complete expired partition remains';
  END IF;
  boundary_removed := audit.prune_call_boundary(1);
  IF boundary_removed IS DISTINCT FROM 1
    OR EXISTS (SELECT FROM audit.calls WHERE request_id='expired_boundary')
    OR (SELECT count(*) FROM audit.calls WHERE request_id IN ('at_cutoff','recent')) <> 2 THEN
    RAISE EXCEPTION 'Cutoff cleanup did not preserve the exact boundary, removed %', boundary_removed;
  END IF;
  IF (SELECT oldest_intact_at FROM audit.call_retention) IS DISTINCT FROM cutoff
    OR audit.call_history_since(now(), 90) IS DISTINCT FROM cutoff THEN
    RAISE EXCEPTION 'Increasing retention claimed history already deleted at the cutoff';
  END IF;

  INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,
    response_format,latency_ms,outcome,service_observation,termination_reason,write_outcome_unknown)
  SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,
         cutoff - interval '1 microsecond','backlog-' || i,'','','GET',
         404,'API_NOT_FOUND','unmatched',1,'rejected','ignored','request_rejected',false
  FROM generate_series(1,5007) AS backlog(i);
  boundary_removed := audit.prune_call_boundary(1);
  IF boundary_removed IS DISTINCT FROM 5000
    OR (SELECT count(*) FROM audit.calls WHERE request_id LIKE 'backlog-%') <> 7 THEN
    RAISE EXCEPTION 'Boundary backlog exceeded its first batch limit, removed %', boundary_removed;
  END IF;

  INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,status,code,
    response_format,latency_ms,outcome,service_observation,termination_reason,write_outcome_unknown)
  VALUES (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,
          now(),'during-prune','','','GET',404,'API_NOT_FOUND','unmatched',1,'rejected',
          'ignored','request_rejected',false);
  boundary_removed := audit.prune_call_boundary(1);
  IF boundary_removed IS DISTINCT FROM 7
    OR EXISTS (SELECT FROM audit.calls WHERE request_id LIKE 'backlog-%')
    OR (SELECT count(*) FROM audit.calls WHERE request_id IN ('at_cutoff','recent','during-prune')) <> 3
    OR audit.call_history_since(now(), 90) IS DISTINCT FROM cutoff THEN
    RAISE EXCEPTION 'Boundary cleanup lost retained history or failed to drain the backlog';
  END IF;

  INSERT INTO management.developers(name,kind) VALUES ('Grant retention', 'organization') RETURNING id INTO developer;
  INSERT INTO management.grant_previews(revision,actor,developer_id,generation,preview,expires_at) VALUES
    ('expired', 'retention', developer, 1, '{}', now() - interval '1 minute'),
    ('current', 'retention', developer, 1, '{}', now() + interval '1 minute');
  PERFORM management.prune_temporary_state();
  IF EXISTS (SELECT FROM management.grant_previews WHERE revision='expired')
    OR NOT EXISTS (SELECT FROM management.grant_previews WHERE revision='current') THEN
    RAISE EXCEPTION 'Grant preview retention did not respect expiration';
  END IF;
END $$;
ROLLBACK;
