-- Other names by which a product is known, in lower case, for example "eggs" for "Bio-Eier (Alnatura)". The app learns them
-- when something is bought, so that the same thing is not added to the fridge twice.
CREATE TABLE product_names (
    name       TEXT PRIMARY KEY,
    product_id INTEGER NOT NULL REFERENCES fridge_products(id) ON DELETE CASCADE
);
CREATE INDEX idx_product_names_product ON product_names(product_id);
