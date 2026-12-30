-- A dish that was only logged from its recipe took its ingredients out of the fridge itself, and goes with its last diary entry. All others were
-- cooked in the app or improvised: that food is gone. Nobody knows it of the dishes so far, so they count as cooked.
ALTER TABLE dishes ADD COLUMN is_logged INTEGER NOT NULL DEFAULT 0;

ALTER TABLE dish_parts ADD COLUMN amount TEXT NOT NULL DEFAULT ''; -- as the recipe said it, such as '1 pcs'. Empty when somebody has corrected it since
-- Why nobody knows the calories of a part: the weight of a piece or package, the nutrition, or it is not linked to a product of the fridge.
ALTER TABLE dish_parts ADD COLUMN missing TEXT NOT NULL DEFAULT '' CHECK (missing IN ('', 'weight', 'nutrition', 'product'));
UPDATE dish_parts SET missing = 'nutrition' WHERE source = 'shopping';

ALTER TABLE macro_logs ADD COLUMN typed_over INTEGER REFERENCES dishes(id) ON DELETE SET NULL; -- the dish that it came from, when somebody has typed other values
