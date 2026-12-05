-- The household a user last chose. The start page shows only that household.
ALTER TABLE users ADD COLUMN current_household_id INTEGER REFERENCES households (id) ON DELETE SET NULL;

-- A task made from a shopping list, "Handla på ICA", links back to the list.
ALTER TABLE tasks ADD COLUMN shopping_list_id INTEGER REFERENCES lists (id) ON DELETE SET NULL;
