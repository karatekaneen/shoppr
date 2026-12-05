-- Checklists: to-do lists that are used again and again, e.g. a packing
-- list. Their completed tasks stay under "Klart" without a time limit, and
-- the whole list can be unchecked at once.
ALTER TABLE todo_lists ADD COLUMN checklist INTEGER NOT NULL DEFAULT 0;
