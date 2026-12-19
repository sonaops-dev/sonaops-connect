-- Dedicated empty-baseline checks. All account, grant, and audit fixtures roll back.
\set ON_ERROR_STOP on
BEGIN;
DO $$
DECLARE
  administrator uuid:=gen_random_uuid(); operator_key uuid; subject_id uuid;
  product_key uuid:=gen_random_uuid(); group_key uuid:=gen_random_uuid();
  service_key uuid:=gen_random_uuid(); api_key uuid:=gen_random_uuid();
  full_catalog text[]:=ARRAY[
        'accounts:manage', 'apis:read', 'apis:simulate', 'apis:status',
        'apis:test', 'apis:write', 'applications:read', 'applications:write',
        'audit:read', 'bundles:export', 'bundles:import', 'bundles:read',
        'credentials:rotate', 'developers:read', 'developers:status', 'developers:write',
        'gateway:read', 'grants:write', 'api-groups:read', 'api-groups:write',
        'logs:read', 'overview:read', 'products:read', 'products:share', 'products:write',
        'releases:publish', 'releases:read',
        'releases:review', 'releases:rollback', 'schemas:read', 'schemas:write',
        'schemas:publish', 'settings:read', 'settings:write', 'services:apply',
        'services:read', 'services:restore', 'services:test', 'services:write',
        'events:read', 'events:manage', 'events:publish', 'events:replay', 'inbound:read', 'inbound:write', 'inbound:publish', 'inbound:credentials'
      ];
  before_version bigint; chosen_scopes text[]:=ARRAY['apis:read','developers:write','grants:write'];
  access_context jsonb;
BEGIN
  INSERT INTO management.clients(name,allow_rest,allow_mcp,scopes,requests_per_minute)
    VALUES('Full scope catalog',true,true,full_catalog,600);
  BEGIN
    INSERT INTO management.clients(name,allow_rest,allow_mcp,scopes,requests_per_minute)
      VALUES('Invalid scope catalog',true,false,ARRAY['unknown:scope'],600);
    RAISE EXCEPTION 'Management client accepted an unknown scope';
  EXCEPTION WHEN check_violation THEN NULL; END;
  INSERT INTO auth.accounts(id,email,password_hash,role) VALUES(administrator,'operator-admin@fixture.invalid','admin-hash','admin');
  operator_key:=auth.provision_operator('operator@fixture.invalid',chosen_scopes,administrator,'temporary-hash',now()+interval '1 hour');
  IF NOT EXISTS (SELECT 1 FROM auth.accounts WHERE id=operator_key AND role='operator' AND developer_id IS NULL
     AND scopes=chosen_scopes AND must_change_password AND temporary_password_expires_at>now()) THEN
    RAISE EXCEPTION 'Operator provisioning did not preserve identity and temporary credential constraints';
  END IF;
  access_context:=jsonb_build_object('operator_account_id',operator_key,'scopes',to_jsonb(chosen_scopes));
  IF management.has_operator_permission(operator_key,access_context,ARRAY['apis:read']) THEN
    RAISE EXCEPTION 'Temporary-credential operator obtained management access before setup';
  END IF;
  INSERT INTO auth.sessions(digest,account_id,client_id,expires_at)
    VALUES(decode(repeat('aa',32),'hex'),operator_key,'sonaops-console',now()+interval '1 hour');
  IF EXISTS (SELECT 1 FROM auth.browser_sessions WHERE account_id=operator_key) THEN
    RAISE EXCEPTION 'Pending operator session escaped the browser session filter';
  END IF;
  UPDATE auth.accounts SET must_change_password=false,temporary_password_expires_at=NULL WHERE id=operator_key;
  IF NOT EXISTS(SELECT 1 FROM auth.browser_sessions WHERE account_id=operator_key AND role='operator' AND scopes=chosen_scopes) THEN
    RAISE EXCEPTION 'Activated operator scopes are absent from browser session projection';
  END IF;
  IF NOT management.has_operator_permission(operator_key,access_context,ARRAY['apis:read'])
     OR management.has_operator_permission(operator_key,access_context,ARRAY['apis:write'])
     OR management.has_operator_permission(operator_key,jsonb_build_object('operator_account_id',administrator),ARRAY['apis:read']) THEN
    RAISE EXCEPTION 'Operator scope or actor binding was not enforced';
  END IF;
  IF management.has_operator_permission(operator_key,access_context||jsonb_build_object('operator_issuer','injected','scopes',jsonb_build_array('apis:write')),ARRAY['apis:write']) THEN
    RAISE EXCEPTION 'Mixed source markers bypassed live operator scope constraints';
  END IF;
  BEGIN
    PERFORM auth.provision_operator('escalated@fixture.invalid',ARRAY['apis:write'],operator_key,'hash',now()+interval '1 hour');
    RAISE EXCEPTION 'Operator provisioned a privileged account';
  EXCEPTION WHEN insufficient_privilege THEN NULL; END;
  BEGIN
    PERFORM auth.control_operator_account(operator_key,'set_scopes',NULL,NULL,operator_key,NULL,NULL,ARRAY['apis:write']);
    RAISE EXCEPTION 'Operator expanded their own scopes';
  EXCEPTION WHEN insufficient_privilege THEN NULL; END;

  INSERT INTO management.products(id,key,name) VALUES(product_key,'operator-product','Operator product');
  INSERT INTO management.api_groups(id,product_id,key,name)
    VALUES(group_key,product_key,'operator-fixture','Operator fixture');
  INSERT INTO management.services(id,owner_product_id,name,identifier,draft)
    VALUES(service_key,product_key,'Operator service','operator-service','{}');
  INSERT INTO management.apis(id,key,group_id,service_id,name,method,path,draft)
    VALUES(api_key,'operator-api',group_key,service_key,'Operator API','GET','/api/operator',jsonb_build_object(
      'name','Operator API','method','GET','path','/api/operator','group_id',group_key,'service_id',service_key,
      'request_mode','transform','response_mode','transform','public_request',jsonb_build_object('format','none'),'service_request',jsonb_build_object('format','none'),
      'bindings','[]'::jsonb,'public_response','{}'::jsonb,'outcome','{}'::jsonb));
  BEGIN
    PERFORM auth.provision_developer('Denied developer','denied@fixture.invalid','organization','',ARRAY[api_key],operator_key,'hash',now()+interval '1 hour',access_context);
    RAISE EXCEPTION 'Operator granted an API outside their resource range';
  EXCEPTION WHEN insufficient_privilege THEN NULL; END;
  INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
    VALUES('operator_account',operator_key::text,'grants:write','api',api_key,administrator);
  subject_id:=auth.provision_developer('Allowed developer','allowed@fixture.invalid','organization','',ARRAY[api_key],operator_key,'hash',now()+interval '1 hour',access_context);
  IF NOT EXISTS(SELECT 1 FROM management.developer_api_permissions WHERE developer_id=subject_id AND api_id=api_key)
     OR NOT EXISTS(SELECT 1 FROM audit.events WHERE actor=operator_key::text AND actor_type='operator_account' AND action='developer.created') THEN
    RAISE EXCEPTION 'Explicit operator grant failed or lost its audit identity';
  END IF;
  BEGIN
    UPDATE auth.accounts SET developer_id=subject_id WHERE id=operator_key;
    RAISE EXCEPTION 'Operator identity accepted a developer owner';
  EXCEPTION WHEN check_violation THEN NULL; END;
  BEGIN
    UPDATE auth.accounts SET scopes=ARRAY['apis:write'] WHERE developer_id=subject_id;
    RAISE EXCEPTION 'Developer identity accepted management scopes';
  EXCEPTION WHEN check_violation THEN NULL; END;

  BEGIN
    PERFORM auth.provision_operator('unknown-scope@fixture.invalid',ARRAY['unknown:scope'],administrator,'hash',now()+interval '1 hour');
    RAISE EXCEPTION 'Unknown operator scope was accepted';
  EXCEPTION WHEN check_violation THEN NULL; END;
  PERFORM auth.provision_operator('deny-all@fixture.invalid','{}'::text[],administrator,'hash',now()+interval '1 hour');
  BEGIN
    PERFORM auth.provision_operator('missing-scopes@fixture.invalid',NULL,administrator,'hash',now()+interval '1 hour');
    RAISE EXCEPTION 'Missing scope declaration was accepted';
  EXCEPTION WHEN check_violation THEN NULL; END;
  PERFORM auth.control_operator_account(operator_key,'set_scopes',NULL,NULL,administrator,NULL,NULL,'{}'::text[]);
  IF NOT EXISTS(SELECT 1 FROM auth.accounts WHERE id=operator_key AND cardinality(scopes)=0)
     OR management.has_operator_permission(operator_key,access_context,ARRAY['apis:read']) THEN
    RAISE EXCEPTION 'Empty scopes did not produce an explicit deny-all operator';
  END IF;
  PERFORM auth.control_operator_account(operator_key,'set_scopes',NULL,NULL,administrator,NULL,NULL,chosen_scopes);
  INSERT INTO auth.sessions(digest,account_id,client_id,expires_at)
    VALUES(decode(repeat('cc',32),'hex'),operator_key,'sonaops-console',now()+interval '1 hour');
  SELECT credential_version INTO before_version FROM auth.accounts WHERE id=operator_key;
  INSERT INTO auth.codes(digest,account_id,client_id,redirect_uri,challenge,nonce,credential_version,expires_at)
    VALUES(decode(repeat('bb',32),'hex'),operator_key,'sonaops-console','https://console.fixture.invalid/auth/return','challenge','nonce',before_version,now()+interval '1 hour');
  PERFORM auth.control_operator_account(operator_key,'set_scopes',NULL,NULL,administrator,NULL,NULL,ARRAY['apis:write']);
  IF EXISTS(SELECT 1 FROM auth.sessions WHERE account_id=operator_key) OR EXISTS(SELECT 1 FROM auth.codes WHERE account_id=operator_key)
     OR NOT EXISTS(SELECT 1 FROM auth.accounts WHERE id=operator_key AND scopes=ARRAY['apis:write'] AND credential_version=before_version+1) THEN
    RAISE EXCEPTION 'Operator scope change did not revoke sessions and codes atomically';
  END IF;
  IF management.has_operator_permission(operator_key,access_context,ARRAY['apis:read']) THEN
    RAISE EXCEPTION 'Stale operator scope context retained revoked permissions';
  END IF;
  PERFORM auth.control_operator_account(operator_key,'reset_password',NULL,NULL,administrator,'replacement-hash',now()+interval '1 hour',NULL);
  IF NOT EXISTS(SELECT 1 FROM auth.accounts WHERE id=operator_key AND must_change_password AND password_hash='replacement-hash') THEN
    RAISE EXCEPTION 'Password reset did not require setup';
  END IF;
  PERFORM auth.control_operator_account(operator_key,'set_enabled',false,NULL,administrator,NULL,NULL,NULL);
  IF management.has_operator_permission(operator_key,access_context,ARRAY['apis:write']) THEN
    RAISE EXCEPTION 'Disabled operator retained management permissions';
  END IF;
  IF has_table_privilege('sona_server','management.operator_accounts','UPDATE')
     OR has_table_privilege('sona_server','management.operator_accounts','INSERT')
     OR has_table_privilege('sona_gateway','management.operator_accounts','SELECT')
     OR NOT has_table_privilege('sona_server','management.operator_accounts','SELECT')
     OR NOT has_function_privilege('sona_auth','auth.provision_operator(text,text[],uuid,text,timestamptz)','EXECUTE')
     OR has_function_privilege('sona_server','auth.provision_operator(text,text[],uuid,text,timestamptz)','EXECUTE')
     OR has_function_privilege('sona_gateway','auth.control_operator_account(uuid,text,bool,text,uuid,text,timestamptz,text[])','EXECUTE') THEN
    RAISE EXCEPTION 'Operator service privileges exceed the identity boundary';
  END IF;
END $$;
ROLLBACK;
