-- Listings issue rows are deleted: as Articles they would be complete with
-- no Score. Sources typed Listings become untyped.
DROP TABLE happening_announcements;
DROP TABLE happenings;
DELETE FROM article_index WHERE kind = 'listings_issue';
DELETE FROM source_types WHERE type = 'listings';
ALTER TABLE article_index
    DROP CONSTRAINT article_index_kind_check,
    ADD CONSTRAINT article_index_kind_check CHECK (kind IN ('article', 'roundup_issue', 'roundup_item'));
ALTER TABLE source_types
    DROP CONSTRAINT source_types_type_check,
    ADD CONSTRAINT source_types_type_check CHECK (type IN ('outlet', 'voice', 'roundup'));
