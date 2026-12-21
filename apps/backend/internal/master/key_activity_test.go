package master

import "testing"

func TestMatchesKeyActivity(t *testing.T) {
	const now int64 = 2000000000
	cases := []struct {
		activity string
		epoch    int64
		want     bool
	}{
		{"never", 0, true}, {"never", now, false},
		{"online", now - 899, true}, {"online", now - 900, false}, {"online", 0, false},
		{"active_week", now - 7*86400, true}, {"active_week", now - 7*86400 - 1, false},
		{"zombies", 0, true}, {"zombies", now - 30*86400, false}, {"zombies", now - 30*86400 - 1, true},
	}
	for _, c := range cases {
		if got := matchesKeyActivity(c.epoch, c.activity, now); got != c.want {
			t.Errorf("%s %d: got %v, want %v", c.activity, c.epoch, got, c.want)
		}
	}
}
