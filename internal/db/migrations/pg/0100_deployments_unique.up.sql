-- backward-compatible: no (DELETE дублей деплоев; откат релиза через 0100 запрещён до обновления бинаря)
-- url и changelog мёржатся НЕЗАВИСИМО: первое непустое значение каждого поля может
-- происходить из разных строк-дублей, поэтому два отдельных выбора, а не одна строка-источник.
WITH ranked AS (
    SELECT id, project_id, environment, version,
           row_number() OVER (
               PARTITION BY project_id, environment, version
               ORDER BY deployed_at, id
           ) AS rn
    FROM deployments
),
url_pick AS (
    SELECT DISTINCT ON (project_id, environment, version)
           project_id, environment, version, url
    FROM deployments
    WHERE url <> ''
    ORDER BY project_id, environment, version, deployed_at, id
),
changelog_pick AS (
    SELECT DISTINCT ON (project_id, environment, version)
           project_id, environment, version, changelog
    FROM deployments
    WHERE changelog <> ''
    ORDER BY project_id, environment, version, deployed_at, id
)
UPDATE deployments AS dep
SET url       = COALESCE(up.url, dep.url),
    changelog = COALESCE(cp.changelog, dep.changelog)
FROM ranked AS r
LEFT JOIN url_pick AS up
       ON up.project_id = r.project_id
      AND up.environment = r.environment
      AND up.version = r.version
LEFT JOIN changelog_pick AS cp
       ON cp.project_id = r.project_id
      AND cp.environment = r.environment
      AND cp.version = r.version
WHERE dep.id = r.id
  AND r.rn = 1
  AND (dep.url IS DISTINCT FROM COALESCE(up.url, dep.url)
       OR dep.changelog IS DISTINCT FROM COALESCE(cp.changelog, dep.changelog));

DELETE FROM deployments AS dep
USING (
    SELECT id,
           row_number() OVER (
               PARTITION BY project_id, environment, version
               ORDER BY deployed_at, id
           ) AS rn
    FROM deployments
) AS r
WHERE dep.id = r.id
  AND r.rn > 1;

CREATE UNIQUE INDEX deployments_project_env_version_uidx
    ON deployments (project_id, environment, version);
