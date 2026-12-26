-- "Planned" used to mean "not cooked yet", and every new recipe filled the shopping list. Now people plan a recipe when they want
-- to cook it. A recipe whose ingredients are still on the list counts as planned, so that taking it off the plan removes them.
ALTER TABLE recipes ADD COLUMN is_planned INTEGER NOT NULL DEFAULT 0;
ALTER TABLE recipes ADD COLUMN is_cooked INTEGER NOT NULL DEFAULT 0;
UPDATE recipes SET is_cooked = status = 'cooked',
    is_planned = EXISTS (SELECT 1 FROM shopping_items i WHERE i.recipe_id = recipes.id AND i.is_bought = 0);
UPDATE shopping_items SET recipe_id = NULL WHERE recipe_id IN (SELECT id FROM recipes WHERE is_planned = 0);
ALTER TABLE recipes DROP COLUMN status;
