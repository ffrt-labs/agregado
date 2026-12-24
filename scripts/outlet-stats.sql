-- Stories and Headlines per Digest, to compare before and after adding
-- Outlets (#255). Read-only. Run with `make outlet-stats` (DAYS=14 by
-- default), or:
--   docker exec -i agregado-db psql -U "$DATABASE_USER" -v days=14 "$DATABASE_DB" < scripts/outlet-stats.sql
--
-- Coverage is derived as internal/stories does it: distinct Sources typed
-- Outlet or Roundup *now*, so retyping a Source changes past rows too.

\echo 'Sources by type (untyped Sources have no row and are Voices)'
SELECT type, COUNT(*) AS sources FROM source_types GROUP BY type ORDER BY type;

\echo 'Per Digest:'
\echo '  articles          Articles enriched in its window (each one costs Enrichment calls)'
\echo '  stories           Stories (Coverage >= the Story minimum) with an Article in its window'
\echo '  headline_eligible of those, Coverage >= the Headlines minimum and not Skipped (before the size and per-tag caps)'
\echo '  headlines         Headlines the saved Digest carries (0 before #255 was deployed)'
WITH cfg AS (
    SELECT GREATEST(COALESCE((SELECT (value #>> '{}')::int FROM settings WHERE key = 'story_min_coverage'), 2), 2) AS story_min,
           COALESCE((SELECT (value #>> '{}')::int FROM settings WHERE key = 'headlines_min_coverage'), 3) AS headline_min
), digests AS (
    SELECT digest_date, window_start, window_end, selection
    FROM digest_artifacts
    WHERE window_start IS NOT NULL AND window_end IS NOT NULL
      AND digest_date >= CURRENT_DATE - :days
), window_stories AS (
    SELECT DISTINCT d.digest_date, sa.story_id
    FROM digests d
    JOIN article_index a ON a.processing_status = 'complete'
                        AND a.enriched_at >= d.window_start AND a.enriched_at < d.window_end
    JOIN story_articles sa ON sa.article_index_id = a.id
), story_stats AS (
    SELECT ws.digest_date, ws.story_id,
           COUNT(DISTINCT a.source_id) FILTER (WHERE st.type IN ('outlet', 'roundup')) AS coverage,
           COUNT(*) FILTER (WHERE a.skipped) * 2 > COUNT(*) AS skipped
    FROM window_stories ws
    JOIN story_articles sa ON sa.story_id = ws.story_id
    JOIN article_index a ON a.id = sa.article_index_id
    LEFT JOIN source_types st ON st.source_id = a.source_id
    GROUP BY ws.digest_date, ws.story_id
)
SELECT d.digest_date,
       (SELECT COUNT(*) FROM article_index a
         WHERE a.processing_status = 'complete' AND a.kind IN ('article', 'roundup_item')
           AND a.enriched_at >= d.window_start AND a.enriched_at < d.window_end) AS articles,
       (SELECT COUNT(*) FROM story_stats s, cfg
         WHERE s.digest_date = d.digest_date AND s.coverage >= cfg.story_min) AS stories,
       (SELECT COUNT(*) FROM story_stats s, cfg
         WHERE s.digest_date = d.digest_date AND s.coverage >= GREATEST(cfg.story_min, cfg.headline_min)
           AND NOT s.skipped) AS headline_eligible,
       (SELECT COUNT(*) FROM jsonb_array_elements(d.selection) e
         WHERE e->>'Section' = 'headlines') AS headlines
FROM digests d
ORDER BY d.digest_date;
