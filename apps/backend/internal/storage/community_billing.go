package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

var ErrBillingInvalid = errors.New("некорректная сумма или параметры платежа")
var ErrBillingNotPending = errors.New("заявка уже рассмотрена или не найдена")

func billingRecommendedCents(isPro bool, keys int) int64 {
	rate, extra := int64(20000), int64(3000)
	if isPro {
		rate, extra = 30000, 5000
	}
	if keys > 3 {
		rate += int64(keys-3) * extra
	}
	return rate
}

// The marker and the destructive reset are committed together, so a failed
// startup or a repeated startup cannot clear newly entered payments.
func (s *Storage) migrateCommunityBilling() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations(version, description) VALUES (10, 'community_billing')`)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return tx.Commit()
	}
	_, err = tx.Exec(`
 CREATE TABLE billing_node_costs (node_id INTEGER PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE, monthly_cents INTEGER NOT NULL CHECK(monthly_cents >= 0));
 CREATE TABLE billing_paid_until (user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, paid_until DATETIME NOT NULL);
 CREATE TABLE billing_payment_details (record_id INTEGER PRIMARY KEY REFERENCES billing_records(id) ON DELETE CASCADE, rate_cents INTEGER NOT NULL, period_start DATETIME NOT NULL, period_end DATETIME NOT NULL, confirmed_at DATETIME NOT NULL);
 CREATE TABLE billing_allocations (record_id INTEGER NOT NULL REFERENCES billing_records(id) ON DELETE CASCADE, month TEXT NOT NULL, amount_cents INTEGER NOT NULL CHECK(amount_cents >= 0), PRIMARY KEY(record_id, month));
 CREATE INDEX billing_allocations_month ON billing_allocations(month);
 DELETE FROM billing_records;
 UPDATE users SET billing_snoozed_until = NULL;
 INSERT INTO billing_paid_until(user_id, paid_until) SELECT id, datetime('now', '+15 days') FROM users;
 INSERT INTO announcements(title, content, category, is_pinned, author_name) SELECT 'Обновление системы взносов', 'История прежних отметок об оплате очищена при переходе на новую систему. Всем пользователям предоставлено 15 дней до следующего напоминания. Теперь укажите сумму после перевода: взнос будет учтён после подтверждения администратором. Предоплата продлевает оплаченный период.', 'billing', 0, 'Система' WHERE EXISTS (SELECT 1 FROM users);
 `)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Monetary values cross the API in rubles, but calculations and allocations
// use integer kopecks and reject fractions smaller than one kopeck.
func billingCents(amount float64, allowZero bool) (int64, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount < 0 || (!allowZero && amount == 0) || amount > 1000000000 {
		return 0, ErrBillingInvalid
	}
	cents := math.Round(amount * 100)
	if math.Abs(amount*100-cents) > 0.000001 {
		return 0, ErrBillingInvalid
	}
	return int64(cents), nil
}

func (s *Storage) SubmitBillingPayment(ctx context.Context, userID int64, amount float64, note string) (*models.BillingRecord, error) {
	cents, err := billingCents(amount, false)
	if err != nil {
		return nil, err
	}
	if len(note) > 2000 {
		return nil, ErrBillingInvalid
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO billing_records(user_id,username,amount,currency,period_month,status,note)
 SELECT id,username,?,'RUB',?,'pending',? FROM users WHERE id=?`, float64(cents)/100, time.Now().UTC().Format("2006-01"), strings.TrimSpace(note), userID)
	if err != nil {
		return nil, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, sql.ErrNoRows
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.getBillingRecord(ctx, id)
}

func (s *Storage) getBillingRecord(ctx context.Context, id int64) (*models.BillingRecord, error) {
	var rec models.BillingRecord
	err := s.db.QueryRowContext(ctx, `SELECT id,user_id,username,amount,currency,period_month,status,note,created_at FROM billing_records WHERE id=?`, id).Scan(&rec.ID, &rec.UserID, &rec.Username, &rec.Amount, &rec.Currency, &rec.PeriodMonth, &rec.Status, &rec.Note, &rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// confirmBillingTx first claims the pending record with a write, serializing
// confirmations before reading the user's current paid-until value.
func confirmBillingTx(ctx context.Context, tx *sql.Tx, id int64, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE billing_records SET status='confirmed' WHERE id=? AND status='pending'`, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrBillingNotPending
	}
	var userID int64
	var amount float64
	var isPro, keys int
	var created time.Time
	var paid sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT r.user_id,r.amount,u.is_pro,u.created_at,p.paid_until,(SELECT COUNT(*) FROM client_configs WHERE user_id=u.id) FROM billing_records r JOIN users u ON u.id=r.user_id LEFT JOIN billing_paid_until p ON p.user_id=u.id WHERE r.id=?`, id).Scan(&userID, &amount, &isPro, &created, &paid, &keys)
	if err != nil {
		return err
	}
	cents, err := billingCents(amount, false)
	if err != nil {
		return err
	}
	rate := billingRecommendedCents(isPro != 0, keys)
	paidUntil := created.UTC().Add(30 * 24 * time.Hour)
	if paid.Valid {
		paidUntil = paid.Time.UTC()
	}
	start := now.UTC()
	if paidUntil.After(start) {
		start = paidUntil
	}
	end, allocations, err := allocateBillingPayment(now, paidUntil, cents, rate)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBillingInvalid, err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_paid_until(user_id,paid_until) VALUES(?,?) ON CONFLICT(user_id) DO UPDATE SET paid_until=excluded.paid_until`, userID, end)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_payment_details(record_id,rate_cents,period_start,period_end,confirmed_at) VALUES(?,?,?,?,?)`, id, rate, start, end, now.UTC())
	if err != nil {
		return err
	}
	for _, a := range allocations {
		if _, err = tx.ExecContext(ctx, `INSERT INTO billing_allocations(record_id,month,amount_cents) VALUES(?,?,?)`, id, a.Month, a.Cents); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET billing_snoozed_until=NULL WHERE id=?`, userID)
	return err
}

func (s *Storage) ConfirmBillingPayment(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = confirmBillingTx(ctx, tx, id, time.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Storage) RejectBillingPayment(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE billing_records SET status='rejected' WHERE id=? AND status='pending'`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrBillingNotPending
	}
	return nil
}

// RecordPayment is for trusted administrative callers only.
func (s *Storage) RecordPayment(ctx context.Context, userID int64, _ string, amount float64, note string) (*models.BillingRecord, error) {
	cents, err := billingCents(amount, false)
	if err != nil {
		return nil, err
	}
	if len(note) > 2000 {
		return nil, ErrBillingInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `INSERT INTO billing_records(user_id,username,amount,currency,period_month,status,note) SELECT id,username,?,'RUB',?,'pending',? FROM users WHERE id=?`, float64(cents)/100, now.Format("2006-01"), strings.TrimSpace(note), userID)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, sql.ErrNoRows
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err = confirmBillingTx(ctx, tx, id, now); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return s.getBillingRecord(ctx, id)
}

func (s *Storage) GetBillingCollection(ctx context.Context, now time.Time) (models.BillingCollection, error) {
	month := now.UTC().Format("2006-01")
	var collected, costs int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT SUM(a.amount_cents) FROM billing_allocations a JOIN billing_records r ON r.id=a.record_id WHERE a.month=? AND r.status='confirmed'),0), COALESCE((SELECT SUM(monthly_cents) FROM billing_node_costs c JOIN nodes n ON n.id=c.node_id),0)`, month).Scan(&collected, &costs)
	if err != nil {
		return models.BillingCollection{}, err
	}
	// Costs are nonnegative; round half a kopeck up.
	target := (costs*3 + 1) / 2
	return models.BillingCollection{Month: month, Collected: float64(collected) / 100, Target: float64(target) / 100}, nil
}

func (s *Storage) GetBillingNodeCosts(ctx context.Context) ([]models.BillingNodeCost, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,n.name,COALESCE(c.monthly_cents,0) FROM nodes n LEFT JOIN billing_node_costs c ON c.node_id=n.id ORDER BY n.name,n.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	costs := []models.BillingNodeCost{}
	for rows.Next() {
		var c models.BillingNodeCost
		var cents int64
		if err = rows.Scan(&c.ID, &c.Name, &cents); err != nil {
			return nil, err
		}
		c.MonthlyCost = float64(cents) / 100
		costs = append(costs, c)
	}
	return costs, rows.Err()
}

func (s *Storage) SetBillingNodeCost(ctx context.Context, id int64, amount float64) error {
	cents, err := billingCents(amount, true)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO billing_node_costs(node_id,monthly_cents) SELECT id,? FROM nodes WHERE id=? ON CONFLICT(node_id) DO UPDATE SET monthly_cents=excluded.monthly_cents`, cents, id)
	if err != nil {
		return fmt.Errorf("save server cost: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
