package storage

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestStandardChannelQuotaPreservesExistingChannels(t *testing.T) {
	s, _ := newTestStore(t)
	if err := s.CreateUser(User{ID: "owner", Username: "owner"}); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		id := fmt.Sprintf("legacy-%d", i)
		cv := Conversation{ID: id, Kind: "channel", Name: id, CreatedBy: "owner", Visibility: "private"}
		if i == 5 {
			if _, err := s.CreateChannel(cv, 0); !errors.Is(err, ErrChannelPermanentQuota) {
				t.Fatalf("exceeding standard private quota: %v", err)
			}
		}
		if err := s.CreateConversation(cv); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ChangeVIP("owner", "unused-membership", 0, true, AuditEntry{}); err != nil {
		t.Fatal(err)
	}
	changed, _, err := s.ReconcileChannelLifetimes()
	if err != nil || len(changed) != 0 {
		t.Fatalf("legacy standard channels should remain permanent: %v, %v", changed, err)
	}
}

func TestTemporaryChannelDailyQuotaUnderContention(t *testing.T) {
	store, _ := newTestStore(t)
	s := store.(*sqlStore)
	if err := s.CreateUser(User{ID: "owner", Username: "owner"}); err != nil {
		t.Fatal(err)
	}
	makeChannel := func(i int) Conversation {
		id := fmt.Sprintf("c%d", i)
		visibility := "public"
		if i%2 == 0 {
			visibility = "private"
		}
		return Conversation{ID: id, Kind: "channel", Name: id, Visibility: visibility, CreatedBy: "owner"}
	}
	const attempts = 20
	var wg sync.WaitGroup
	results := make(chan error, attempts)
	for i := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.CreateChannel(makeChannel(i), 1)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	var created int
	for err := range results {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, ErrChannelDailyQuota):
			t.Fatal(err)
		}
	}
	if created != channelTemporaryLimit {
		t.Fatalf("created %d temporary channels, want %d", created, channelTemporaryLimit)
	}
	channels, err := s.ConversationCatalog("owner")
	if err != nil || len(channels) != created {
		t.Fatalf("catalog has %d channels: %v", len(channels), err)
	}
	if err := s.DeleteConversation(channels[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateChannel(makeChannel(attempts), 7); !errors.Is(err, ErrChannelDailyQuota) {
		t.Fatalf("deleting a channel returned the daily credit: %v", err)
	}
	if _, err := s.db.Exec(`UPDATE channel_daily_usage SET day = day - 1`); err != nil {
		t.Fatal(err)
	}
	channel, err := s.CreateChannel(makeChannel(attempts), 7)
	if err != nil || channel.ExpiresAt-channel.TemporarySince != 7*channelDay {
		t.Fatalf("new UTC day: %+v, %v", channel, err)
	}
}

func TestChannelDowngradeBeforeRenewingExpiredVIP(t *testing.T) {
	store, _ := newTestStore(t)
	s := store.(*sqlStore)
	if err := s.CreateUser(User{ID: "owner", Username: "owner"}); err != nil {
		t.Fatal(err)
	}
	changeVIP := func(ref string) {
		t.Helper()
		if _, err := s.ChangeVIP("owner", ref, 3600, false, AuditEntry{}); err != nil {
			t.Fatal(err)
		}
	}
	changeVIP("initial")
	for _, group := range []struct {
		visibility    string
		standard, vip int
	}{
		{"public", 1, 3},
		{"private", 5, 10},
	} {
		for i := 0; i <= group.vip; i++ {
			id := fmt.Sprintf("%s-%d", group.visibility, i)
			_, err := s.CreateChannel(Conversation{ID: id, Kind: "channel", Name: id, Visibility: group.visibility, CreatedBy: "owner"}, 0)
			if i == group.vip {
				if !errors.Is(err, ErrChannelPermanentQuota) {
					t.Fatalf("exceeding VIP %s quota: %v", group.visibility, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.db.Exec(`UPDATE vip_entitlements SET expires_at = ?`, Now()-1); err != nil {
		t.Fatal(err)
	}
	changeVIP("renewal")
	changed, expired, err := s.ReconcileChannelLifetimes()
	if err != nil || len(changed) != 7 || len(expired) != 0 {
		t.Fatalf("reconciliation: %d changed, %d expired, %v", len(changed), len(expired), err)
	}
	for _, cv := range changed {
		if cv.ExpiresAt-cv.TemporarySince != 7*channelDay || !s.IsMember(cv.ID, "owner") {
			t.Fatalf("downgraded channel lost metadata or membership: %+v", cv)
		}
	}
	for _, id := range []string{"public-0", "private-4"} {
		cv, err := s.ConversationByID(id)
		if err != nil || cv.ExpiresAt != 0 {
			t.Fatalf("oldest %s should stay permanent: %+v, %v", id, cv, err)
		}
	}
	latest, err := s.ConversationByID("public-2")
	if err != nil || latest.ExpiresAt == 0 {
		t.Fatalf("newest public should be temporary: %+v, %v", latest, err)
	}
	permanent := 0
	restored, err := s.EditChannel(latest, &permanent)
	if err != nil || restored.ExpiresAt != 0 || restored.CreatedAt != latest.CreatedAt {
		t.Fatalf("restored %+v: %v", restored, err)
	}
	untouched, err := s.ConversationByID("public-1")
	if err != nil || untouched.ExpiresAt == 0 {
		t.Fatalf("restoring one channel also restored another: %+v, %v", untouched, err)
	}
}
