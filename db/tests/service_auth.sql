BEGIN;
DO $$
DECLARE
  product_key uuid := gen_random_uuid();
  service_key uuid := gen_random_uuid();
  other_service_key uuid := gen_random_uuid();
  profile_key uuid := gen_random_uuid();
  credential_key uuid := gen_random_uuid();
  replacement_key uuid := gen_random_uuid();
  count_rows int;
BEGIN
  INSERT INTO management.products(id,key,name) VALUES(product_key,'auth-product','Auth product');
  INSERT INTO management.services(id, owner_product_id, name, identifier, draft)
  VALUES (service_key, product_key, 'auth fixture', 'auth-fixture', '{}'),
         (other_service_key, product_key, 'other', 'auth-other', '{}');
  INSERT INTO management.service_auth_profiles(id, service_id, kind, name)
  VALUES (profile_key, service_key, 'bearer', 'Bearer');
  INSERT INTO management.service_auth_credentials(id, profile_id, ciphertext, state)
  VALUES (credential_key, profile_key, decode(repeat('ab', 40), 'hex'), 'pending');
  SELECT count(*) INTO count_rows FROM gateway.service_auth_credential(service_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'pending secret usable';
  END IF;
  UPDATE management.service_auth_credentials SET state = 'active' WHERE id = credential_key;
  SELECT count(*) INTO count_rows FROM gateway.service_auth_credential(service_key, profile_key);
  IF count_rows <> 1 THEN
    RAISE EXCEPTION 'active credential unavailable';
  END IF;
  SELECT count(*) INTO count_rows FROM gateway.service_auth_credential(other_service_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'cross service credential exposed';
  END IF;
  UPDATE management.service_auth_profiles SET enabled = false WHERE id = profile_key;
  SELECT count(*) INTO count_rows FROM gateway.service_auth_credential(service_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'disabled profile usable';
  END IF;
  UPDATE management.service_auth_profiles SET enabled = true WHERE id = profile_key;
  INSERT INTO management.service_auth_credentials(id, profile_id, ciphertext, state)
  VALUES (replacement_key, profile_key, decode(repeat('ab', 40), 'hex'), 'pending');
  BEGIN
    UPDATE management.service_auth_credentials SET state = 'active' WHERE id = replacement_key;
    RAISE EXCEPTION 'duplicate active allowed';
  EXCEPTION WHEN unique_violation THEN
    NULL;
  END;
  UPDATE management.service_auth_credentials SET state = 'revoked' WHERE id = credential_key;
  BEGIN
    UPDATE management.service_auth_credentials SET state = 'active' WHERE id = credential_key;
    RAISE EXCEPTION 'revoked credential reactivated';
  EXCEPTION WHEN check_violation THEN
    NULL;
  END;
  UPDATE management.service_auth_credentials SET state = 'active', expires_at = now()-interval '1 second' WHERE id = replacement_key;
  SELECT count(*) INTO count_rows FROM gateway.service_auth_credential(service_key, profile_key);
  IF count_rows <> 0 THEN
    RAISE EXCEPTION 'expired certificate credential usable';
  END IF;
  IF has_column_privilege('sona_server', 'management.service_auth_credentials', 'ciphertext', 'SELECT')
     OR has_table_privilege('sona_gateway', 'management.service_auth_credentials', 'SELECT')
     OR has_function_privilege('sona_auth', 'gateway.service_auth_credential(uuid, uuid)', 'EXECUTE')
     OR NOT has_function_privilege('sona_gateway', 'gateway.service_auth_credential(uuid, uuid)', 'EXECUTE') THEN
    RAISE EXCEPTION 'credential service privilege boundary broken';
  END IF;
END $$;
ROLLBACK;
