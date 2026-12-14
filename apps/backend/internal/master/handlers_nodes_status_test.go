package master

import (
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func TestPublicNodeStatus(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name    string
		blocked bool
		online  bool
		status  models.StatusDetail
		ok      bool
		want    string
		reason  bool
	}{
		{
			name:    "blocked wins over cached data",
			blocked: true,
			online:  true,
			status:  models.StatusDetail{State: "green", CheckedAt: now},
			ok:      true,
			want:    "blocked",
			reason:  true,
		},
		{
			name:   "green and online",
			online: true,
			status: models.StatusDetail{State: "green", CheckedAt: now},
			ok:     true,
			want:   "online",
		},
		{
			name:   "green but API offline",
			online: false,
			status: models.StatusDetail{State: "green", CheckedAt: now},
			ok:     true,
			want:   "offline",
			reason: true,
		},
		{
			name:   "yellow",
			online: true,
			status: models.StatusDetail{State: "yellow", CheckedAt: now},
			ok:     true,
			want:   "degraded",
			reason: true,
		},
		{
			name:   "red",
			online: true,
			status: models.StatusDetail{State: "red", CheckedAt: now},
			ok:     true,
			want:   "offline",
			reason: true,
		},
		{
			name:   "no sample yet",
			online: false,
			ok:     false,
			want:   "unknown",
		},
		{
			name:   "online without a server sample",
			online: true,
			ok:     false,
			want:   "online",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := publicNodeStatus(tc.blocked, tc.online, tc.status, tc.ok)
			if got.State != tc.want {
				t.Fatalf("state = %q, want %q", got.State, tc.want)
			}
			if tc.reason && got.Reason == "" {
				t.Fatalf("expected a user-facing reason for %q", tc.want)
			}
			if tc.blocked && got.CheckedAt != nil {
				t.Fatalf("blocked status must not expose a stale check timestamp")
			}
		})
	}
}
