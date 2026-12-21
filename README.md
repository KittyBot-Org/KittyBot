[![Go Version](https://img.shields.io/github/go-mod/go-version/KittyBot-Org/KittyBot)](https://golang.org/doc/devel/release.html)
[![KittyBot License](https://img.shields.io/github/license/KittyBot-Org/KittyBot)](LICENSE)
[![KittyBot Version](https://img.shields.io/github/v/tag/KittyBot-Org/KittyBot?label=release)](https://github.com/KittyBot-Org/KittyBot/releases/latest)
[![Docker](https://github.com/KittyBot-Org/KittyBot/actions/workflows/docker.yml/badge.svg)](https://github.com/KittyBot-Org/KittyBot/actions/workflows/docker.yml)
[![KittyBot Support Guild](https://discordapp.com/api/guilds/608506410803658753/embed.png?style=shield)](https://discord.gg/sD3ABd5)
[![Ko-fi](https://img.shields.io/badge/Ko--fi-Support%20me-FF5E5B?logo=ko-fi&logoColor=white)](https://ko-fi.com/topi3141)

[![Website Banner](.github/banner.png)](https://kittybot.de)

# KittyBot

A cute Discord bot for music, tags and moderation, with a website to control it all.

- **Music**: play from YouTube, Spotify, SoundCloud, Apple Music, Deezer and more; queue, history, liked songs and
  playlists you can share by link or with a server.
- **Web player**: control the music from the browser.
- **Tags**: save text snippets per server and publish them as commands.
- **Moderation**: reports from members and AutoMod, with timeout, kick and ban right from the report.
- **Voice channel status**: shows the playing song right at the voice channel.
- **Keeps playing**: `/player timeout` lets the music go on when everyone leaves the call.
- **Autoplay**: when the queue runs out, songs like the last one keep the music going.
- **Lyrics**: `/lyrics` shows a song's lyrics, and the web player follows synced lyrics karaoke-style.
- **DJ mode**: while a DJ is in the call, what others want to change becomes a proposal the DJ approves.
- **Votes**: without DJ mode, skipping, stopping or clearing songs someone else queued needs most of the call to agree.
- **Music channels**: keep music commands to some text channels and the bot to some voice channels.
- **SponsorBlock**: skips sponsors, self-promotion and the talking in music videos on YouTube, or whatever else you pick.
- **Chapters**: YouTube chapters show in the player, and you can jump to any of them.
- **Welcome messages**: greet members when they join and say goodbye when they leave.
- **Role saver**: members get their roles back when they rejoin.

Set it all up with `/settings` or on the website.

[Invite KittyBot](https://kittybot.de/invite) · [Website](https://kittybot.de) · [Support server](https://discord.gg/sD3ABd5)

## Services

KittyBot runs as three services, which talk over [NATS](https://nats.io):

| Service   | Command       | Config                        | What it does                                                                |
|-----------|---------------|-------------------------------|-----------------------------------------------------------------------------|
| `gateway` | `cmd/gateway` | `example.config.gateway.toml` | Holds the Discord gateway connections and the cache, served over HTTP.      |
| `bot`     | `cmd/bot`     | `example.config.toml`         | Handles commands and events, and owns the music players.                    |
| `backend` | `cmd/backend` | `example.config.backend.toml` | Serves the website and its API; asks the bot over NATS about the music.     |

They need [PostgreSQL](https://www.postgresql.org), NATS, and [Lavalink](https://lavalink.dev) with the
[LavaQueue](https://github.com/topi314/LavaQueue) and [LavaSrc](https://github.com/topi314/LavaSrc) plugins.
The bot and the backend share the database and run its migrations on start.

This is how it all works together. Dashed means there can be more of it.

[![Overview of the services and what they talk to](.github/services.png)](.github/services.png)

## Running it

Copy each example config without the `example.` prefix, fill it in, and start the services in this order:

```sh
go run ./cmd/gateway
go run ./cmd/bot
go run ./cmd/backend
```

Each also takes `-config <path>`. Docker images for all three are built by the [Docker workflow](.github/workflows/docker.yml).

## Website

The website is a [Nuxt](https://nuxt.com) app with [Nuxt UI](https://ui.nuxt.com) in `service/backend/frontend`,
built as a static single page app and embedded into the backend binary:

```sh
cd service/backend/frontend && npm ci && npm run embed
go build ./cmd/backend
```

While working on it, run the backend with the `dev` tag and the Nuxt dev server next to it:

```sh
go run -tags dev ./cmd/backend
cd service/backend/frontend && npm run dev
```

The dev build serves only the API and adds a login without Discord (`/auth/dev-login`, from localhost, for
`backend.dev_ids`). The Nuxt dev server forwards the API to `http://127.0.0.1:8080`, or to `KITTYBOT_BACKEND_URL`.
To log in with Discord, add `<backend.public_url>/auth/callback` as an OAuth2 redirect of the application.

## Running more of it

**Lavalink nodes:** add as many `[[lavalink_nodes]]` to the bot's config as you like. Each needs the LavaQueue plugin. New players
go to the node with the least to do. When a node goes offline, its players move to another one with their queue, or wait
up to two minutes for one. Before restarting a node, move its players off it on the website's dev page. New players can
still land on it until it is down.

**Bots and gateways:** several of each can share Discord's shards, each with its own config. Set the same `shard_count`
everywhere, and give every shard to exactly one gateway and one bot. They don't have to be split the same way:

```toml
# first gateway
[gateway]
shards = '0-1'
shard_count = 4

# second gateway
[gateway]
shards = '2-3'
shard_count = 4

# first bot
[bot]
shards = '0-2'
shard_count = 4
cache_url = 'http://gateway-1:8081, http://gateway-2:8081'

# second bot
[bot]
shards = '3'
shard_count = 4
cache_url = 'http://gateway-1:8081, http://gateway-2:8081'
```

The website needs all gateways in its `cache_url` too. Discord lets a bot's shards log in only one after another, so the
gateway with shard 0 hands out the turns. When it is gone, the others go ahead after 15 seconds.

The bots can use the same Lavalink nodes, each has its own session there. Changing `shard_count` or which bot has which
shard moves servers to other bots, which ends the music playing there.

## Database

Queries live in `internal/db/queries` and are generated with [sqlc](https://sqlc.dev) (`sqlc generate`);
migrations are in `internal/db/migrations`.
