BEGIN;
DO $$
DECLARE
  upstream_key uuid := gen_random_uuid();
  other_upstream_key uuid := gen_random_uuid();
  profile_key uuid := gen_random_uuid();
  credential_key uuid := gen_random_uuid();
  replacement_key uuid := gen_random_uuid();
  count_rows int;
BEGIN
  INSERT INTO management.upstreams(id, name, identifier, draft)
  VALUES (upstream_key, 'auth fixture', 'auth-fixture', '{}'), (other_upstream_key, 'other', 'auth-other', '{}');
  INSERT INTO management.upstream_auth_profiles(id, upstream_id, kind, name)
  VALUES (profile_key, upstream_key, 'bearer', 'Bearer');
  INSERT INTO management.upstream_auth_credentials(id, profile_id, ciphertext, state)
  VALUES (credential_key, profile_key, decode(repeat('ab', 40), 'hex'), 'pending');
  SELECT count(*) INTO count_rows FROM gateway.backend_credential(upstream_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'pending secret usable';
  END IF;
  UPDATE management.upstream_auth_credentials SET state = 'active' WHERE id = credential_key;
  SELECT count(*) INTO count_rows FROM gateway.backend_credential(upstream_key, profile_key);
  IF count_rows <> 1 THEN
    RAISE EXCEPTION 'active credential unavailable';
  END IF;
  SELECT count(*) INTO count_rows FROM gateway.backend_credential(other_upstream_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'cross upstream credential exposed';
  END IF;
  UPDATE management.upstream_auth_profiles SET enabled = false WHERE id = profile_key;
  SELECT count(*) INTO count_rows FROM gateway.backend_credential(upstream_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'disabled profile usable';
  END IF;
  UPDATE management.upstream_auth_profiles SET enabled = true WHERE id = profile_key;
  INSERT INTO management.upstream_auth_credentials(id, profile_id, ciphertext, state)
  VALUES (replacement_key, profile_key, decode(repeat('ab', 40), 'hex'), 'pending');
  BEGIN
    UPDATE management.upstream_auth_credentials SET state = 'active' WHERE id = replacement_key;
    RAISE EXCEPTION 'duplicate active allowed';
  EXCEPTION WHEN unique_violation THEN
    NULL;
  END;
  UPDATE management.upstream_auth_credentials SET state = 'revoked' WHERE id = credential_key;
  BEGIN
    UPDATE management.upstream_auth_credentials SET state = 'active' WHERE id = credential_key;
    RAISE EXCEPTION 'revoked credential reactivated';
  EXCEPTION WHEN check_violation THEN
    NULL;
  END;
  UPDATE management.upstream_auth_credentials SET state = 'active', expires_at = now()-interval '1 second' WHERE id = replacement_key;
  SELECT count(*) INTO count_rows FROM gateway.backend_credential(upstream_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'expired certificate credential usable';
  END IF;
  IF has_column_privilege('sona_server', 'management.upstream_auth_credentials', 'ciphertext', 'SELECT')
     OR has_table_privilege('sona_gateway', 'management.upstream_auth_credentials', 'SELECT')
     OR has_function_privilege('sona_auth', 'gateway.backend_credential(uuid, uuid)', 'EXECUTE')
     OR NOT has_function_privilege('sona_gateway', 'gateway.backend_credential(uuid, uuid)', 'EXECUTE') THEN
    RAISE EXCEPTION 'credential service privilege boundary broken';
  END IF;
END $$;
ROLLBACK;
