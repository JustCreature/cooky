-- How much of a product is at home, in its default_unit. NULL means that nobody knows; stock_status is then all there is.
ALTER TABLE fridge_products ADD COLUMN quantity REAL CHECK (quantity >= 0);
-- What one package holds, in the same unit. Buying the product again adds it.
ALTER TABLE fridge_products ADD COLUMN package_quantity REAL CHECK (package_quantity > 0);

-- What checking the item off has added to the product, so that it can be undone, and so that a photo of the same purchase
-- does not count it twice.
ALTER TABLE shopping_items ADD COLUMN added_quantity REAL;
ALTER TABLE shopping_items ADD COLUMN bought_at DATETIME;
