UPDATE profiles
SET
    link_id = TRIM(custom_id),
    data = json_set(json_remove(data, '$.customId'), '$.linkId', TRIM(custom_id))
WHERE custom_id IS NOT NULL AND TRIM(custom_id) <> '';

UPDATE profiles
SET link_id = 'p_' || lower(hex(randomblob(6)))
WHERE link_id IS NULL OR TRIM(link_id) = '';

UPDATE profiles
SET data = json_set(json_remove(data, '$.customId'), '$.linkId', link_id)
WHERE json_extract(data, '$.customId') IS NOT NULL
   OR COALESCE(TRIM(json_extract(data, '$.linkId')), '') <> link_id;

DROP INDEX IF EXISTS idx_profiles_custom_id;
DROP INDEX IF EXISTS idx_profiles_custom_id_nocase;
DROP INDEX IF EXISTS idx_profiles_link_id;
ALTER TABLE profiles DROP COLUMN custom_id;
