package bot

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/disgolink/v4/disgolink"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"
)

// Lavalink's position counts the sound it played since the last seek, not how far into the song that is. At twice the
// speed the song moves on two seconds for each second counted. So this remembers where the count and the song last were
// at the same place, which is where a song starts and wherever it seeks to, and how fast the song went since.

// frameBuffer is how much sound Lavalink keeps ready, its frameBufferDurationMs. It was made with the speed from before
// a change, so it has to play first. Lavalink doesn't tell how long it is, this is the default.
const frameBuffer = 5 * lavalink.Second

// speedChange is a speed the song plays at once the count gets to from.
type speedChange struct {
	from  lavalink.Duration
	speed float64
}

type playhead struct {
	// since is where the count and the song were at the same place. The first change is from there.
	since   lavalink.Duration
	changes []speedChange
}

// at is how far the song is when the count is at counted, how fast it plays there, and how much is left until the next
// change, 0 when there is none.
func (p playhead) at(counted lavalink.Duration) (position lavalink.Duration, speed float64, next lavalink.Duration) {
	position, speed = p.since, 1
	for i, change := range p.changes {
		// The count can still be from before a seek.
		if i > 0 && counted < change.from {
			return position, speed, change.from - counted
		}
		end := counted
		if i+1 < len(p.changes) {
			end = min(end, p.changes[i+1].from)
		}
		speed = change.speed
		position += lavalink.Duration(float64(max(end-change.from, 0)) * speed)
	}
	return position, speed, 0
}

type playheads struct {
	mu      sync.Mutex
	players map[snowflake.ID]playhead
	// starting is where the next track starts when that isn't its beginning.
	starting map[snowflake.ID]lavalink.Duration
	// frozen is where songs stopped because their node went offline.
	frozen map[snowflake.ID]lavalink.Duration
}

// freeze keeps the player at a position until it is set again.
func (p *playheads) freeze(guildID snowflake.ID, position lavalink.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frozen == nil {
		p.frozen = map[snowflake.ID]lavalink.Duration{}
	}
	p.frozen[guildID] = position
}

func (p *playheads) unfreeze(guildID snowflake.ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.frozen, guildID)
}

func (p *playheads) frozenAt(guildID snowflake.ID) (lavalink.Duration, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	position, ok := p.frozen[guildID]
	return position, ok
}

func (p *playheads) drop(guildID snowflake.ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.players, guildID)
	delete(p.starting, guildID)
	delete(p.frozen, guildID)
}

// set notes that the player is at a position, where nothing is left of the sound from before.
func (p *playheads) set(guildID snowflake.ID, position lavalink.Duration, speed float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.players == nil {
		p.players = map[snowflake.ID]playhead{}
	}
	p.players[guildID] = playhead{since: position, changes: []speedChange{{from: position, speed: speed}}}
	delete(p.frozen, guildID)
}

// change notes that the player was told another speed when the count was at counted.
func (p *playheads) change(guildID snowflake.ID, counted lavalink.Duration, speed float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	head := p.players[guildID]
	head.changes = append(slices.Clone(head.changes), speedChange{from: max(counted, head.since) + frameBuffer, speed: speed})
	p.players[guildID] = head
}

// get returns the player's playhead. One that isn't known, after a restart, is taken to have had its speed all along.
func (p *playheads) get(guildID snowflake.ID, speed float64) playhead {
	p.mu.Lock()
	defer p.mu.Unlock()
	head, ok := p.players[guildID]
	if !ok {
		head = playhead{changes: []speedChange{{speed: speed}}}
		if p.players == nil {
			p.players = map[snowflake.ID]playhead{}
		}
		p.players[guildID] = head
	}
	return head
}

// startAt says where the next track of the guild starts.
func (p *playheads) startAt(guildID snowflake.ID, position lavalink.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.starting == nil {
		p.starting = map[snowflake.ID]lavalink.Duration{}
	}
	p.starting[guildID] = position
}

// started returns where the track that started did so.
func (p *playheads) started(guildID snowflake.ID) lavalink.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	position := p.starting[guildID]
	delete(p.starting, guildID)
	return position
}

// playbackSpeed is how much of the song plays in a second.
func playbackSpeed(filters lavalink.Filters) float64 {
	speed := 1.0
	if t := filters.Timescale; t != nil {
		// 0 is a value that wasn't set.
		if t.Speed > 0 {
			speed *= t.Speed
		}
		if t.Rate > 0 {
			speed *= t.Rate
		}
	}
	return speed
}

// countedPosition is Lavalink's position at a time.
func countedPosition(player *disgolink.Player, at time.Time) lavalink.Duration {
	counted := player.State.Position
	if !player.Paused && !player.State.Time.IsZero() {
		counted += lavalink.Duration(at.Sub(player.State.Time.Time).Milliseconds())
	}
	return counted
}

// songProgress is how far into the song the player is, how fast the song plays right now, which can still be the speed
// from before a change, and how long until that changes, 0 when it won't.
func (b *Bot) songProgress(player *disgolink.Player) (position lavalink.Duration, speed float64, next lavalink.Duration) {
	current := playbackSpeed(player.Filters)
	if player.Track == nil {
		return 0, current, 0
	}
	if position, ok := b.playheads.frozenAt(player.GuildID); ok {
		return position, 0, 0
	}
	return b.songProgressAt(player, time.Now())
}

func (b *Bot) songProgressAt(player *disgolink.Player, at time.Time) (position lavalink.Duration, speed float64, next lavalink.Duration) {
	position, speed, next = b.playheads.get(player.GuildID, playbackSpeed(player.Filters)).at(countedPosition(player, at))
	if !player.Track.Info.IsStream {
		position = min(position, player.Track.Info.Length)
	}
	return position, speed, next
}

// songPositionAt is how far into the song the player was at a time.
func (b *Bot) songPositionAt(player *disgolink.Player, at time.Time) lavalink.Duration {
	if player.Track == nil {
		return 0
	}
	position, _, _ := b.songProgressAt(player, at)
	return position
}

// SongPosition is how far into the song the player is. Use it instead of the player's own Position, which is wrong once
// the speed is changed. After a restart of the bot it is off until the next song or seek if the speed was changed in the
// middle of a song before, since where that happened isn't saved.
func (b *Bot) SongPosition(player *disgolink.Player) lavalink.Duration {
	position, _, _ := b.songProgress(player)
	return position
}

// moved notes that the player is at a position now, without waiting for Lavalink's next update.
func (b *Bot) moved(player *disgolink.Player, position lavalink.Duration) {
	b.playheads.set(player.GuildID, position, playbackSpeed(player.Filters))
	player.State.Position = position
	player.State.Time = lavalink.Timestamp{Time: time.Now()}
}

// Seek moves the player to a position in the song.
func (b *Bot) Seek(ctx context.Context, player *disgolink.Player, position lavalink.Duration) error {
	if err := player.Update(ctx, disgolink.WithPosition(position)); err != nil {
		return err
	}
	b.moved(player, position)
	return nil
}

// SetFilters sets the player's filters, and notes when that changes the speed.
func (b *Bot) SetFilters(ctx context.Context, player *disgolink.Player, filters lavalink.Filters) error {
	before := playbackSpeed(player.Filters)
	// Looked at first, so a player from before a restart is known with the speed it had.
	b.playheads.get(player.GuildID, before)
	if err := player.Update(ctx, disgolink.WithFilters(filters)); err != nil {
		return err
	}
	if speed := playbackSpeed(filters); speed != before && player.Track != nil {
		b.playheads.change(player.GuildID, countedPosition(player, time.Now()), speed)
	}
	return nil
}
