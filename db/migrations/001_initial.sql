CREATE TABLE IF NOT EXISTS site_content (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

INSERT OR IGNORE INTO site_content (key, value) VALUES
    ('site_title', 'My Portfolio'),
    ('tagline', 'Welcome to my art portfolio'),
    ('about_heading', 'About'),
    ('about_text', 'Tell visitors about yourself and your work.'),
    ('contact_heading', 'Contact'),
    ('contact_text', 'Get in touch to discuss commissions or collaborations.'),
    ('contact_email', 'artist@example.com'),
    ('theme', 'warm-earth'),
    ('hero_image', ''),
    ('hero_text_visible', 'true');

CREATE TABLE IF NOT EXISTS categories (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL UNIQUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    hidden     INTEGER NOT NULL DEFAULT 0
);

INSERT OR IGNORE INTO categories (name, slug, sort_order, hidden) VALUES
    ('Headers', 'headers', 100, 1);

CREATE TABLE IF NOT EXISTS images (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    category_id INTEGER NOT NULL REFERENCES categories(id),
    title       TEXT NOT NULL,
    filename    TEXT NOT NULL UNIQUE,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);
