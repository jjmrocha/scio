-- Pending file operations, keyed by entity URI.
-- At most one pending operation per entity (UPSERT semantics).
-- file_content is NULL for delete operations.
CREATE TABLE IF NOT EXISTS outbox (
    entity_uri   TEXT NOT NULL,
    file_path    TEXT NOT NULL,
    operation    TEXT NOT NULL CHECK(operation IN ('write', 'delete')),
    file_content TEXT,
    PRIMARY KEY (entity_uri)
);

-- Universal entity registry.
-- file_path is relative to the root folder.
CREATE TABLE IF NOT EXISTS entities (
    uri         TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    name        TEXT,
    file_path   TEXT NOT NULL,
    PRIMARY KEY (uri)
);

CREATE INDEX IF NOT EXISTS idx_entity_type ON entities(entity_type);

-- tag_uri has no foreign key, because a file edited by hand can name a tag that does not exist.
CREATE TABLE IF NOT EXISTS entity_tags (
    entity_uri TEXT NOT NULL,
    tag_uri    TEXT NOT NULL,
    PRIMARY KEY (entity_uri, tag_uri),
    FOREIGN KEY (entity_uri) REFERENCES entities(uri)
);

CREATE INDEX IF NOT EXISTS idx_entity_tags_tag ON entity_tags(tag_uri);

-- relation_type_uri and target_uri have no foreign key, for the same reason as entity_tags.tag_uri.
CREATE TABLE IF NOT EXISTS entity_relations (
    source_uri        TEXT NOT NULL,
    relation_type_uri TEXT NOT NULL,
    target_uri        TEXT NOT NULL,
    PRIMARY KEY (source_uri, relation_type_uri, target_uri),
    FOREIGN KEY (source_uri) REFERENCES entities(uri)
);

CREATE INDEX IF NOT EXISTS idx_entity_relations_target ON entity_relations(target_uri, relation_type_uri);

-- Each row means: tag_uri has broader_uri as a parent tag.
CREATE TABLE IF NOT EXISTS tag_broader (
    tag_uri     TEXT NOT NULL,
    broader_uri TEXT NOT NULL,
    PRIMARY KEY (tag_uri, broader_uri),
    FOREIGN KEY (tag_uri) REFERENCES entities(uri),
    FOREIGN KEY (broader_uri) REFERENCES entities(uri)
);

CREATE TABLE IF NOT EXISTS tag_allowed_entities (
    tag_uri     TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    PRIMARY KEY (tag_uri, entity_type),
    FOREIGN KEY (tag_uri) REFERENCES entities(uri)
);

CREATE TABLE IF NOT EXISTS relation_constraints (
    relation_uri TEXT NOT NULL,
    transitive   INTEGER NOT NULL DEFAULT 0,
    symmetric    INTEGER NOT NULL DEFAULT 0,
    inverse_of   TEXT,
    PRIMARY KEY (relation_uri),
    FOREIGN KEY (relation_uri) REFERENCES entities(uri),
    FOREIGN KEY (inverse_of) REFERENCES entities(uri)
);

CREATE TABLE IF NOT EXISTS relation_allowed_src (
    relation_uri TEXT NOT NULL,
    entity_type  TEXT NOT NULL,
    PRIMARY KEY (relation_uri, entity_type),
    FOREIGN KEY (relation_uri) REFERENCES entities(uri)
);

CREATE TABLE IF NOT EXISTS relation_allowed_tgt (
    relation_uri TEXT NOT NULL,
    entity_type  TEXT NOT NULL,
    PRIMARY KEY (relation_uri, entity_type),
    FOREIGN KEY (relation_uri) REFERENCES entities(uri)
);
