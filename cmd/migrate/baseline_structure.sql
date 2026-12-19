WITH platform_schemas AS (
  SELECT oid, nspname, nspowner, nspacl
  FROM pg_namespace
  WHERE nspname IN ('management', 'auth', 'gateway', 'audit')
), platform_roles AS (
  SELECT * FROM pg_roles WHERE rolname IN ('sona_migrate', 'sona_server', 'sona_gateway', 'sona_auth')
), relations AS (
  SELECT c.*, n.nspname::text || '.' || c.relname::text AS object_name
  FROM pg_class c JOIN platform_schemas n ON n.oid = c.relnamespace
  WHERE c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
    -- The audit worker creates and expires these children after installation.
    AND NOT EXISTS (
      SELECT FROM pg_inherits i
      WHERE i.inhrelid = c.oid AND i.inhparent = to_regclass('audit.calls')
    )
), objects(object_name, definition) AS (
  SELECT 'schema ' || nspname, jsonb_build_array(pg_get_userbyid(nspowner), (
    SELECT jsonb_agg(jsonb_build_array(a.grantee, a.privilege_type, a.is_grantable)
                     ORDER BY a.grantee COLLATE "C", a.privilege_type COLLATE "C", a.is_grantable)
    FROM (
      SELECT DISTINCT CASE WHEN grantee = 0 THEN 'PUBLIC' ELSE pg_get_userbyid(grantee)::text END AS grantee,
                      privilege_type, is_grantable
      FROM aclexplode(coalesce(nspacl, acldefault('n', nspowner)))
    ) a
  )) FROM platform_schemas
  UNION ALL
  SELECT 'role ' || rolname, jsonb_build_array(rolsuper, rolinherit, rolcreaterole, rolcreatedb, rolcanlogin, rolreplication, rolbypassrls)
  FROM platform_roles
  UNION ALL
  SELECT 'membership ' || member.rolname || ' in ' || target.rolname,
         jsonb_agg(jsonb_build_array(m.admin_option, m.inherit_option, m.set_option)
                   ORDER BY m.admin_option, m.inherit_option, m.set_option)
  FROM pg_auth_members m JOIN pg_roles member ON member.oid = m.member JOIN pg_roles target ON target.oid = m.roleid
  WHERE m.member IN (SELECT oid FROM platform_roles) OR m.roleid IN (SELECT oid FROM platform_roles)
  GROUP BY member.rolname, target.rolname
  UNION ALL
  SELECT 'relation ' || object_name, jsonb_build_array(
    relkind, relpersistence, relrowsecurity, relforcerowsecurity, pg_get_userbyid(relowner),
    CASE WHEN relkind IN ('v', 'm') THEN pg_get_viewdef(r.oid, true) END,
    CASE WHEN relkind = 'p' THEN pg_get_partkeydef(r.oid) END,
    (SELECT jsonb_build_array(seqtypid::regtype::text, seqstart, seqincrement, seqmax, seqmin, seqcache, seqcycle)
     FROM pg_sequence WHERE seqrelid = r.oid),
    (SELECT jsonb_agg(jsonb_build_array(a.grantee, a.privilege_type, a.is_grantable)
                      ORDER BY a.grantee COLLATE "C", a.privilege_type COLLATE "C", a.is_grantable)
     FROM (
       SELECT DISTINCT CASE WHEN grantee = 0 THEN 'PUBLIC' ELSE pg_get_userbyid(grantee)::text END AS grantee,
                       privilege_type, is_grantable
       FROM aclexplode(coalesce(r.relacl, acldefault(CASE WHEN r.relkind = 'S' THEN 's'::"char" ELSE 'r'::"char" END, r.relowner)))
     ) a)
  ) FROM relations r
  UNION ALL
  SELECT 'column ' || r.object_name || '.' || a.attname, jsonb_build_array(
    a.attnum, format_type(a.atttypid, a.atttypmod), a.attnotnull, a.attidentity, a.attgenerated,
    nullif(a.attcollation, 0)::regcollation::text, pg_get_expr(d.adbin, d.adrelid, true),
    (SELECT jsonb_agg(jsonb_build_array(p.grantee, p.privilege_type, p.is_grantable)
                      ORDER BY p.grantee COLLATE "C", p.privilege_type COLLATE "C", p.is_grantable)
     FROM (
       SELECT DISTINCT CASE WHEN grantee = 0 THEN 'PUBLIC' ELSE pg_get_userbyid(grantee)::text END AS grantee,
                       privilege_type, is_grantable
       FROM aclexplode(a.attacl)
     ) p)
  )
  FROM relations r JOIN pg_attribute a ON a.attrelid = r.oid
  LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
  WHERE a.attnum > 0 AND NOT a.attisdropped
  UNION ALL
  SELECT 'constraint ' || r.object_name || '.' || c.conname,
         jsonb_build_array(c.convalidated, c.conenforced, pg_get_constraintdef(c.oid, true))
  FROM pg_constraint c JOIN relations r ON r.oid = c.conrelid
  UNION ALL
  SELECT 'index ' || r.object_name || '.' || index_class.relname,
         jsonb_build_array(i.indisvalid, i.indisready, pg_get_indexdef(i.indexrelid))
  FROM pg_index i JOIN relations r ON r.oid = i.indrelid
  JOIN pg_class index_class ON index_class.oid = i.indexrelid
  UNION ALL
  SELECT 'trigger ' || r.object_name || '.' || t.tgname,
         jsonb_build_array(t.tgenabled, pg_get_triggerdef(t.oid, true))
  FROM pg_trigger t JOIN relations r ON r.oid = t.tgrelid
  WHERE NOT t.tgisinternal
  UNION ALL
  SELECT 'policy ' || r.object_name || '.' || p.polname, jsonb_build_array(
    p.polcmd, p.polpermissive, pg_get_expr(p.polqual, p.polrelid, true), pg_get_expr(p.polwithcheck, p.polrelid, true),
    (SELECT jsonb_agg(role_name ORDER BY role_name COLLATE "C")
     FROM (SELECT CASE WHEN role_id = 0 THEN 'PUBLIC' ELSE pg_get_userbyid(role_id)::text END AS role_name
           FROM unnest(p.polroles) AS policy_role(role_id)) role_names)
  ) FROM pg_policy p JOIN relations r ON r.oid = p.polrelid
  UNION ALL
  SELECT 'routine ' || p.oid::regprocedure::text, jsonb_build_array(
    pg_get_userbyid(p.proowner), pg_get_functiondef(p.oid),
    (SELECT jsonb_agg(jsonb_build_array(a.grantee, a.privilege_type, a.is_grantable)
                      ORDER BY a.grantee COLLATE "C", a.privilege_type COLLATE "C", a.is_grantable)
     FROM (
       SELECT DISTINCT CASE WHEN grantee = 0 THEN 'PUBLIC' ELSE pg_get_userbyid(grantee)::text END AS grantee,
                       privilege_type, is_grantable
       FROM aclexplode(coalesce(p.proacl, acldefault('f', p.proowner)))
     ) a)
  ) FROM pg_proc p JOIN platform_schemas n ON n.oid = p.pronamespace
  WHERE p.prokind IN ('f', 'p', 'w')
)
SELECT jsonb_object_agg_unique(object_name, encode(sha256(convert_to(definition::text, 'UTF8')), 'hex'))
FROM objects;
