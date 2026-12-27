package store

// migrations are run in order, each once. Never change one that has been released;
// add a new one instead. Times are Unix milliseconds in UTC.
var migrations = []string{`
CREATE TABLE settings (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL
) STRICT;

CREATE TABLE api_keys (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL
) STRICT;

CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	created_at INTEGER NOT NULL,
	seen_at    INTEGER NOT NULL
) STRICT;

CREATE TABLE images (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	source_url   TEXT NOT NULL UNIQUE,
	content_type TEXT NOT NULL DEFAULT '',
	data         BLOB,
	failed_at    INTEGER
) STRICT;

CREATE TABLE shops (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	fee        INTEGER CHECK (fee >= 0),
	free_from  INTEGER CHECK (free_from >= 0),
	last_error TEXT NOT NULL DEFAULT '',
	retry_at   INTEGER,
	CHECK (fee IS NOT NULL OR free_from IS NULL)
) STRICT;

CREATE TABLE items (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	status       TEXT NOT NULL CHECK (status IN ('active', 'purchased')),
	name         TEXT NOT NULL,
	variant      TEXT NOT NULL,
	brand        TEXT NOT NULL,
	ean          TEXT NOT NULL,
	mpn          TEXT NOT NULL,
	notes        TEXT NOT NULL,
	image_id     INTEGER REFERENCES images (id) ON DELETE SET NULL,
	priority     TEXT NOT NULL CHECK (priority IN ('now', 'later')),
	quantity     INTEGER NOT NULL CHECK (quantity > 0),
	grp          TEXT NOT NULL,
	needs_choice INTEGER NOT NULL,
	brand_offer  INTEGER,
	ean_offer    INTEGER,
	mpn_offer    INTEGER,
	created_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX items_by_status ON items (status, created_at);
CREATE INDEX items_by_image ON items (image_id);

-- offer_id is the offer whose page listed the choices, and read_at when it did.
CREATE TABLE variants (
	item_id         INTEGER NOT NULL REFERENCES items (id) ON DELETE CASCADE,
	variant_id      TEXT NOT NULL,
	pos             INTEGER NOT NULL,
	offer_id        INTEGER NOT NULL,
	read_at         INTEGER NOT NULL,
	name            TEXT NOT NULL,
	url             TEXT NOT NULL,
	image_id        INTEGER REFERENCES images (id) ON DELETE SET NULL,
	price           INTEGER,
	currency        TEXT NOT NULL,
	vat_included    INTEGER NOT NULL,
	vat_converted   INTEGER NOT NULL,
	listed          INTEGER,
	listed_currency TEXT NOT NULL,
	quantity_prices TEXT NOT NULL,
	stock           TEXT NOT NULL,
	ean             TEXT NOT NULL,
	mpn             TEXT NOT NULL,
	PRIMARY KEY (item_id, variant_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX variants_by_image ON variants (image_id);

CREATE TABLE offers (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id         INTEGER NOT NULL REFERENCES items (id) ON DELETE CASCADE,
	shop_id         TEXT NOT NULL REFERENCES shops (id),
	url             TEXT NOT NULL,
	link            TEXT NOT NULL,
	name            TEXT NOT NULL,
	brand           TEXT NOT NULL,
	ean             TEXT NOT NULL,
	mpn             TEXT NOT NULL,
	image_id        INTEGER REFERENCES images (id) ON DELETE SET NULL,
	variant         TEXT NOT NULL,
	variant_id      TEXT NOT NULL,
	state           TEXT NOT NULL CHECK (state IN ('accepted', 'suggested', 'rejected')),
	source          TEXT NOT NULL CHECK (source IN ('link', 'search', 'manual')),
	match_reason    TEXT NOT NULL,
	price           INTEGER,
	currency        TEXT NOT NULL,
	vat_included    INTEGER NOT NULL,
	vat_converted   INTEGER NOT NULL,
	listed          INTEGER,
	listed_currency TEXT NOT NULL,
	quantity_prices TEXT NOT NULL, -- JSON, or empty
	price_at        INTEGER,
	price_declined  INTEGER NOT NULL,
	manual_price    INTEGER,
	manual_at       INTEGER,
	stock           TEXT NOT NULL,
	manual_stock    INTEGER NOT NULL,
	delivery        TEXT NOT NULL,
	shipping        INTEGER,
	ship_currency   TEXT NOT NULL,
	ship_uncertain  INTEGER NOT NULL,
	no_ship_rule    INTEGER NOT NULL,
	manual_shipping INTEGER,
	checked_at      INTEGER,
	error           TEXT NOT NULL,
	error_code      TEXT NOT NULL,
	created_at      INTEGER NOT NULL
) STRICT;
CREATE INDEX offers_by_item ON offers (item_id);
CREATE INDEX offers_by_shop ON offers (shop_id);
CREATE INDEX offers_by_image ON offers (image_id);
-- One offer per shop, link and variant. Offers typed in by hand may have no link.
CREATE UNIQUE INDEX offers_once ON offers (item_id, shop_id, url, variant) WHERE url <> '';

-- What Marc answered to "is this the same product?". It outlives the offer.
CREATE TABLE answers (
	item_id  INTEGER NOT NULL REFERENCES items (id) ON DELETE CASCADE,
	shop_id  TEXT NOT NULL,
	url      TEXT NOT NULL,
	variant  TEXT NOT NULL,
	accepted INTEGER NOT NULL,
	PRIMARY KEY (item_id, shop_id, url, variant)
) STRICT, WITHOUT ROWID;

-- One row each time a price changes. The price is as the shop lists it; dkk is what
-- that was in øre with VAT on that day.
CREATE TABLE price_points (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id      INTEGER NOT NULL REFERENCES items (id) ON DELETE CASCADE,
	offer_id     INTEGER NOT NULL,
	shop_id      TEXT NOT NULL,
	at           INTEGER NOT NULL,
	price        INTEGER NOT NULL,
	currency     TEXT NOT NULL,
	vat_included INTEGER NOT NULL,
	dkk          INTEGER NOT NULL
) STRICT;
CREATE INDEX price_points_by_item ON price_points (item_id, at);
CREATE INDEX price_points_by_offer ON price_points (offer_id, id);

-- The search for an item at each other shop. A row in state 'searching' is work left
-- to do, also after a restart. seq tells whether it was asked for again meanwhile.
CREATE TABLE searches (
	item_id    INTEGER NOT NULL REFERENCES items (id) ON DELETE CASCADE,
	shop_id    TEXT NOT NULL REFERENCES shops (id),
	state      TEXT NOT NULL CHECK (state IN ('searching', 'found', 'none', 'error')),
	seq        INTEGER NOT NULL,
	error      TEXT NOT NULL,
	error_code TEXT NOT NULL,
	tries      INTEGER NOT NULL, -- how often it has been tried again by itself
	retry_at   INTEGER,          -- when to do that next
	PRIMARY KEY (item_id, shop_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE purchases (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	shop_id   TEXT NOT NULL,
	shop_name TEXT NOT NULL,
	at        INTEGER NOT NULL,
	shipping  INTEGER NOT NULL
) STRICT;

-- A copy of what was bought, so history does not change with the offers. item_id
-- leads back to the item for undo.
CREATE TABLE purchase_lines (
	purchase_id INTEGER NOT NULL REFERENCES purchases (id) ON DELETE CASCADE,
	pos         INTEGER NOT NULL,
	item_id     INTEGER NOT NULL UNIQUE REFERENCES items (id),
	offer_id    INTEGER NOT NULL,
	name        TEXT NOT NULL,
	variant     TEXT NOT NULL,
	image_id    INTEGER REFERENCES images (id) ON DELETE SET NULL,
	url         TEXT NOT NULL,
	quantity    INTEGER NOT NULL,
	unit_price  INTEGER NOT NULL,
	PRIMARY KEY (purchase_id, pos)
) STRICT, WITHOUT ROWID;
CREATE INDEX purchase_lines_by_image ON purchase_lines (image_id);
`, `
CREATE TABLE projects (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL
) STRICT;

-- Both also count for a purchase: its items stay here, and history reads them.
ALTER TABLE items ADD COLUMN project_id INTEGER REFERENCES projects (id) ON DELETE SET NULL;
ALTER TABLE items ADD COLUMN buyer TEXT NOT NULL DEFAULT 'personal' CHECK (buyer IN ('personal', 'company'));
CREATE INDEX items_by_project ON items (project_id);
`, `
-- An order that anyone with the token can see until it expires. It is a copy, so it shows
-- what was shared and nothing that is changed later.
CREATE TABLE shares (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	token             TEXT NOT NULL UNIQUE,
	shop_name         TEXT NOT NULL,
	shipping          INTEGER NOT NULL,
	shipping_estimate INTEGER NOT NULL,
	created_at        INTEGER NOT NULL,
	expires_at        INTEGER NOT NULL
) STRICT;

CREATE TABLE share_lines (
	share_id   INTEGER NOT NULL REFERENCES shares (id) ON DELETE CASCADE,
	pos        INTEGER NOT NULL,
	name       TEXT NOT NULL,
	variant    TEXT NOT NULL,
	image_id   INTEGER REFERENCES images (id) ON DELETE SET NULL,
	url        TEXT NOT NULL,
	quantity   INTEGER NOT NULL,
	unit_price INTEGER NOT NULL,
	estimate   INTEGER NOT NULL,
	PRIMARY KEY (share_id, pos)
) STRICT, WITHOUT ROWID;
CREATE INDEX share_lines_by_image ON share_lines (image_id);
`, `
-- What programs sign in with. Only a hash of the token is stored.
CREATE TABLE tokens (
	name       TEXT PRIMARY KEY,
	token_hash TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	used_at    INTEGER
) STRICT;

-- Mails that were forwarded to Shopcom, kept for a short while. One in state 'waiting' is
-- work left to do, also after a restart.
CREATE TABLE mails (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	message_key TEXT NOT NULL UNIQUE,
	sender      TEXT NOT NULL,
	subject     TEXT NOT NULL,
	sent_at     INTEGER NOT NULL,
	received_at INTEGER NOT NULL,
	text        TEXT NOT NULL,
	links       TEXT NOT NULL, -- JSON
	cut         INTEGER NOT NULL,
	state       TEXT NOT NULL CHECK (state IN ('waiting', 'read', 'failed')),
	summary     TEXT NOT NULL,
	error       TEXT NOT NULL,
	tries       INTEGER NOT NULL, -- how often it has been tried without an answer
	retry_at    INTEGER           -- when to do that next
) STRICT;
CREATE INDEX mails_by_time ON mails (received_at);
CREATE INDEX mails_by_state ON mails (state, id);

-- Days are written as 2006-01-02.
CREATE TABLE parcels (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	purchase_id     INTEGER REFERENCES purchases (id) ON DELETE SET NULL,
	shop            TEXT NOT NULL,
	contents        TEXT NOT NULL,
	order_number    TEXT NOT NULL,
	carrier         TEXT NOT NULL,
	tracking_number TEXT NOT NULL,
	tracking_url    TEXT NOT NULL,
	status          TEXT NOT NULL CHECK (status IN ('ordered', 'shipped', 'out_for_delivery', 'ready_for_pickup', 'delivered', 'problem')),
	status_at       INTEGER NOT NULL, -- when that was last said
	expected_from   TEXT NOT NULL,
	expected_to     TEXT NOT NULL,
	pickup_place    TEXT NOT NULL,
	pickup_code     TEXT NOT NULL,
	pickup_by       TEXT NOT NULL,
	created_at      INTEGER NOT NULL
) STRICT;
CREATE INDEX parcels_by_purchase ON parcels (purchase_id);

CREATE TABLE parcel_events (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	parcel_id INTEGER NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
	mail_id   INTEGER REFERENCES mails (id) ON DELETE SET NULL,
	at        INTEGER NOT NULL,
	status    TEXT NOT NULL,
	text      TEXT NOT NULL,
	place     TEXT NOT NULL
) STRICT;
CREATE INDEX parcel_events_by_parcel ON parcel_events (parcel_id, at);
CREATE INDEX parcel_events_by_mail ON parcel_events (mail_id);
`}
