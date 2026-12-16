-- Run against a fresh initialized test database with an owner role; all fixtures roll back.
\set ON_ERROR_STOP on
BEGIN;
DO $$
DECLARE
  upstream_key uuid := gen_random_uuid();
  group_key uuid := gen_random_uuid();
  api_key uuid := gen_random_uuid();
  actor_key uuid := gen_random_uuid();
  developer_key uuid := gen_random_uuid();
  application_key uuid := gen_random_uuid();
  api_revision_key uuid;
  upstream_revision_key uuid;
  change_key uuid;
  release_key bigint;
  document jsonb;
  generation bigint;
  digest_value text := 'sha256:' || repeat('a', 64);
BEGIN
  INSERT INTO management.upstreams(id,name,identifier,draft) VALUES(upstream_key,'Test upstream','test-upstream','{}');
  INSERT INTO management.api_groups(id,key,name) VALUES(group_key,'test-module','Test module');
  document := jsonb_build_object('name','','method','','path','','group_id',group_key,'upstream_id',upstream_key,
    'public_request','{}'::jsonb,'upstream_request','{}'::jsonb,'bindings','[]'::jsonb,'public_response','{}'::jsonb,'outcome','{}'::jsonb);
  INSERT INTO management.apis(id,key,group_id,upstream_id,name,method,path,draft)
    VALUES(api_key,'test-operation',group_key,upstream_key,'','','',document);
  UPDATE management.apis SET draft_generation=99 WHERE id=api_key RETURNING draft_generation INTO generation;
  IF generation<>1 THEN RAISE EXCEPTION 'Draft generation may not be manually advanced'; END IF;
  UPDATE management.apis SET name='Test operation',draft=jsonb_set(draft,'{name}','"Test operation"') WHERE id=api_key;
  SELECT draft_generation INTO generation FROM management.apis WHERE id=api_key;
  IF generation<>2 THEN RAISE EXCEPTION 'Draft content change did not advance generation'; END IF;
  UPDATE management.apis SET enabled=false WHERE id=api_key RETURNING draft_generation INTO generation;
  IF generation<>2 THEN RAISE EXCEPTION 'Availability change advanced content generation'; END IF;
  BEGIN
    UPDATE management.apis SET name='Incorrect',draft=document WHERE id=api_key;
    RAISE EXCEPTION 'Inconsistent mirrored API identity was accepted';
  EXCEPTION WHEN check_violation THEN NULL; END;
END $$;
DO $$
DECLARE
  upstream_key uuid := gen_random_uuid(); group_key uuid := gen_random_uuid(); api_key uuid := gen_random_uuid();
  actor_key uuid := gen_random_uuid(); developer_key uuid := gen_random_uuid(); application_key uuid := gen_random_uuid();
  api_revision_key uuid; upstream_revision_key uuid; change_key uuid; review_key uuid; evidence_key uuid; release_key bigint;
  digest_value text := 'sha256:' || repeat('b',64); generation bigint;
BEGIN
  INSERT INTO management.upstreams(id,name,identifier,draft) VALUES(upstream_key,'Revision upstream','revision-upstream','{}');
  INSERT INTO management.api_groups(id,key,name) VALUES(group_key,'revision-module','Revision module');
  INSERT INTO management.apis(id,key,group_id,upstream_id,name,method,path,draft)
    VALUES(api_key,'revision-operation',group_key,upstream_key,'Operation','GET','/api/test',jsonb_build_object(
      'name','Operation','method','GET','path','/api/test','group_id',group_key,'upstream_id',upstream_key,
      'public_request','{}'::jsonb,'upstream_request','{}'::jsonb,'bindings','[]'::jsonb,'public_response','{}'::jsonb,'outcome','{}'::jsonb));
  INSERT INTO management.upstream_revisions(upstream_id,draft_generation,digest,definition,actor_id)
    VALUES(upstream_key,1,digest_value,'{}',actor_key) RETURNING id INTO upstream_revision_key;
  INSERT INTO management.api_revisions(api_id,draft_generation,digest,definition,compiler_digest,actor_id)
    VALUES(api_key,1,digest_value,'{}',digest_value,actor_key) RETURNING id INTO api_revision_key;
  BEGIN
    UPDATE management.api_revisions SET definition='{"changed":true}' WHERE id=api_revision_key;
    RAISE EXCEPTION 'API revision was mutable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    DELETE FROM management.upstream_revisions WHERE id=upstream_revision_key;
    RAISE EXCEPTION 'Upstream revision was deletable';
  EXCEPTION WHEN check_violation THEN NULL; END;
  INSERT INTO management.change_sets(actor_id,digest,selections,preview,expires_at)
    VALUES(actor_key,digest_value,'[]','{}',now()+interval '1 hour') RETURNING id INTO change_key;
  INSERT INTO management.test_evidence(api_revision_id,candidate_digest,change_set_id,candidate_api_id,upstream_revision_id,upstream_digest,
    policy_digest,compiler_digest,input_digest,result_digest,mode,passed,actor_id,asserted,case_key,successful_case)
    VALUES(api_revision_key,digest_value,change_key,api_key,upstream_revision_key,digest_value,digest_value,digest_value,digest_value,digest_value,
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
    UPDATE management.test_evidence SET passed=false WHERE api_revision_id=api_revision_key;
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
  INSERT INTO gateway.versions(snapshot,actor,note) VALUES('{}',actor_key,'Test release') RETURNING id INTO release_key;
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
    INSERT INTO gateway.instances(instance_id,desired_generation,loaded_generation,snapshot_digest,ready)
      VALUES(gen_random_uuid(),2,1,digest_value,true);
    RAISE EXCEPTION 'Stale instance reported ready';
  EXCEPTION WHEN check_violation THEN NULL; END;
  IF has_table_privilege('sona_gateway','management.api_revisions','UPDATE') OR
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
ROLLBACK;
