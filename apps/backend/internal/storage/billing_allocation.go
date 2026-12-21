package storage

import (
	"errors"
	"math/big"
	"time"
)

// billingAllocation is a fixed share of a confirmed payment in one UTC month.
type billingAllocation struct {
	Month string
	Cents int64
}

// allocateBillingPayment computes a paid interval and distributes its amount
// across calendar months. All amounts are integer kopecks.
func allocateBillingPayment(now, paidUntil time.Time, amount, monthlyRate int64) (time.Time, []billingAllocation, error) {
	if amount <= 0 || monthlyRate <= 0 {
		return time.Time{}, nil, errors.New("payment and recommended amount must be positive")
	}
	start := now.UTC()
	if paidUntil.After(start) {
		start = paidUntil.UTC()
	}
	// Round the paid interval down to whole seconds and reject impractically
	// large durations before converting to time.Duration.
	seconds := new(big.Int).Mul(big.NewInt(amount), big.NewInt(30*24*60*60))
	seconds.Quo(seconds, big.NewInt(monthlyRate))
	if !seconds.IsInt64() || seconds.Int64() <= 0 || seconds.Int64() > int64((100*365*24*time.Hour)/time.Second) {
		return time.Time{}, nil, errors.New("payment duration is out of range")
	}
	totalSeconds := seconds.Int64()
	end := start.Add(time.Duration(totalSeconds) * time.Second)
	var allocations []billingAllocation
	var assigned int64
	for cursor := start; cursor.Before(end); {
		boundary := time.Date(cursor.Year(), cursor.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		if boundary.After(end) {
			boundary = end
		}
		// Cumulative rounding avoids losing or inventing kopecks.
		elapsed := int64(boundary.Sub(start) / time.Second)
		cumulative := new(big.Int).Mul(big.NewInt(amount), big.NewInt(elapsed))
		cumulative.Quo(cumulative, big.NewInt(totalSeconds))
		share := cumulative.Int64() - assigned
		allocations = append(allocations, billingAllocation{Month: cursor.Format("2006-01"), Cents: share})
		assigned += share
		cursor = boundary
	}
	return end, allocations, nil
}
