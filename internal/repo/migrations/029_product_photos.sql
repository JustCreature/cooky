-- All photos of a product. The main one is in fridge_products.image_path, which is always one of these.
CREATE TABLE product_photos (
    id          INTEGER PRIMARY KEY,
    product_id  INTEGER NOT NULL REFERENCES fridge_products(id) ON DELETE CASCADE,
    name        TEXT NOT NULL, -- of the file, which can belong to several products
    fingerprint BLOB,          -- to recognise the same photo; NULL until somebody needs it
    -- How good it is as the main picture. 0: it shows other products as well. 1: some side of the package, until there is a better one.
    -- 2: the front, the picture of the database, or what a person has chosen, which the app never replaces.
    fit         INTEGER NOT NULL CHECK (fit IN (0, 1, 2)),
    added_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (product_id, name)
);

INSERT INTO product_photos (product_id, name, fit) SELECT id, image_path, 1 FROM fridge_products WHERE image_path <> '';
