-- What people call the assistant. Whoever says this name is surely talking with it.
ALTER TABLE settings ADD COLUMN assistant_name TEXT NOT NULL DEFAULT 'Jay';

-- The name of a product stays as it is on its package. This says what it is in the language of the kitchen and in other words, for the assistant.
ALTER TABLE fridge_products ADD COLUMN additional_info TEXT NOT NULL DEFAULT '';
ALTER TABLE fridge_products ADD COLUMN info_about TEXT NOT NULL DEFAULT ''; -- the language and the name that it was written for
