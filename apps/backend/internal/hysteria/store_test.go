package hysteria

import "testing"

func TestCheckServiceRunningUsesSystemdStatus(t *testing.T) {
	original := hysteriaServiceIsActive
	t.Cleanup(func() { hysteriaServiceIsActive = original })

	hysteriaServiceIsActive = func() bool { return false }
	if (&Store{}).CheckServiceRunning() {
		t.Fatal("stopped service must not be reported as available")
	}

	hysteriaServiceIsActive = func() bool { return true }
	if !(&Store{}).CheckServiceRunning() {
		t.Fatal("active service must be reported as available")
	}
}
