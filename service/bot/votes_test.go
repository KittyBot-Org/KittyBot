package bot

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgolink/v4/lavalink"
	"github.com/disgoorg/snowflake/v2"

	"github.com/kittybot-org/kittybot/internal/botwire"
	"github.com/kittybot-org/kittybot/internal/cacheclient"
	"github.com/kittybot-org/kittybot/internal/db/dbsqlc"
)

func TestVotesNeeded(t *testing.T) {
	for listeners, want := range map[int]int{3: 2, 4: 3, 5: 3, 10: 6} {
		if got := votesNeeded(listeners); got != want {
			t.Errorf("votesNeeded(%d) = %d, want %d", listeners, got, want)
		}
	}
}

func TestCountVotes(t *testing.T) {
	listeners := []cacheclient.VoiceMember{listener(1, false, 0), listener(2, false, 0), listener(3, true, 0)}
	listening := humans(listeners)
	if !slices.Equal(listening, []snowflake.ID{1, 2}) {
		t.Fatalf("humans = %v, bots don't count", listening)
	}
	// Who left the voice channel doesn't count anymore.
	if got := countVotes([]snowflake.ID{1, 2, 4}, listening); got != 2 {
		t.Fatalf("countVotes = %d, want 2", got)
	}
}

func TestBypassesVotes(t *testing.T) {
	withRole := dbsqlc.Guild{DjRoleID: int64(djRole)}
	noRole := dbsqlc.Guild{DjRoleID: -1}
	tests := []struct {
		name        string
		settings    dbsqlc.Guild
		roles       []snowflake.ID
		permissions discord.Permissions
		want        bool
	}{
		{"dj", withRole, []snowflake.ID{djRole}, 0, true},
		{"administrator", noRole, nil, discord.PermissionAdministrator, true},
		{"manage server", noRole, nil, discord.PermissionManageGuild, true},
		{"member", withRole, []snowflake.ID{1}, discord.PermissionSendMessages, false},
		{"dj role without a dj role set", noRole, []snowflake.ID{djRole}, 0, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := bypassesVotes(test.settings, test.roles, test.permissions); got != test.want {
				t.Fatalf("bypassesVotes = %t, want %t", got, test.want)
			}
		})
	}
}

func TestProposalStoreVote(t *testing.T) {
	var store proposalStore
	now := time.Now()

	vote := testProposal(1, 10, "skip")
	vote.Kind = botwire.ProposalVote
	added, created, err := store.add(vote, now)
	if err != nil || !created {
		t.Fatalf("add = %v, %t, %v", added, created, err)
	}
	if !added.ExpiresAt.Equal(now.Add(voteTTL)) || !slices.Equal(added.Voters, []snowflake.ID{10}) {
		t.Fatalf("vote expires %s with voters %v, want who proposed it", added.ExpiresAt, added.Voters)
	}
	// A DJ proposal to do the same is its own.
	dj := testProposal(1, 11, "dj|skip")
	if _, created, _ = store.add(dj, now); !created {
		t.Fatal("expected a DJ proposal next to the vote")
	}
	if list := store.list(1, botwire.ProposalDJ, now); len(list) != 1 || list[0].Kind != botwire.ProposalDJ {
		t.Fatalf("DJ proposals = %v", list)
	}

	voted, ok, found := store.vote(1, added.ID, 12, now)
	if !found || !ok || !slices.Equal(voted.Voters, []snowflake.ID{10, 12}) {
		t.Fatalf("vote = %v, %t, %t", voted.Voters, ok, found)
	}
	if _, ok, _ = store.vote(1, added.ID, 12, now); ok {
		t.Fatal("voting twice counted")
	}
	// DJ proposals take no votes, and expired votes are over.
	if _, _, found = store.vote(1, store.list(1, botwire.ProposalDJ, now)[0].ID, 12, now); found {
		t.Fatal("voted for a DJ proposal")
	}
	if _, _, found = store.vote(1, added.ID, 13, now.Add(voteTTL)); found {
		t.Fatal("voted for an expired vote")
	}

	if dropped := store.dropKind(1, botwire.ProposalVote); len(dropped) != 1 || dropped[0].ID != added.ID {
		t.Fatalf("dropKind = %v", dropped)
	}
	if list := store.list(1, botwire.ProposalDJ, now); len(list) != 1 {
		t.Fatal("dropping the votes dropped the DJ proposal")
	}
}

func TestDuplicateIndices(t *testing.T) {
	track := func(source string, identifier string) lavalink.Track {
		return lavalink.Track{Info: lavalink.TrackInfo{SourceName: source, Identifier: identifier}}
	}
	tracks := []lavalink.Track{
		track("youtube", "a"), track("youtube", "b"), track("youtube", "a"),
		// The same id from another source is another song.
		track("spotify", "a"), track("youtube", "b"), track("youtube", "a"),
	}
	if got := DuplicateIndices(tracks); !slices.Equal(got, []int{2, 4, 5}) {
		t.Fatalf("DuplicateIndices = %v", got)
	}
}

func TestSwapQueueTracks(t *testing.T) {
	f, node := newFakeQueue(t, "a", "b", "c")
	if err := SwapQueueTracks(context.Background(), node, 1, 0, 2); err != nil {
		t.Fatal(err)
	}
	if got := f.encoded(); !slices.Equal(got, []string{"c", "b", "a"}) {
		t.Errorf("queue = %v", got)
	}
	if err := SwapQueueTracks(context.Background(), node, 1, 0, 3); err == nil {
		t.Error("swapping with a song that isn't in the queue should fail")
	}
}
