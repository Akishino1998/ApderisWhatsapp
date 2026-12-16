ALTER TABLE gateway.messages
    ADD COLUMN content_kind text NOT NULL DEFAULT 'text'
        CHECK (content_kind IN ('text','image','video','document','audio','sticker','location','contact','poll','view_once','ephemeral','revoked')),
    ADD COLUMN mutation_at timestamptz;
