-- Several bots can use the same Lavalink nodes, each for its own shards and with its own session.
-- "all" is the bot that handles every shard, which is what there was before.

ALTER TABLE lavalink_nodes
    ADD COLUMN IF NOT EXISTS bot TEXT NOT NULL DEFAULT 'all';

ALTER TABLE lavalink_nodes
    DROP CONSTRAINT IF EXISTS lavalink_nodes_pkey;

ALTER TABLE lavalink_nodes
    ADD PRIMARY KEY (name, bot);
