package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestVIPMigrationAndExpiry(t *testing.T) {
	dir := storeDir(t)
	db, err := sql.Open("sqlite", filepath.Join(dir, DBFile)+dsnParams)
	if err != nil {
		t.Fatal(err)
	}
	old := &sqlStore{db: db}
	defer old.Close()
	err = old.withTx(func(tx *sql.Tx) error {
		for _, migrate := range sqliteMigrations[:3] {
			if err := migrate(tx); err != nil {
				return err
			}
		}
		_, err := tx.Exec("PRAGMA user_version = 3")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.CreateUser(User{ID: "legacy", Username: "legacy"}); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s := store.(*sqlStore)
	if initial, err := s.VIP("legacy"); err != nil || initial.Active || initial.ExpiresAt != 0 {
		t.Fatalf("initial VIP %+v: %v", initial, err)
	}
	now := time.Now().UnixMilli()
	seconds, err := VIPDuration(15, "minutes")
	if err != nil || seconds != 900 {
		t.Fatalf("VIP duration: %d, %v", seconds, err)
	}
	if _, err := VIPDuration(math.MaxInt64, "days"); !errors.Is(err, ErrVIPDuration) {
		t.Fatalf("overflow duration accepted: %v", err)
	}
	if err := s.withTx(func(tx *sql.Tx) error {
		grant, err := changeVIP(tx, "legacy", "admin", "first", seconds, false, now)
		if err != nil || grant.After != now+900_000 {
			return fmt.Errorf("short grant %+v: %v", grant, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int64{-1, 0, 1} {
		status, err := vipStatus(s.db, "legacy", now+900_000+offset)
		if err != nil || status.Active != (offset < 0) {
			t.Fatalf("boundary %+v: %v", status, err)
		}
	}
}

func TestVIPConcurrentGrantsAreAdditiveAndIdempotent(t *testing.T) {
	s, _ := newTestStore(t)
	if err := s.CreateUser(User{ID: "u", Username: "tester"}); err != nil {
		t.Fatal(err)
	}
	audit := AuditEntry{ActorID: "admin"}
	grant, err := s.ChangeVIP("u", "start", 60, false, audit)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 12)
	for i := 0; i < cap(results); i++ {
		go func() {
			_, err := s.ChangeVIP("u", fmt.Sprint(i%6), 3600, false, audit)
			results <- err
		}()
	}
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	status, err := s.VIP("u")
	if err != nil || status.ExpiresAt != grant.After+6*3600_000 {
		t.Fatalf("concurrent renewals %+v: %v", status, err)
	}
	entries, err := s.ListAudit(AuditFilter{Action: "vip_grant"})
	if err != nil || len(entries) != 7 {
		t.Fatalf("expected each grant audited once, got %d: %v", len(entries), err)
	}
}

func TestBenefitRedemptionRollbackAndCodeExpiry(t *testing.T) {
	st, _ := newTestStore(t)
	s := st.(*sqlStore)
	audit := AuditEntry{ActorID: "admin"}
	if err := s.CreateUser(User{ID: "u", Username: "tester"}); err != nil {
		t.Fatal(err)
	}
	expiresAt := time.Now().Add(time.Minute).UnixMilli()
	codes, err := s.CreateBenefitCodes(7200, expiresAt, 3, audit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER abort_vip_grant BEFORE INSERT ON vip_grants
		BEGIN SELECT RAISE(ABORT, 'test grant failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemBenefitCode("u", codes[0].Code); err == nil {
		t.Fatal("grant unexpectedly succeeded")
	}
	list, err := s.BenefitCodes(0, 10)
	if err != nil || len(list) != 3 || list[2].Used || list[2].UsedBy != "" {
		t.Fatalf("failed transaction left a used marker: %+v, %v", list, err)
	}
	if status, err := s.VIP("u"); err != nil || status.Active {
		t.Fatalf("failed transaction activated VIP: %+v, %v", status, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER abort_vip_grant"); err != nil {
		t.Fatal(err)
	}
	got, err := s.RedeemBenefitCode("u", codes[0].Code)
	if err != nil || got.GrantedExpiresAt <= expiresAt || got.GrantedExpiresAt-got.VIP.ServerTime != 7200_000 {
		t.Fatalf("redeemed reward should outlive code expiry: %+v, %v", got, err)
	}
	if _, err := s.db.Exec("UPDATE benefit_codes SET expires_at = 1 WHERE id = ?", codes[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemBenefitCode("u", codes[1].Code); !errors.Is(err, ErrBenefitExpired) {
		t.Fatalf("expired code: %v", err)
	}
	if err := s.RevokeBenefitCode(codes[2].ID, audit); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemBenefitCode("u", codes[2].Code); !errors.Is(err, ErrBenefitRevoked) {
		t.Fatalf("revoked code: %v", err)
	}
}
