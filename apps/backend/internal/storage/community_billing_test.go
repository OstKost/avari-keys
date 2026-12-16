package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
)

func TestCommunityBillingLifecycle(t *testing.T) {
	s, cleanup := createTestDB(t)
	defer cleanup()
	ctx := context.Background()
	user, err := s.CreateUser(ctx, "billing-new", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	node, err := s.CreateNode(ctx, "One", "direct", "NL", "", "https://node.test", "token", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	inactive, err := s.CreateNode(ctx, "Two", "direct", "NL", "", "https://node2.test", "token", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB().Exec(`UPDATE nodes SET is_active=0 WHERE id=?`, inactive.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.SetBillingNodeCost(ctx, node.ID, 1000); err != nil {
		t.Fatal(err)
	}
	if err = s.SetBillingNodeCost(ctx, inactive.ID, 200.01); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetBillingCollection(ctx, time.Now())
	if err != nil || c.Target != 1800.02 || c.Collected != 0 {
		t.Fatalf("initial collection=%+v err=%v", c, err)
	}
	if err = s.SetBillingNodeCost(ctx, 999999, 10); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing node: %v", err)
	}
	if err = s.SetBillingNodeCost(ctx, node.ID, 1.001); !errors.Is(err, storage.ErrBillingInvalid) {
		t.Fatalf("fractional kopeck: %v", err)
	}
	if _, err = s.DB().Exec(`INSERT INTO billing_paid_until(user_id,paid_until) VALUES(?,?)`, user.ID, time.Now().UTC().Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	before, err := s.GetBillingStatus(ctx, user.ID)
	if err != nil || !before.IsDue {
		t.Fatalf("before=%+v err=%v", before, err)
	}
	for _, amount := range []float64{0, -1, 0.001} {
		if _, err = s.SubmitBillingPayment(ctx, user.ID, amount, ""); !errors.Is(err, storage.ErrBillingInvalid) {
			t.Fatalf("invalid amount %v: %v", amount, err)
		}
	}
	rec, err := s.SubmitBillingPayment(ctx, user.ID, 300, "test")
	if err != nil || rec.Status != "pending" {
		t.Fatalf("submit=%+v err=%v", rec, err)
	}
	pending, err := s.GetBillingStatus(ctx, user.ID)
	if err != nil || pending.IsDue || pending.Status != "pending" || !pending.NextDueAt.Equal(before.NextDueAt) {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	c, err = s.GetBillingCollection(ctx, time.Now())
	if err != nil || c.Collected != 0 {
		t.Fatalf("pending collection=%+v err=%v", c, err)
	}
	if err = s.ConfirmBillingPayment(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfirmBillingPayment(ctx, rec.ID); !errors.Is(err, storage.ErrBillingNotPending) {
		t.Fatalf("duplicate confirmation: %v", err)
	}
	after, err := s.GetBillingStatus(ctx, user.ID)
	if err != nil || after.Status != "paid" || after.DaysRemaining < 44 || after.DaysRemaining > 45 {
		t.Fatalf("after=%+v err=%v", after, err)
	}
	var amount, rate int64
	if err = s.DB().QueryRow(`SELECT SUM(amount_cents) FROM billing_allocations WHERE record_id=?`, rec.ID).Scan(&amount); err != nil || amount != 30000 {
		t.Fatalf("allocations=%d err=%v", amount, err)
	}
	if err = s.DB().QueryRow(`SELECT rate_cents FROM billing_payment_details WHERE record_id=?`, rec.ID).Scan(&rate); err != nil || rate != 20000 {
		t.Fatalf("rate=%d err=%v", rate, err)
	}
	future, err := s.SubmitBillingPayment(ctx, user.ID, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RejectBillingPayment(ctx, future.ID); err != nil {
		t.Fatal(err)
	}
	rejected, err := s.GetBillingStatus(ctx, user.ID)
	if err != nil || !rejected.NextDueAt.Equal(after.NextDueAt) || rejected.Status != "paid" {
		t.Fatalf("rejected=%+v err=%v", rejected, err)
	}
	added, err := s.RecordPayment(ctx, user.ID, "", 100, "")
	if err != nil || added.Status != "confirmed" {
		t.Fatalf("admin record=%+v err=%v", added, err)
	}
	extended, err := s.GetBillingStatus(ctx, user.ID)
	if err != nil || extended.NextDueAt.Sub(after.NextDueAt) != 15*24*time.Hour {
		t.Fatalf("extension %+v err=%v", extended, err)
	}
	if _, err = s.DB().Exec(`DELETE FROM nodes WHERE id=?`, node.ID); err != nil {
		t.Fatal(err)
	}
	c, err = s.GetBillingCollection(ctx, time.Now())
	if err != nil || c.Target != 300.02 {
		t.Fatalf("deleted node goal=%+v err=%v", c, err)
	}
}

func TestCommunityBillingConcurrentConfirmation(t *testing.T) {
	s, cleanup := createTestDB(t)
	defer cleanup()
	ctx := context.Background()
	user, err := s.CreateUser(ctx, "concurrent", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.SubmitBillingPayment(ctx, user.ID, 200, "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { defer wg.Done(); errs <- s.ConfirmBillingPayment(ctx, r.ID) }()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, storage.ErrBillingNotPending) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successes=%d", successes)
	}
	var total int64
	if err = s.DB().QueryRow(`SELECT SUM(amount_cents) FROM billing_allocations WHERE record_id=?`, r.ID).Scan(&total); err != nil || total != 20000 {
		t.Fatalf("total %d err %v", total, err)
	}
}

func TestCommunityBillingMigrationOnlyOnce(t *testing.T) {
	t.Setenv("ADMIN_USER", "BillingAdmin")
	t.Setenv("ADMIN_PASSWORD", "StrongPassword123!")
	path := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "legacy-billing", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB().Exec(`DROP TABLE billing_allocations; DROP TABLE billing_payment_details; DROP TABLE billing_paid_until; DROP TABLE billing_node_costs; DELETE FROM schema_migrations WHERE version=10; UPDATE users SET billing_snoozed_until=datetime('now','+7 days'); INSERT INTO billing_records(user_id,username,amount,period_month,status) VALUES(?, ?, 200, '2026-01','confirmed')`, u.ID, u.Username)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.GetBillingStatus(ctx, u.ID)
	if err != nil || len(st.History) != 0 || st.SnoozedUntil != nil || st.DaysRemaining != 15 {
		t.Fatalf("migrated status=%+v err=%v", st, err)
	}
	var count int
	if err = s.DB().QueryRow(`SELECT COUNT(*) FROM announcements WHERE title='Обновление системы взносов'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("news count=%d err=%v", count, err)
	}
	if _, err = s.SubmitBillingPayment(ctx, u.ID, 50, ""); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st, err = s.GetBillingStatus(ctx, u.ID)
	if err != nil || len(st.History) != 1 || st.Status != "pending" {
		t.Fatalf("reopened status=%+v err=%v", st, err)
	}
	if err = s.DB().QueryRow(`SELECT COUNT(*) FROM announcements WHERE title='Обновление системы взносов'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("reopened news count=%d err=%v", count, err)
	}
	graceEnd := st.NextDueAt
	if err = s.ConfirmBillingPayment(ctx, st.History[0].ID); err != nil {
		t.Fatal(err)
	}
	st, err = s.GetBillingStatus(ctx, u.ID)
	if err != nil || st.NextDueAt.Sub(graceEnd) != 180*time.Hour {
		t.Fatalf("payment must extend grace: %+v %v", st, err)
	}
}

func TestCommunityBillingMigrationRollsBackOnFailure(t *testing.T) {
	t.Setenv("ADMIN_USER", "BillingAdmin")
	t.Setenv("ADMIN_PASSWORD", "StrongPassword123!")
	path := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.CreateUser(context.Background(), "legacy-rollback", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB().Exec(`DROP TABLE billing_allocations; DROP TABLE billing_payment_details; DROP TABLE billing_paid_until; DROP TABLE billing_node_costs; DELETE FROM schema_migrations WHERE version=10; INSERT INTO billing_records(user_id,username,amount,period_month,status) VALUES(?, ?, 200, '2026-01','confirmed'); CREATE TRIGGER reject_billing_news BEFORE INSERT ON announcements BEGIN SELECT RAISE(ABORT, 'simulated failure'); END;`, u.ID, u.Username)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = storage.NewSQLiteStorage(path); err == nil {
		t.Fatal("migration unexpectedly succeeded")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var records, marker, tables int
	if err = db.QueryRow(`SELECT COUNT(*) FROM billing_records WHERE user_id=?`, u.ID).Scan(&records); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version=10`).Scan(&marker); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='billing_paid_until'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if records != 1 || marker != 0 || tables != 0 {
		t.Fatalf("partial migration: records=%d marker=%d tables=%d", records, marker, tables)
	}
}

func TestCommunityBillingRateFixedAtConfirmation(t *testing.T) {
	s, cleanup := createTestDB(t)
	defer cleanup()
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "billing-rate", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := s.SubmitBillingPayment(ctx, u.ID, 300, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetUserPro(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfirmBillingPayment(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	var rate, total int64
	var periodEnd time.Time
	if err = s.DB().QueryRow(`SELECT rate_cents,period_end FROM billing_payment_details WHERE record_id=?`, rec.ID).Scan(&rate, &periodEnd); err != nil {
		t.Fatal(err)
	}
	if rate != 30000 {
		t.Fatalf("rate should be current PRO amount: %d", rate)
	}
	if err = s.SetUserPro(ctx, u.ID, false); err != nil {
		t.Fatal(err)
	}
	if err = s.DB().QueryRow(`SELECT SUM(amount_cents) FROM billing_allocations WHERE record_id=?`, rec.ID).Scan(&total); err != nil || total != 30000 {
		t.Fatalf("allocations after tariff change: %d %v", total, err)
	}
	status, err := s.GetBillingStatus(ctx, u.ID)
	if err != nil || !status.NextDueAt.Equal(periodEnd) {
		t.Fatalf("tariff change altered paid period: %+v %v", status, err)
	}
}

func TestCommunityBillingConcurrentDifferentPaymentsExtendPeriod(t *testing.T) {
	s, cleanup := createTestDB(t)
	defer cleanup()
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "billing-concurrent-distinct", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.GetBillingStatus(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.SubmitBillingPayment(ctx, u.ID, 200, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.SubmitBillingPayment(ctx, u.ID, 200, "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	for _, id := range []int64{first.ID, second.ID} {
		go func(id int64) { defer wg.Done(); errs <- s.ConfirmBillingPayment(ctx, id) }(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	after, err := s.GetBillingStatus(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := after.NextDueAt.Sub(before.NextDueAt); got != 60*24*time.Hour {
		t.Fatalf("paid period changed by %s, expected 60 days", got)
	}
}

func TestCommunityBillingRejectedOverdueRequestResumesReminder(t *testing.T) {
	s, cleanup := createTestDB(t)
	defer cleanup()
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "billing-rejected-due", "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB().Exec(`INSERT INTO billing_paid_until(user_id,paid_until) VALUES(?,?)`, u.ID, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	rec, err := s.SubmitBillingPayment(ctx, u.ID, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.GetBillingStatus(ctx, u.ID)
	if err != nil || pending.IsDue || pending.Status != "pending" {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if err = s.RejectBillingPayment(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	rejected, err := s.GetBillingStatus(ctx, u.ID)
	if err != nil || !rejected.IsDue || rejected.Status != "due" {
		t.Fatalf("rejected: %+v %v", rejected, err)
	}
	if !rejected.NextDueAt.Equal(pending.NextDueAt) {
		t.Fatalf("rejection changed paid period")
	}
}
