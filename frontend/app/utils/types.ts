// The shapes the backend's API answers with, see service/backend/api_*.go.

export type Access = "none" | "member" | "moderator" | "admin";

export interface User {
  id: string;
  name: string;
  username: string;
  avatar_url: string;
}

export interface Me {
  user: User;
  dev: boolean;
}

export interface SiteConfig {
  application_id: string;
  support_invite: string;
  // The bot lists' vote pages, named after their site like top.gg, with the image the bot list draws of the bot.
  votes: { name: string; url: string; widget?: string }[];
  source_url: string;
  version: string;
  commit: string;
}

export interface Info {
  guilds: number;
  users: number;
  shards: number;
  players: number;
  commands: number;
  library: string;
  version: string;
  commit: string;
  started: string;
}

export interface Shard {
  id: number;
  guilds: number;
  status: string;
  ping: number;
  // The shard is connected, but no bot handles it.
  no_bot?: boolean;
}

export interface PartStatus {
  online: boolean;
  since?: string;
  // Which build runs, for KittyBot's own parts.
  version?: string;
  commit?: string;
}

// What everyone may know about a Lavalink node, which plays the music.
export interface NodeStatus {
  name: string;
  online: boolean;
  since?: string;
  // 0 when the node didn't answer.
  ping: number;
  // KittyBot's players on the node.
  players: number;
}

// How KittyBot's parts are doing. nodes is empty while the bot is down.
export interface ServiceStatus {
  website: PartStatus;
  bot: PartStatus;
  bots: number;
  gateway: PartStatus;
  gateways: number;
  shards: Shard[];
  nodes: NodeStatus[];
  checked_at: string;
}

export interface CommandOption {
  name: string;
  description: string;
  required: boolean;
}

export interface Command {
  name: string;
  description: string;
  category: string;
  kind: "slash" | "user" | "message";
  ephemeral: boolean;
  permissions: string[];
  options: CommandOption[];
}

export interface Commands {
  categories: string[];
  commands: Command[];
}

export interface GuildSummary {
  id: string;
  name: string;
  icon_url: string | null;
  joined: boolean;
  access: Access;
}

export interface Guild {
  id: string;
  name: string;
  icon_url: string | null;
  access: Access;
  permissions: {
    kick: boolean;
    ban: boolean;
    timeout: boolean;
    messages: boolean;
  };
}

export interface Settings {
  announcement_channel_id: string | null;
  join_messages_enabled: boolean;
  join_message: string;
  leave_messages_enabled: boolean;
  leave_message: string;
  dj_role_id: string | null;
  role_saver_enabled: boolean;
  moderation_log_channel_id: string | null;
  dj_mode_enabled: boolean;
  voice_status_enabled: boolean;
  autoplay_enabled: boolean;
  votes_enabled: boolean;
  // The channels music commands work in, and the voice channels KittyBot joins. Empty allows every channel.
  music_text_channel_ids: string[];
  music_voice_channel_ids: string[];
  // The parts of YouTube videos the player skips. Empty skips nothing.
  sponsorblock_categories: string[];
}

export interface SponsorBlockCategory {
  category: string;
  label: string;
  description: string;
}

export interface SettingsResponse {
  settings: Settings;
  members_intent: boolean;
  sponsorblock_categories: SponsorBlockCategory[];
}

export interface Channel {
  id: string;
  name: string;
  kind: "text" | "voice";
  category: string;
  position: number;
}

export interface Role {
  id: string;
  name: string;
  color: number;
  position: number;
}

export interface Tag {
  id: number;
  name: string;
  content: string;
  owner: User;
  published: boolean;
  created_at: string;
  updated_at: string;
}

export type ReportSource = "message" | "user" | "automod";
export type ModerationAction = "delete-message" | "timeout" | "kick" | "ban";

export interface ReportAction {
  moderator: User;
  action: string;
  reason: string;
  created_at: string;
}

export interface Report {
  id: number;
  user: User;
  reporter: User | null;
  source: ReportSource;
  description: string;
  channel_id: string | null;
  message_id: string | null;
  message_url?: string;
  log_url?: string;
  confirmed: boolean;
  created_at: string;
  actions: ReportAction[];
}

export interface Reports {
  reports: Report[];
  total: number;
  page_size: number;
  log_channel_id: string | null;
}

export interface Track {
  encoded?: string;
  title: string;
  author: string;
  uri?: string;
  artwork_url?: string;
  source_name: string;
  length: number;
  is_stream: boolean;
  requester_id?: string;
  isrc?: string;
  // What LavaSrc adds for Spotify, Apple Music, Deezer and the like.
  album_name?: string;
  album_url?: string;
  artist_url?: string;
  artist_artwork_url?: string;
  preview_url?: string;
}

// The services tracks come from, with their logo and brand color. Tidal's brand is black, which disappears on the
// dark theme, so it uses the text color. The icon names are spelled out, so the icon bundle finds them when it scans
// the code.
// The logos are one color with their inner parts cut out; backdrop is where the brand fills those white, like the play
// button of YouTube.
const sources: Record<string, { name: string; icon?: string; color?: string; backdrop?: string }> = {
  youtube: { name: "YouTube", icon: "i-simple-icons-youtube", color: "#FF0000", backdrop: "inset-x-[30%] inset-y-[30%]" },
  youtubemusic: { name: "YouTube Music", icon: "i-simple-icons-youtubemusic", color: "#FF0000", backdrop: "inset-[8%] rounded-full" },
  soundcloud: { name: "SoundCloud", icon: "i-simple-icons-soundcloud", color: "#FF5500" },
  spotify: { name: "Spotify", icon: "i-simple-icons-spotify", color: "#1ED760" },
  applemusic: { name: "Apple Music", icon: "i-simple-icons-applemusic", color: "#FA243C" },
  deezer: { name: "Deezer", icon: "i-simple-icons-deezer", color: "#A238FF" },
  yandexmusic: { name: "Yandex Music", color: "#FFCC00" },
  vkmusic: { name: "VK Music", icon: "i-simple-icons-vk", color: "#0077FF" },
  tidal: { name: "Tidal", icon: "i-simple-icons-tidal" },
  qobuz: { name: "Qobuz" },
  bandcamp: { name: "Bandcamp", icon: "i-simple-icons-bandcamp", color: "#1DA0C3" },
  twitch: { name: "Twitch", icon: "i-simple-icons-twitch", color: "#9146FF" },
  vimeo: { name: "Vimeo", icon: "i-simple-icons-vimeo", color: "#1AB7EA" },
  http: { name: "the web" },
};

// sourceName names where a track comes from, as people know it.
export function sourceName(source: string): string {
  return sources[source]?.name ?? source.charAt(0).toUpperCase() + source.slice(1);
}

// sourceIcon is the logo of where a track comes from, or a plain link icon for sources without one.
export function sourceIcon(source: string): string {
  return sources[source]?.icon ?? "i-lucide-external-link";
}

// sourceColor is the brand color of where a track comes from, if it has one that reads on the page.
export function sourceColor(source: string): string | undefined {
  return sources[source]?.color;
}

export type QueueType = "normal" | "repeat_track" | "repeat_queue";

export interface Player {
  guild_id: string;
  active: boolean;
  voice_channel_id: string | null;
  track: Track | null;
  position: number;
  position_at: string;
  // speed is how much of the song plays in a second right now.
  speed: number;
  // The music server went offline, and the player waits for another one.
  waiting?: boolean;
  paused: boolean;
  volume: number;
  queue_type: QueueType;
  // autoplay queues songs like the last one when the queue runs out.
  autoplay: boolean;
  queue: Track[];
  history: Track[];
  filters: Filters;
  // dj is the server's DJ mode, null when it has no DJ role.
  dj: DJMode | null;
  // votes are the votes running about the music: skipping and the like, while enough people listen.
  votes: Proposal[];
  // chapters are the playing song's chapters, from YouTube. Empty when it has none.
  chapters: Chapter[];
  // chapters_failed is true when the playing song's chapters couldn't be loaded, so it isn't known whether it has any.
  chapters_failed: boolean;
  // segments are the parts of the playing song SponsorBlock skips. Empty when it skips none.
  segments: Segment[];
}

// Lyrics are a song's lyrics. Synced lyrics have lines with when each is sung, in milliseconds into the song.
export interface Lyrics {
  source: string;
  provider?: string;
  text: string;
  lines: LyricsLine[];
}

export interface LyricsLine {
  start: number;
  duration: number;
  line: string;
}

// Filters change how the music sounds, in Lavalink's format. What isn't set is off.
export interface Filters {
  equalizer?: { band: number; gain: number }[];
  timescale?: { speed: number; pitch: number; rate: number };
  tremolo?: { frequency: number; depth: number };
  vibrato?: { frequency: number; depth: number };
  rotation?: { rotationHz: number };
  karaoke?: { level: number; monoLevel: number; filterBand: number; filterWidth: number };
  lowPass?: { smoothing: number };
  distortion?: { sinOffset: number; sinScale: number; cosOffset: number; cosScale: number; tanOffset: number; tanScale: number; offset: number; scale: number };
  channelMix?: { leftToLeft: number; leftToRight: number; rightToLeft: number; rightToRight: number };
}

// SavedFilters is a filter preset the user saved.
export interface SavedFilters {
  id: number;
  name: string;
  filters: Filters;
}

export interface FilterPreset {
  id: string;
  name: string;
  emoji: string;
  filters: Filters;
}

// DJMode is how the DJ role works right now. While it is active, what non-DJs do becomes a proposal a DJ decides on.
export interface DJMode {
  enabled: boolean;
  active: boolean;
  proposals: Proposal[];
  // Only DJs get to see who is muted.
  muted?: Mute[];
}

export interface Mute {
  user_id: string;
  until: string;
}

export interface Proposal {
  id: string;
  // kind is who decides: a DJ, or the listeners' votes.
  kind: "dj" | "vote";
  user_id: string;
  action: string;
  // description says what happens if it passes, like "skip Never Gonna Give You Up".
  description: string;
  created_at: string;
  expires_at: string;
  // For votes: who voted, how many of them still listen, and how many it takes.
  voters?: string[];
  votes?: number;
  needed?: number;
}

export interface PlayerView {
  player: Player | null;
  users: Record<string, User>;
  user_voice_channel_id: string | null;
  channels: Record<string, string>;
  // viewer_dj is whether the user is a DJ, who decides on proposals and turns DJ mode off and on.
  viewer_dj: boolean;
}

export interface SearchResult {
  playlist?: string;
  // The link the songs are behind, when they came from one.
  url?: string;
  tracks: Track[];
  // The albums, artists and playlists a search found, not their songs.
  collections?: Collection[];
}

export interface Collection {
  type: "album" | "artist" | "playlist";
  name: string;
  author?: string;
  url: string;
  artwork_url?: string;
  tracks?: number;
}

export interface LibraryTrack {
  id: number;
  query: string;
  track: Track;
}

export interface LibraryPlaylist {
  id: number;
  name: string;
  query: string;
  tracks: number;
}

export interface Library {
  liked: LibraryTrack[];
  // The last songs the user played in any server, the newest first.
  played: LibraryTrack[];
  playlists: LibraryPlaylist[];
}

export interface DevGuild {
  id: string;
  name: string;
  icon_url: string | null;
  members: number;
  playing: boolean;
  queue_size: number;
  history_size: number;
}

// Everything about a Lavalink node. stats and info come from Lavalink as they are.
export interface DevNode {
  name: string;
  address: string;
  online: boolean;
  // Milliseconds, left out until the node told.
  uptime?: number;
  players: number;
  ping?: number;
  stats: {
    players: number;
    playingPlayers: number;
    memory: { free: number; used: number; allocated: number; reservable: number };
    cpu: { cores: number; systemLoad: number; lavalinkLoad: number };
    // Only there while something plays.
    frameStats: { sent: number; nulled: number; deficit: number } | null;
  };
  info?: {
    version: { semver: string };
    buildTime: number;
    git: { branch: string; commit: string; commitTime: number };
    jvm: string;
    lavaplayer: string;
    sourceManagers: string[] | null;
    filters: string[] | null;
    plugins: { name: string; version: string }[] | null;
  };
}

export interface DevGuilds {
  guilds: DevGuild[];
  total_guilds: number;
  players: number;
  // null when there are none.
  nodes: DevNode[] | null;
  version: string;
  commit: string;
  started: string;
}

// A server where the user is in a voice channel, for the music player's switcher.
export interface VoiceGuild {
  id: string;
  name: string;
  icon_url: string | null;
  // The user's voice channel there, or the bot's when they aren't in one.
  channel: string;
  joined: boolean;
}

// The start page of a guild's dashboard. reports needs moderator access, setup admin access.
export interface GuildOverview {
  member_count: number;
  created_at: string;
  joined_at: string;
  boost_tier: number;
  boosts: number;
  tags: number;
  published_tags: number;
  reports?: { enabled: boolean; open: number; total: number };
  setup?: { join_messages: boolean; leave_messages: boolean; announcement_channel: boolean; dj_role: boolean; role_saver: boolean };
}

// sourceBackdrop is where a source's logo is white inside, if it is.
export function sourceBackdrop(source: string): string | undefined {
  return sources[source]?.backdrop;
}

// sourceButtonStyle tints a button in the brand color of where a track comes from: a light background and a ring.
export function sourceButtonStyle(source: string): Record<string, string> | undefined {
  const color = sourceColor(source);
  if (!color) return undefined;
  return {
    backgroundColor: `color-mix(in oklab, ${color} 14%, transparent)`,
    "--tw-ring-color": `color-mix(in oklab, ${color} 55%, transparent)`,
  };
}

// A song in a playlist; id removes or moves it.
export interface PlaylistSong {
  id: number;
  track: Track;
}

// The user's own playlist with its songs and who it is shared with.
export interface PlaylistDetails {
  id: number;
  name: string;
  tracks: PlaylistSong[];
  share_code: string;
  guilds: string[];
}

// A playlist someone shared, by link or with a server. tracks is only there when it was opened.
export interface SharedPlaylist {
  id: number;
  name: string;
  owner: User;
  query?: string;
  tracks_count: number;
  tracks?: PlaylistSong[];
}

// Segment is a part of a song SponsorBlock skips, from start to end in milliseconds.
export interface Segment {
  category: string;
  // label is what the settings call the category.
  label: string;
  start: number;
  end: number;
}

// Chapter is a named part of a song, from start to end in milliseconds.
export interface Chapter {
  name: string;
  start: number;
  end: number;
}
