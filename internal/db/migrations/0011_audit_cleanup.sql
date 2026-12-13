INSERT INTO agent_dns_providers (id, name, type, config_json, is_default, created_at, updated_at)
SELECT
    'cf-default',
    'Cloudflare',
    'cloudflare',
    json_object('apiToken', TRIM(json_extract(value_json, '$.apiToken'))),
    1,
    strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
    strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM agent_kv_config
WHERE key = 'cloudflare'
  AND json_valid(value_json)
  AND TRIM(COALESCE(json_extract(value_json, '$.apiToken'), '')) <> ''
  AND NOT EXISTS (SELECT 1 FROM agent_dns_providers);

DELETE FROM agent_kv_config WHERE key = 'cloudflare';

UPDATE profiles
SET data = json_remove(
    data,
    '$.transformConfigMode',
    '$.transformConfig',
    '$.ruleLevel',
    '$.builtinTransform',
    '$.subconverter',
    '$.clashRuleLevel',
    '$.customId',
    '$.configVersion',
    '$.version'
)
WHERE json_valid(data)
  AND json_type(data) = 'object'
  AND (
      json_extract(data, '$.transformConfigMode') IS NOT NULL
      OR json_extract(data, '$.transformConfig') IS NOT NULL
      OR json_extract(data, '$.ruleLevel') IS NOT NULL
      OR json_extract(data, '$.builtinTransform') IS NOT NULL
      OR json_extract(data, '$.subconverter') IS NOT NULL
      OR json_extract(data, '$.clashRuleLevel') IS NOT NULL
      OR json_extract(data, '$.customId') IS NOT NULL
      OR json_extract(data, '$.configVersion') IS NOT NULL
      OR json_extract(data, '$.version') IS NOT NULL
  );

UPDATE nodes
SET data = json_remove(
    data,
    '$.latency',
    '$.status',
    '$.latencyMode',
    '$.lastTestedAt',
    '$.configVersion',
    '$.version'
)
WHERE json_valid(data)
  AND json_type(data) = 'object'
  AND (
      json_extract(data, '$.latency') IS NOT NULL
      OR json_extract(data, '$.status') IS NOT NULL
      OR json_extract(data, '$.latencyMode') IS NOT NULL
      OR json_extract(data, '$.lastTestedAt') IS NOT NULL
      OR json_extract(data, '$.configVersion') IS NOT NULL
      OR json_extract(data, '$.version') IS NOT NULL
  );

UPDATE subscriptions
SET data = json_remove(data, '$.configVersion', '$.version')
WHERE json_valid(data)
  AND json_type(data) = 'object'
  AND (
      json_extract(data, '$.configVersion') IS NOT NULL
      OR json_extract(data, '$.version') IS NOT NULL
  );

UPDATE settings
SET value = json_remove(value, '$.botToken', '$.configVersion', '$.version')
WHERE key = 'main'
  AND json_valid(value)
  AND json_type(value) = 'object'
  AND (
      json_extract(value, '$.botToken') IS NOT NULL
      OR json_extract(value, '$.configVersion') IS NOT NULL
      OR json_extract(value, '$.version') IS NOT NULL
  );

UPDATE audit_logs
SET category = LOWER(category),
    action = LOWER(action),
    status = LOWER(status)
WHERE category <> LOWER(category)
   OR action <> LOWER(action)
   OR status <> LOWER(status);

CREATE INDEX IF NOT EXISTS idx_audit_logs_status ON audit_logs(status, timestamp DESC);
