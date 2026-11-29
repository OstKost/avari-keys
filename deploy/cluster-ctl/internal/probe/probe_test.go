package probe

import (
	"context"
	"testing"
	"time"
)

func TestCidrsOverlap(t *testing.T) {
	c1 := "10.8.0.0/24"
	c2 := "10.8.0.128/25"
	c3 := "192.168.1.0/24"

	if !cidrsOverlap(c1, c2) {
		t.Fatalf("expected 10.8.0.0/24 and 10.8.0.128/25 to overlap")
	}

	if cidrsOverlap(c1, c3) {
		t.Fatalf("expected 10.8.0.0/24 and 192.168.1.0/24 not to overlap")
	}
}

func TestLocalProberBasic(t *testing.T) {
	p := NewLocalProber()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res, err := p.ProbeNode(ctx, "localhost")
	if err != nil {
		t.Fatalf("unexpected error probing node: %v", err)
	}

	if res == nil {
		t.Fatal("expected non-nil probe result")
	}
	if len(res.Ports) == 0 {
		t.Fatal("expected ports to be checked")
	}
	if len(res.Subnets) == 0 {
		t.Fatal("expected subnets to be checked")
	}
}
