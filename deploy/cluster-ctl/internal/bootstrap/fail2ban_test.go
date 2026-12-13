package bootstrap

import (
	"errors"
	"strings"
	"testing"
)

func TestSSHFail2banReportsOnlyKnownResults(t *testing.T) {
	for _, tt := range []struct {
		name, output, state string
		runErr              error
		wantErr             bool
	}{
		{"fresh", "AVARI_FAIL2BAN installed", "installed", nil, false},
		{"repeat", "AVARI_FAIL2BAN already_configured", "already_configured", nil, false},
		{"operator", "AVARI_FAIL2BAN existing_configuration", "existing_configuration", nil, false},
		{"rollback", "AVARI_FAIL2BAN rolled_back_enable\nprivate diagnostic", "rolled_back_enable", errors.New("private upstream error"), true},
		{"unknown output", "AVARI_FAIL2BAN private diagnostic", "unverified", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := &recordingExecutor{runOutput: tt.output, runErr: tt.runErr}
			result, err := configureSSHFail2ban(t.Context(), e)
			if result.State != tt.state || (err != nil) != tt.wantErr {
				t.Fatalf("unexpected result %+v, error %v", result, err)
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("raw target output leaked")
			}
		})
	}
}
