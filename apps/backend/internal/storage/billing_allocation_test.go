package storage

import (
	"testing"
	"time"
)

func TestAllocateBillingPaymentAcrossMonths(t *testing.T) {
	start := time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC)
	end, shares, err := allocateBillingPayment(start, time.Time{}, 45000, 30000)
	if err != nil {
		t.Fatal(err)
	}
	if want := start.Add(45 * 24 * time.Hour); !end.Equal(want) {
		t.Fatalf("end = %v, want %v", end, want)
	}
	if len(shares) != 3 || shares[0].Cents != 16000 || shares[1].Cents != 28000 || shares[2].Cents != 1000 {
		t.Fatalf("unexpected shares: %+v", shares)
	}
}

func TestAllocateBillingPaymentExtendsPaidPeriod(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	paidUntil := now.Add(15 * 24 * time.Hour)
	end, shares, err := allocateBillingPayment(now, paidUntil, 1, 30000)
	if err != nil || !end.Equal(paidUntil.Add(86*time.Second)) || len(shares) != 1 || shares[0].Cents != 1 {
		t.Fatalf("end=%v shares=%+v err=%v", end, shares, err)
	}
	if _, _, err := allocateBillingPayment(now, paidUntil, 0, 30000); err == nil {
		t.Fatal("zero payment accepted")
	}
}
