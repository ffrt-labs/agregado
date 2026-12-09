-- Roundups (#254): a Roundup Source's issue is split into items, each its own
-- Article. The issue row stays as the claim its split is made under
-- (kind 'roundup_issue', complete with no Summary or Score) and is never an
-- Article: no Digest, no Story, no evidence. An item is keyed by the issue's
-- canonical_url plus '#<position>', belongs to its issue and records the URL
-- it links to (normalized; NULL for none).
ALTER TABLE article_index
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'article' CHECK (kind IN ('article', 'roundup_issue', 'roundup_item')),
    ADD COLUMN parent_id UUID REFERENCES article_index(id) ON DELETE CASCADE,
    ADD COLUMN position INT,
    ADD COLUMN links_to TEXT;

CREATE INDEX idx_article_index_parent ON article_index(parent_id) WHERE parent_id IS NOT NULL;
-- An Outlet's Article indexed after the items linking to it brings them
-- into its Story (internal/stories: joinLinking), found by their link.
CREATE INDEX idx_article_index_links_to ON article_index(links_to) WHERE links_to IS NOT NULL;
