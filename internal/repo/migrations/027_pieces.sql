-- How many pieces a package holds, such as 4 patties in 400 g. NULL means that nobody knows, or that nobody counts this food.
-- With the size of the package and grams_per_piece, which every unit can have now, two of the three give the third.
ALTER TABLE fridge_products ADD COLUMN pieces_per_package REAL CHECK (pieces_per_package > 0);
UPDATE fridge_products SET pieces_per_package = package_quantity WHERE default_unit = 'pcs';
