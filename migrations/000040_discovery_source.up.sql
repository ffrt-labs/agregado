-- Discoveries (#315): the Source each came from, as it was named then, '' for
-- a Bookmark. Which kind a Discovery is, is its goal_id: 0 for a surprise.
ALTER TABLE evening_set_items ADD COLUMN source TEXT NOT NULL DEFAULT '';
