CREATE OR REPLACE FUNCTION accessible_natural_person_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'natural_person')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'natural_person')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'natural_person')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'natural_person')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'natural_person')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_organization_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'organization')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'organization')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'organization')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'organization')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'organization')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_service_account_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'service_account')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'service_account')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'service_account')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'service_account')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'service_account')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_legal_entity_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'legal_entity')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'legal_entity')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'legal_entity')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'legal_entity')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'legal_entity')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_authz_actor_group_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_actor_group')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_actor_group')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_actor_group')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_actor_group')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_actor_group')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_authz_target_group_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_target_group')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_target_group')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_target_group')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_target_group')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'authz_target_group')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_type_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'type')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'type')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'type')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'type')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'type')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_user_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'user')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'user')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'user')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'user')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'user')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_tag_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;

CREATE OR REPLACE FUNCTION accessible_task_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
SELECT rf_row.entity_id FROM (
WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'task')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'task')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'task')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'task')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, 'task')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE mod_example.access_row_permitted(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)
$$;