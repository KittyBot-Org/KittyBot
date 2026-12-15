package bot

import (
	"testing"

	"github.com/disgoorg/snowflake/v2"
)

func TestVoiceChecks(t *testing.T) {
	first, second := snowflake.ID(1), snowflake.ID(2)
	tests := []struct {
		name       string
		bot        *snowflake.ID
		user       *snowflake.ID
		mayControl bool
		mayPlay    bool
	}{
		{"same channel", &first, &first, true, true},
		{"another channel", &first, &second, false, false},
		{"user in no channel", &first, nil, false, false},
		{"bot in no channel", nil, &first, true, true},
		{"nobody in a channel", nil, nil, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkVoice(tt.bot, tt.user); (err == nil) != tt.mayControl {
				t.Errorf("checkVoice = %v, want allowed %t", err, tt.mayControl)
			}
			channel, err := playChannel(tt.bot, tt.user)
			if (err == nil) != tt.mayPlay {
				t.Errorf("playChannel = %v, want allowed %t", err, tt.mayPlay)
			}
			if err == nil && channel != *tt.user {
				t.Errorf("playChannel = %d, want the user's channel %d", channel, *tt.user)
			}
		})
	}
}
