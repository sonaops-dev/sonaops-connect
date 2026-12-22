-- Run against a fresh initialized test database with an owner role; all fixtures roll back.
\set ON_ERROR_STOP on
BEGIN;
DO $$
DECLARE
  path text;
BEGIN
  FOREACH path IN ARRAY ARRAY[
    '/api/v1/demo/api/{id}', '/api/v18446744073709551615/orders',
    '/api/v1/demo/资料.json/{id}/{ID}', '/api/v1/' || repeat('资',85) || '.',
    '/api/v1/' || repeat('a',80) || '/' || repeat('资',85) || './' || repeat('b',165) || '.'
  ] LOOP
    IF NOT management.is_business_api_path(path) THEN
      RAISE EXCEPTION 'Canonical public route rejected: %', path;
    END IF;
  END LOOP;
  FOREACH path IN ARRAY ARRAY[
    '/api/demo', '/api/v01/demo', '/api/v18446744073709551616/demo',
    '/api/v1/Api/demo', '/api/v1/demo/V2', '/api/v1/demo//id',
    '/api/v1/demo/{id}/{id}', '/api/v1/{bad.id}', '/api/v1/demo/..',
    '/api/v1/demo/invalid?', '/api/v1/demo/invalid?.json', E'/api/v1/demo/line\n.json',
    '/api/v1/' || repeat('a',81), '/api/v1/' || repeat('资',86) || '.',
    '/api/v1/' || repeat('a',80) || '/' || repeat('资',85) || './' || repeat('b',166) || '.'
  ] LOOP
    IF management.is_business_api_path(path) THEN
      RAISE EXCEPTION 'Invalid public route accepted: %', path;
    END IF;
  END LOOP;
END $$;
DO $$
DECLARE
  product_key uuid := gen_random_uuid();
  service_key uuid := gen_random_uuid();
  group_key uuid := gen_random_uuid();
  api_key uuid := gen_random_uuid();
  actor_key uuid := gen_random_uuid();
  developer_key uuid := gen_random_uuid();
  application_key uuid := gen_random_uuid();
  api_revision_key uuid;
  service_revision_key uuid;
  change_key uuid;
  release_key bigint;
  document jsonb;
  generation bigint;
  edit_version bigint;
  draft_fingerprint bytea;
  digest_value text := 'sha256:' || repeat('a', 64);
BEGIN
  INSERT INTO management.products(id,key,name) VALUES(product_key,'test-product','Test product');
  INSERT INTO management.services(id,owner_product_id,name,identifier,draft)
    VALUES(service_key,product_key,'Test service','test-service','{}');
  UPDATE management.services SET edit_generation=99,draft_generation=99 WHERE id=service_key
    RETURNING edit_generation,draft_generation INTO edit_version,generation;
  IF edit_version<>1 OR generation<>1 THEN RAISE EXCEPTION 'Service generations may not be advanced directly'; END IF;
  UPDATE management.services SET name=repeat('服',120) WHERE id=service_key
    RETURNING edit_generation,draft_generation INTO edit_version,generation;
  IF edit_version<>2 OR generation<>1 THEN RAISE EXCEPTION 'Service metadata advanced the runtime draft'; END IF;
  UPDATE management.services SET draft='{"new":true}' WHERE id=service_key
    RETURNING edit_generation,draft_generation INTO edit_version,generation;
  IF edit_version<>3 OR generation<>2 THEN RAISE EXCEPTION 'Service draft did not advance both generations'; END IF;
  UPDATE management.services SET enabled=false WHERE id=service_key
    RETURNING edit_generation,draft_generation INTO edit_version,generation;
  IF edit_version<>3 OR generation<>2 THEN RAISE EXCEPTION 'Service availability advanced a draft generation'; END IF;
  INSERT INTO management.api_groups(id,product_id,key,name)
    VALUES(group_key,product_key,'test-module','Test module');
  document := jsonb_build_object('request_mode','transform','response_mode','transform','public_request','{}'::jsonb,'service_request','{}'::jsonb,'bindings','[]'::jsonb,'public_response','{}'::jsonb,'outcome','{}'::jsonb);
  INSERT INTO management.apis(id,key,group_id,service_id,name,method,path,draft_definition)
    VALUES(api_key,'test-operation',group_key,service_key,'','','/api/v1/test-operation',document);
  BEGIN
    UPDATE management.apis SET path='/api/test-operation' WHERE id=api_key;
    RAISE EXCEPTION 'An unversioned business path was accepted';
  EXCEPTION WHEN check_violation THEN NULL; END;
  UPDATE management.apis SET draft_generation=99,draft_hash=decode(repeat('00',32),'hex') WHERE id=api_key
    RETURNING draft_generation,draft_hash INTO generation,draft_fingerprint;
  IF generation<>1 OR draft_fingerprint=decode(repeat('00',32),'hex') THEN
    RAISE EXCEPTION 'Draft generation or fingerprint was overwritten';
  END IF;
  UPDATE management.apis SET name='Test operation' WHERE id=api_key;
  SELECT draft_generation INTO generation FROM management.apis WHERE id=api_key;
  IF generation<>2 THEN RAISE EXCEPTION 'Draft content change did not advance generation'; END IF;
  IF NOT EXISTS (SELECT FROM management.apis a WHERE id=api_key
    AND draft_hash=sha256(convert_to(management.api_definition(a)::text,'UTF8')) AND draft_hash<>draft_fingerprint) THEN
    RAISE EXCEPTION 'Draft change did not maintain the canonical fingerprint';
  END IF;
  UPDATE management.apis SET enabled=false WHERE id=api_key RETURNING draft_generation INTO generation;
  IF generation<>2 THEN RAISE EXCEPTION 'Availability change advanced content generation'; END IF;
  BEGIN
    UPDATE management.apis SET draft_definition=document || jsonb_build_object('name','Incorrect') WHERE id=api_key;
    RAISE EXCEPTION 'Duplicated API identity was accepted in the nested definition';
  EXCEPTION WHEN check_violation THEN NULL; END;
END $$;
DO $$
DECLARE
  product_key uuid := gen_random_uuid();
  service_key uuid := gen_random_uuid(); group_key uuid := gen_random_uuid(); api_key uuid := gen_random_uuid();
  actor_key uuid := gen_random_uuid(); developer_key uuid := gen_random_uuid(); application_key uuid := gen_random_uuid();
  api_revision_key uuid; service_revision_key uuid; change_key uuid; review_key uuid; evidence_key uuid; release_key bigint;
  digest_value text := 'sha256:' || repeat('b',64); generation bigint;
BEGIN
  INSERT INTO management.products(id,key,name) VALUES(product_key,'revision-product','Revision product');
  INSERT INTO management.services(id,owner_product_id,name,identifier,draft)
    VALUES(service_key,product_key,'Revision service','revision-service','{}');
  INSERT INTO management.api_groups(id,product_id,key,name)
    VALUES(group_key,product_key,'revision-module','Revision module');
  INSERT INTO management.apis(id,key,group_id,service_id,name,method,path,draft_definition)
    VALUES(api_key,'revision-operation',group_key,service_key,'Operation','GET','/api/v1/test',jsonb_build_object(
      'request_mode','transform','response_mode','transform','public_request','{}'::jsonb,'service_request','{}'::jsonb,'bindings','[]'::jsonb,'public_response','{}'::jsonb,'outcome','{}'::jsonb));
  INSERT INTO management.service_revisions(service_id,draft_generation,digest,definition,actor_id)
    VALUES(service_key,1,digest_value,'{}',actor_key) RETURNING id INTO service_revision_key;
  INSERT INTO management.api_revisions(api_id,draft_generation,digest,definition,compiler_digest,actor_id)
    VALUES(api_key,1,digest_value,'{}',digest_value,actor_key) RETURNING id INTO api_revision_key;
  BEGIN
    UPDATE management.api_revisions SET definition='{"changed":true}' WHERE id=api_revision_key;
    RAISE EXCEPTION 'API revision was mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    DELETE FROM management.service_revisions WHERE id=service_revision_key;
    RAISE EXCEPTION 'Service revision was deletable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  INSERT INTO management.change_sets(actor_id,digest,selections,preview,expires_at)
    VALUES(actor_key,digest_value,'[]','{}',now()+interval '1 hour') RETURNING id INTO change_key;
  INSERT INTO management.test_evidence(api_id,candidate_digest,change_set_id,service_revision_id,service_digest,
    policy_digest,compiler_digest,input_digest,result_digest,mode,passed,actor_id,asserted,case_key,successful_case)
    VALUES(api_key,digest_value,change_key,service_revision_key,digest_value,digest_value,digest_value,digest_value,digest_value,
      'simulate',true,actor_key,true,'independent-success',true) RETURNING id INTO evidence_key;
  INSERT INTO management.change_set_reviews(change_set_id,digest,plan_digest,evidence_ids,actor_id,expires_at)
    VALUES(change_key,digest_value,digest_value,ARRAY[evidence_key],actor_key,now()+interval '1 hour') RETURNING id INTO review_key;
  BEGIN
    UPDATE management.change_set_reviews SET evidence_ids='{}' WHERE id=review_key;
    RAISE EXCEPTION 'Reviewed evidence references were mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    DELETE FROM management.change_set_reviews WHERE id=review_key;
    RAISE EXCEPTION 'Review record was deletable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    UPDATE management.test_evidence SET passed=false WHERE id=evidence_key;
    RAISE EXCEPTION 'Test evidence was mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  INSERT INTO management.developers(id,name,kind) VALUES(developer_key,'Test developer','organization');
  INSERT INTO management.applications(id,developer_id,name) VALUES(application_key,developer_key,'Test application');
  BEGIN
    INSERT INTO management.application_apis(application_id,developer_id,api_id) VALUES(application_key,developer_key,api_key);
    RAISE EXCEPTION 'Application scope exceeded developer grant';
  EXCEPTION WHEN foreign_key_violation THEN NULL; END;
  INSERT INTO management.developer_api_permissions(developer_id,api_id,granted_by) VALUES(developer_key,api_key,actor_key);
  INSERT INTO management.application_apis(application_id,developer_id,api_id) VALUES(application_key,developer_key,api_key);
  DELETE FROM management.developer_api_permissions WHERE developer_id=developer_key AND api_id=api_key;
  IF EXISTS(SELECT FROM management.application_apis WHERE application_id=application_key) THEN
    RAISE EXCEPTION 'Grant revocation did not cascade'; END IF;
  BEGIN
    UPDATE management.change_sets SET preview='{"changed":true}' WHERE id=change_key;
    RAISE EXCEPTION 'Reviewed preview was mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  INSERT INTO gateway.versions(snapshot,kind,actor,actor_type,actor_name,note) VALUES('{}','system',actor_key,'account','Fixture','Test release') RETURNING id INTO release_key;
  UPDATE management.change_sets SET status='published',published_version_id=release_key,published_generation=1 WHERE id=change_key;
  BEGIN
    UPDATE management.change_sets SET published_generation=2 WHERE id=change_key;
    RAISE EXCEPTION 'Published change set was mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    UPDATE gateway.versions SET snapshot='{"changed":true}' WHERE id=release_key;
    RAISE EXCEPTION 'Release snapshot was mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    INSERT INTO gateway.instances(instance_id,instance_name,desired_generation,loaded_generation,loaded_version_id,attempted_version_id,snapshot_digest,ready,serving)
      VALUES(gen_random_uuid(),'Test gateway',2,1,release_key,release_key,digest_value,true,true);
    RAISE EXCEPTION 'Stale instance reported ready';
  EXCEPTION WHEN check_violation THEN NULL; END;
  IF has_column_privilege('sona_gateway','gateway.versions','actor_name','SELECT') OR
    has_table_privilege('sona_gateway','management.api_revisions','UPDATE') OR
    has_table_privilege('sona_server','management.api_revisions','UPDATE') OR
    has_table_privilege('sona_gateway','management.test_evidence','SELECT') OR
    has_table_privilege('sona_server','management.change_set_reviews','UPDATE') OR
    has_table_privilege('sona_server','management.change_set_reviews','DELETE') OR
    has_table_privilege('sona_gateway','management.change_set_reviews','SELECT') OR
    has_table_privilege('sona_auth','management.change_set_reviews','SELECT') OR
    NOT has_table_privilege('sona_server','management.change_set_reviews','INSERT') OR
    NOT has_table_privilege('sona_server','management.change_set_reviews','SELECT') THEN
    RAISE EXCEPTION 'Unexpected revision or test evidence privileges'; END IF;
END $$;
DO $$
DECLARE
  actor_key uuid := gen_random_uuid();
  fresh_preview uuid;
  abandoned_preview uuid;
  published_preview uuid;
  abandoned_evidence uuid;
  temporary_evidence uuid;
  retained_evidence uuid;
  api_key uuid;
  api_revision_key uuid;
  service_revision_key uuid;
  release_key bigint;
  old_instance uuid := gen_random_uuid();
  live_instance uuid := gen_random_uuid();
  digest_value text := 'sha256:' || repeat('c', 64);
BEGIN
  SELECT api_id,id INTO api_key,api_revision_key FROM management.api_revisions LIMIT 1;
  SELECT id INTO service_revision_key FROM management.service_revisions LIMIT 1;
  INSERT INTO management.change_sets(actor_id,digest,selections,preview,expires_at)
    VALUES(actor_key,digest_value,'[]','{}',now()+interval '1 hour') RETURNING id INTO fresh_preview;
  INSERT INTO management.change_sets(actor_id,digest,selections,preview,created_at,expires_at)
    VALUES(actor_key,digest_value,'[]','{}',now()-interval '3 days',now()-interval '2 days') RETURNING id INTO abandoned_preview;
  INSERT INTO gateway.versions(snapshot,kind,actor,actor_type,actor_name,note)
    VALUES('{}','system',actor_key,'account','Fixture','Retention release') RETURNING id INTO release_key;
  INSERT INTO management.change_sets(actor_id,digest,selections,preview,status,created_at,expires_at,published_version_id,published_generation)
    VALUES(actor_key,digest_value,'[]','{}','published',now()-interval '3 days',now()-interval '2 days',release_key,1)
    RETURNING id INTO published_preview;
  INSERT INTO management.test_evidence(api_id,candidate_digest,change_set_id,service_revision_id,service_digest,policy_digest,
    compiler_digest,input_digest,result_digest,mode,passed,actor_id)
    VALUES(api_key,digest_value,abandoned_preview,service_revision_key,digest_value,digest_value,digest_value,digest_value,digest_value,
      'simulate',true,actor_key) RETURNING id INTO abandoned_evidence;
  INSERT INTO management.change_set_reviews(change_set_id,digest,plan_digest,evidence_ids,actor_id,expires_at)
    VALUES(abandoned_preview,digest_value,digest_value,ARRAY[abandoned_evidence],actor_key,now()-interval '2 days');
  INSERT INTO management.test_evidence(api_id,api_revision_id,candidate_digest,service_target,service_draft_generation,service_digest,policy_digest,
    compiler_digest,input_digest,result_digest,mode,passed,actor_id,created_at)
    VALUES(api_key,api_revision_key,digest_value,'pending',1,digest_value,digest_value,digest_value,digest_value,digest_value,
      'simulate',true,actor_key,now()-interval '31 days') RETURNING id INTO temporary_evidence;
  INSERT INTO management.test_evidence(api_id,api_revision_id,candidate_digest,service_target,service_draft_generation,service_digest,policy_digest,
    compiler_digest,input_digest,result_digest,mode,passed,actor_id,created_at)
    VALUES(api_key,api_revision_key,digest_value,'pending',1,digest_value,digest_value,digest_value,digest_value,digest_value,
      'simulate',true,actor_key,now()-interval '31 days') RETURNING id INTO retained_evidence;
  INSERT INTO management.change_set_reviews(change_set_id,digest,plan_digest,evidence_ids,actor_id,expires_at)
    VALUES(published_preview,'sha256:' || repeat('d',64),digest_value,ARRAY[retained_evidence],actor_key,now()-interval '2 days');
  INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
    VALUES('operator_account',actor_key,'releases:read','change_set',abandoned_preview,actor_key);
  INSERT INTO gateway.instances(instance_id,instance_name,desired_generation,loaded_generation,snapshot_digest,ready,serving,last_seen_at)
    VALUES(old_instance,'Old gateway',0,0,'',true,false,now()-interval '8 days'), (live_instance,'Live gateway',0,0,'',true,false,now());
  INSERT INTO gateway.release_targets(version_id,instance_id,instance_name,required_generation,deadline,confirmed_at)
    VALUES(release_key,old_instance,'Old gateway',1,now()-interval '8 days',now()-interval '8 days');

  PERFORM management.prune_temporary_state();
  IF EXISTS(SELECT FROM management.change_sets WHERE id=abandoned_preview) OR
    EXISTS(SELECT FROM management.change_set_reviews WHERE change_set_id=abandoned_preview) OR
    EXISTS(SELECT FROM management.test_evidence WHERE id IN (abandoned_evidence,temporary_evidence)) OR
    EXISTS(SELECT FROM management.resource_permissions WHERE resource_id=abandoned_preview) OR
    EXISTS(SELECT FROM gateway.instances WHERE instance_id=old_instance) THEN
    RAISE EXCEPTION 'Expired temporary state was retained';
  END IF;
  IF (SELECT count(*) FROM management.change_sets WHERE id IN (fresh_preview,published_preview))<>2 OR
    NOT EXISTS(SELECT FROM management.change_set_reviews WHERE change_set_id=published_preview) OR
    NOT EXISTS(SELECT FROM management.test_evidence WHERE id=retained_evidence) OR
    NOT EXISTS(SELECT FROM gateway.instances WHERE instance_id=live_instance) OR
    NOT EXISTS(SELECT FROM gateway.release_targets WHERE version_id=release_key AND instance_id=old_instance AND confirmed_at IS NOT NULL) THEN
    RAISE EXCEPTION 'Retention removed current state or published history';
  END IF;
  IF has_table_privilege('sona_server','management.change_sets','DELETE') OR
    NOT has_function_privilege('sona_server','management.prune_temporary_state()','EXECUTE') OR
    has_function_privilege('sona_gateway','management.prune_temporary_state()','EXECUTE') OR
    has_function_privilege('sona_auth','management.prune_temporary_state()','EXECUTE') THEN
    RAISE EXCEPTION 'Unexpected retention permission';
  END IF;
END $$;
DO $$
DECLARE
  developer_key uuid := gen_random_uuid();
  application_key uuid := gen_random_uuid();
  api_key uuid := gen_random_uuid();
  first_at timestamptz := now() - interval '30 days';
  measured jsonb := '{"authentication_us":0,"authorization_us":null,"admission_us":null,
    "request_mapping_us":null,"response_mapping_us":null,"downstream_write_us":null,"attempts":[]}';
BEGIN
  IF has_column_privilege('sona_server','management.applications','first_success_at','UPDATE')
    OR has_column_privilege('sona_server','management.applications','first_success_at','INSERT')
    OR NOT has_function_privilege('sona_gateway','gateway.record_application_successes(uuid[],timestamptz[])','EXECUTE')
    OR has_function_privilege('sona_server','gateway.record_application_successes(uuid[],timestamptz[])','EXECUTE')
    OR has_column_privilege('sona_server','auth.credentials','digest','SELECT')
    OR NOT has_table_privilege('sona_server','auth.credentialed_applications','SELECT')
    OR has_table_privilege('sona_gateway','auth.credentialed_applications','SELECT') THEN
    RAISE EXCEPTION 'Unexpected application milestone or credential permissions';
  END IF;
  PERFORM audit.create_call_partition((first_at AT TIME ZONE 'UTC')::date);
  INSERT INTO management.developers(id,name,kind) VALUES(developer_key,'Call log owner','organization');
  INSERT INTO management.applications(id,developer_id,name) VALUES(application_key,developer_key,'Consumer');
  IF audit.valid_call_timing(measured || '{"cookie":"secret"}')
    OR audit.valid_call_timing(measured - 'authorization_us')
    OR audit.valid_call_timing(measured || '{"admission_us":-1}')
    OR audit.valid_call_timing(measured || '{"attempts":[{"url":"secret"}]}')
    OR audit.valid_call_timing(measured || '{"attempts":[{},{},{},{}]}') THEN
    RAISE EXCEPTION 'Unsafe call timing accepted';
  END IF;
  INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,response_format,status,code,latency_ms,
    outcome,service_observation,termination_reason,write_outcome_unknown) VALUES
    (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,first_at,'rejection',application_key,api_key,'GET','json',200,'DENIED',1,'rejected','success','business_rejected',false),
    (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,first_at,'cancel',application_key,api_key,'GET','websocket',101,'CANCELED',100,'disconnected','ignored','client_disconnected',false),
    (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,first_at,'error',application_key,api_key,'GET','sse',200,'ERROR',500,'service_failure','failure','service_timeout',false);
  IF (SELECT first_success_at FROM management.applications WHERE id=application_key) IS NOT NULL
    OR NOT EXISTS(SELECT FROM audit.calls WHERE protocol='http' AND audit.call_category(outcome,termination_reason)='rejected')
    OR NOT EXISTS(SELECT FROM audit.calls WHERE protocol='websocket' AND audit.call_category(outcome,termination_reason)='canceled')
    OR NOT EXISTS(SELECT FROM audit.calls WHERE protocol='stream' AND audit.call_category(outcome,termination_reason)='errors') THEN
    RAISE EXCEPTION 'Terminal result grouping was inferred from status or response format';
  END IF;
  INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,response_format,status,code,latency_ms,
    outcome,service_observation,termination_reason,write_outcome_unknown) VALUES
    (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,now(),'success',application_key,api_key,'GET','raw',200,'OK',1,'success','success','completed',false);
  INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,request_id,app_id,api_id,method,response_format,status,code,latency_ms,
    outcome,service_observation,termination_reason,write_outcome_unknown) VALUES
    (md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),measured,first_at,'stream',application_key,api_key,'GET','ndjson',200,'OK',5,'success','success','stream_closed',false);
  IF (SELECT first_success_at FROM management.applications WHERE id=application_key) IS NOT NULL THEN
    RAISE EXCEPTION 'Writing call logs also wrote the application milestone';
  END IF;
  DELETE FROM audit.calls WHERE app_id=application_key::text;
  IF NOT EXISTS (SELECT FROM gateway.record_application_successes(ARRAY[application_key], ARRAY[now()]) AS confirmed(id)
    WHERE confirmed.id=application_key) THEN RAISE EXCEPTION 'New application milestone was not confirmed'; END IF;
  IF NOT EXISTS (SELECT FROM gateway.record_application_successes(ARRAY[application_key,application_key], ARRAY[first_at, now()]) AS confirmed(id)
    WHERE confirmed.id=application_key) THEN RAISE EXCEPTION 'Earlier milestone was not confirmed'; END IF;
  IF NOT EXISTS (SELECT FROM gateway.record_application_successes(ARRAY[application_key], ARRAY[now()]) AS confirmed(id)
    WHERE confirmed.id=application_key) THEN RAISE EXCEPTION 'Already recorded milestone was not confirmed'; END IF;
  IF (SELECT first_success_at FROM management.applications WHERE id=application_key) IS DISTINCT FROM first_at THEN
    RAISE EXCEPTION 'An earlier successful call did not move the milestone, or the update required call logs';
  END IF;
END $$;
DO $$
DECLARE
  owner_id uuid := gen_random_uuid();
  consumer_id uuid := gen_random_uuid();
  owner_group_id uuid := gen_random_uuid();
  consumer_group_id uuid := gen_random_uuid();
  api_key uuid := gen_random_uuid();
  service_key uuid := gen_random_uuid();
  actor_key uuid := gen_random_uuid();
  release_key bigint;
  document jsonb;
  route jsonb;
BEGIN
  INSERT INTO management.products(id,key,name)
    VALUES(owner_id,'shared-owner','Shared owner'),(consumer_id,'shared-consumer','Shared consumer');
  INSERT INTO management.api_groups(id,product_id,key,name)
    VALUES(owner_group_id,owner_id,'shared-owner-api','Shared API'),
          (consumer_group_id,consumer_id,'shared-consumer-api','Shared API');
  INSERT INTO management.services(id,owner_product_id,name,identifier,draft)
    VALUES(service_key,owner_id,'Shared service','shared-service','{}'),
          (gen_random_uuid(),consumer_id,'Shared service','consumer-service','{}');
  document := jsonb_build_object('request_mode','transform','response_mode','transform',
    'public_request','{}'::jsonb,'service_request','{}'::jsonb,
    'bindings','[]'::jsonb,'public_response','{}'::jsonb,'outcome','{}'::jsonb);
  BEGIN
    INSERT INTO management.apis(id,key,group_id,service_id,name,method,path,draft_definition)
      VALUES(api_key,'shared-api',consumer_group_id,service_key,'Retrieve data','GET','/api/v1/shared',document);
    RAISE EXCEPTION 'Draft used a service without a product reference';
  EXCEPTION WHEN foreign_key_violation THEN NULL; END;
  BEGIN
    INSERT INTO management.product_service_references(product_id,service_id) VALUES(owner_id,service_key);
    RAISE EXCEPTION 'A redundant reference to an owned service was accepted';
  EXCEPTION WHEN check_violation THEN NULL; END;
  INSERT INTO management.product_service_references(product_id,service_id) VALUES(consumer_id,service_key);
  INSERT INTO management.apis(id,key,group_id,service_id,name,method,path,draft_definition)
    VALUES(api_key,'shared-api',consumer_group_id,service_key,'Retrieve data','GET','/api/v1/shared',document);
  UPDATE management.apis SET shared_service_product_id=NULL WHERE id=api_key;
  BEGIN
    DELETE FROM management.product_service_references WHERE product_id=consumer_id AND service_id=service_key;
    RAISE EXCEPTION 'A product reference used by a draft was removed';
  EXCEPTION WHEN foreign_key_violation THEN NULL; END;
  BEGIN
    UPDATE management.api_groups SET product_id=owner_id WHERE id=consumer_group_id;
    RAISE EXCEPTION 'An existing group changed its product';
  EXCEPTION WHEN check_violation THEN NULL; END;
  route := jsonb_build_object('id',api_key,'group_id',consumer_group_id,'service_id',service_key,'product_id',consumer_id);
  INSERT INTO gateway.versions(snapshot,kind,actor,actor_type,actor_name,note)
    VALUES(jsonb_build_object('payload',jsonb_build_object('routes',jsonb_build_array(route))),
      'api',actor_key,'account','Fixture','Shared release') RETURNING id INTO release_key;
  UPDATE gateway.active SET version_id=release_key,generation=generation+1;
  UPDATE management.apis SET group_id=owner_group_id
    WHERE id=api_key;
  BEGIN
    DELETE FROM management.product_service_references WHERE product_id=consumer_id AND service_id=service_key;
    RAISE EXCEPTION 'A product reference used by a published API was removed';
  EXCEPTION WHEN foreign_key_violation THEN NULL; END;
  INSERT INTO gateway.versions(snapshot,kind,actor,actor_type,actor_name,note)
    VALUES(jsonb_build_object('payload',jsonb_build_object('routes',jsonb_build_array(route || jsonb_build_object('group_id',owner_group_id)))),
      'api',actor_key,'account','Fixture','Invalid product release') RETURNING id INTO release_key;
  BEGIN
    UPDATE gateway.active SET version_id=release_key,generation=generation+1;
    RAISE EXCEPTION 'An API published with the wrong product';
  EXCEPTION WHEN foreign_key_violation THEN NULL; END;
  INSERT INTO gateway.versions(snapshot,kind,actor,actor_type,actor_name,note)
    VALUES(jsonb_build_object('payload',jsonb_build_object('routes',jsonb_build_array(
      route || jsonb_build_object('product_id',owner_id,'group_id',owner_group_id)))),
      'api',actor_key,'account','Fixture','Owned release') RETURNING id INTO release_key;
  UPDATE gateway.active SET version_id=release_key,generation=generation+1;
  DELETE FROM management.product_service_references WHERE product_id=consumer_id AND service_id=service_key;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'Expected to remove the unused product reference';
  END IF;
  IF has_table_privilege('sona_gateway','management.products','SELECT') OR
     has_table_privilege('sona_auth','management.products','SELECT') OR
     NOT has_table_privilege('sona_server','management.products','SELECT') OR
     NOT has_table_privilege('sona_server','management.product_service_references','DELETE') THEN
    RAISE EXCEPTION 'Unexpected product permissions';
  END IF;
END $$;
ROLLBACK;
