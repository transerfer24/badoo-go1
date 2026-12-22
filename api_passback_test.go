package main

// Пропущенная анкета возвращается в колоду «Встреч» через discovery.PassBack, лайкнутая - никогда.

import (
	"net/http/httptest"
	"testing"
	"time"

	"badoo/components/discovery"

	"whales.team/go1/app"
	"whales.team/go1/db"
)

func TestPassComesBack(t *testing.T) {
	fake := &fakeNeuronet{secret: "s3cr3t", accounts: map[string]string{}, uids: map[string]int{}, sent: map[string]int{}}
	nsrv := httptest.NewServer(fake)
	defer nsrv.Close()
	h := newTestApp(t, nsrv.URL)

	anna := register(t, h, "anna@n.io", "Анна")
	onboard(t, anna, "Анна", "f", "m")
	boris := register(t, h, "boris@n.io", "Борис")
	bme := onboard(t, boris, "Борис", "m", "f")
	vadim := register(t, h, "vadim@n.io", "Вадим")
	vme := onboard(t, vadim, "Вадим", "m", "f")

	deck := func() map[int64]bool {
		var enc struct {
			Cards []meResp `json:"cards"`
		}
		if code := anna.do("GET", "/api/v1/encounters", nil, &enc); code != 200 {
			t.Fatalf("колода: %d", code)
		}
		ids := map[int64]bool{}
		for _, c := range enc.Cards {
			ids[c.Id] = true
		}
		return ids
	}
	if d := deck(); !d[bme.Id] || !d[vme.Id] {
		t.Fatalf("сначала в колоде оба: %v", d)
	}
	anna.do("POST", "/api/v1/votes", map[string]any{"target": bme.Id, "liked": false}, nil)
	// лайк - прямо в базу: через API он рассылает событие «like» в общий hub, а номера анкет в соседних тестах те же
	app.Db.CreateCommand("INSERT INTO {{votes}} (voter_id, target_id, liked, created_at) VALUES (:a, :b, 1, :t)",
		db.P{":a": anna.me(t).Id, ":b": vme.Id, ":t": time.Now().UTC()}).MustExecute()
	if d := deck(); len(d) != 0 {
		t.Fatalf("сразу после голосов колода пустая: %v", d)
	}

	// голоса «состарились» на день больше PassBack: пропуск вернулся, лайк - нет
	old := time.Now().Add(-discovery.PassBack - 24*time.Hour).UTC()
	app.Db.CreateCommand("UPDATE {{votes}} SET created_at = :t", db.P{":t": old}).MustExecute()
	if d := deck(); !d[bme.Id] || d[vme.Id] || len(d) != 1 {
		t.Fatalf("через PassBack вернулся только пропущенный Борис: %v", d)
	}
	// снова «нет» - снова спрятан на PassBack
	anna.do("POST", "/api/v1/votes", map[string]any{"target": bme.Id, "liked": false}, nil)
	if d := deck(); len(d) != 0 {
		t.Fatalf("повторный пропуск снова прячет: %v", d)
	}
}
