-- Whether people count what is at home in packages. The quantity itself stays in the unit of the product.
ALTER TABLE fridge_products ADD COLUMN in_packages INTEGER NOT NULL DEFAULT 0 CHECK (in_packages IN (0, 1));
