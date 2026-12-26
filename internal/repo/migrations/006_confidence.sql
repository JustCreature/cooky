-- Where calories come from, and how sure they are in percent. NULL means that nobody knows.
ALTER TABLE fridge_products ADD COLUMN confidence INTEGER CHECK (confidence BETWEEN 0 AND 100);
ALTER TABLE session_ingredients ADD COLUMN source TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE session_ingredients ADD COLUMN confidence INTEGER CHECK (confidence BETWEEN 0 AND 100);
ALTER TABLE macro_logs ADD COLUMN source TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE macro_logs ADD COLUMN confidence INTEGER CHECK (confidence BETWEEN 0 AND 100);

-- Until now, nobody recorded whether Gemini had read a label or guessed.
UPDATE fridge_products SET source = 'estimate' WHERE source LIKE 'gemini%';
UPDATE fridge_products SET confidence = 100 WHERE source = 'manual';
UPDATE fridge_products SET confidence = -- the same rule as FactsOrigin
    CASE WHEN abs(kcal_100g - 4 * protein_100g - 4 * carbs_100g - 9 * fat_100g) > max(15, kcal_100g * 0.2) THEN 60 ELSE 95 END
    WHERE source = 'off';

UPDATE session_ingredients SET (source, confidence) =
    (SELECT source, confidence FROM fridge_products WHERE id = product_id) WHERE product_id IS NOT NULL;
UPDATE macro_logs SET (source, confidence) =
    (SELECT source, confidence FROM fridge_products WHERE id = product_id) WHERE product_id IS NOT NULL;
UPDATE macro_logs SET source = 'mixed' WHERE product_id IS NULL AND coalesce(grams_or_portion, '') <> ''; -- parts of a dish
UPDATE macro_logs SET confidence = 100 WHERE product_id IS NULL AND source = 'manual';
