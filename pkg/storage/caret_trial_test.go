package storage

import (
	"testing"
	"time"
)

func TestCaretTrialConcurrentClaimsShareOneChoice(t *testing.T) {
	st, _ := newTestStore(t)
	if err := st.CreateUser(User{ID: "trial", Username: "trial"}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type result struct {
		status CaretTrialStatus
		err    error
	}
	effects := []string{"voice", "wave", "star", "ripple"}
	results := make(chan result, len(effects))
	for _, effect := range effects {
		go func() {
			<-start
			status, err := st.CaretTrial("trial", effect)
			results <- result{status: status, err: err}
		}()
	}
	close(start)
	first := <-results
	if first.err != nil || first.status.Revision != 1 || first.status.Effect == "" {
		t.Errorf("first result: %+v", first)
	}
	for range effects[1:] {
		got := <-results
		if got.err != nil || got.status.Effect != first.status.Effect ||
			got.status.Revision != first.status.Revision || got.status.ExpiresAt != first.status.ExpiresAt {
			t.Errorf("concurrent result %+v did not match %+v", got, first)
		}
	}
}

func TestCaretTrialKeepsFiveMinutesAcrossMidnightAndRestart(t *testing.T) {
	dir := storeDir(t)
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if st != nil {
			st.Close()
		}
	}()
	for _, user := range []User{{ID: "trial-owner", Username: "owner"}, {ID: "other", Username: "other"}} {
		if err := st.CreateUser(user); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 1, 23, 58, 0, 0, time.UTC)
	expires := now.Add(5 * time.Minute)
	check := func(id, effect string, at time.Time) (CaretTrialStatus, error) {
		return st.(*sqlStore).caretTrial(id, effect, func() time.Time { return at })
	}
	trial, err := check("trial-owner", "ripple", now)
	if err != nil || trial.Revision != 1 || trial.Available || trial.ExpiresAt != expires.UnixMilli() ||
		trial.ResetAt != now.Add(2*time.Minute).UnixMilli() {
		t.Fatalf("first trial: %+v err=%v", trial, err)
	}
	other, err := check("other", "", now)
	if err != nil || !other.Available || other.ExpiresAt != 0 {
		t.Fatalf("trial crossed accounts: %+v err=%v", other, err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := check("trial-owner", "wave", expires.Add(-time.Second))
	if err != nil || retry.Available || retry.Revision != trial.Revision ||
		retry.Effect != trial.Effect || retry.ExpiresAt != trial.ExpiresAt {
		t.Fatalf("cross-midnight retry changed the old trial: %+v err=%v", retry, err)
	}
	next, err := check("trial-owner", "wave", expires)
	if err != nil || next.Revision != trial.Revision+1 || next.Effect != "wave" ||
		next.ExpiresAt != expires.Add(5*time.Minute).UnixMilli() {
		t.Fatalf("new UTC day trial: %+v err=%v", next, err)
	}
	ended, err := check("trial-owner", "none", expires.Add(time.Second))
	if err != nil || ended.Revision != next.Revision+1 || ended.Available || ended.ExpiresAt != ended.ServerTime {
		t.Fatalf("early stop gave the claim back: %+v err=%v", ended, err)
	}
}
