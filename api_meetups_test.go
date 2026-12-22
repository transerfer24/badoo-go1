package main

// Встречи и push (этап 5): создание → список рядом → «Пойду» → участники → «Я здесь» → отмена; анкета с общими
// событиями; пуш уходит в Expo (подменный сервер) через очередь, когда у человека нет открытой ленты.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"badoo/components/meetups"
	"badoo/components/push"

	"whales.team/go1/app"
	"whales.team/go1/db"
	"whales.team/go1/queue"
)

func TestMeetupsAndPush(t *testing.T) {
	fake := &fakeNeuronet{secret: "s3cr3t", accounts: map[string]string{}, uids: map[string]int{}, sent: map[string]int{}}
	nsrv := httptest.NewServer(fake)
	defer nsrv.Close()

	// подменный Expo: запоминает пачки, второй токен объявляет «устройство не зарегистрировано»
	var mu sync.Mutex
	var got [][]push.Msg
	expo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var batch []push.Msg
		_ = json.NewDecoder(r.Body).Decode(&batch)
		mu.Lock()
		got = append(got, batch)
		mu.Unlock()
		data := []map[string]any{}
		for _, m := range batch {
			if strings.Contains(m.To, "dead") {
				data = append(data, map[string]any{"status": "error", "details": map[string]string{"error": "DeviceNotRegistered"}})
			} else {
				data = append(data, map[string]any{"status": "ok"})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer expo.Close()

	h := newTestApp(t, nsrv.URL)
	app.Params["push.enabled"], app.Params["push.url"] = true, expo.URL

	anna := register(t, h, "anna@n.io", "Анна")
	onboard(t, anna, "Анна", "f", "m")
	boris := register(t, h, "boris@n.io", "Борис")
	bme := onboard(t, boris, "Борис", "m", "f")
	var okr map[string]bool
	boris.do("POST", "/api/v1/me/push", map[string]string{"token": "ExponentPushToken[live]", "platform": "ios"}, &okr)
	boris.do("POST", "/api/v1/me/push", map[string]string{"token": "ExponentPushToken[dead]", "platform": "android"}, &okr)

	// ---- встречи ----
	var e map[string]string
	if code := anna.do("POST", "/api/v1/meetups", map[string]any{"title": "Йо", "kind": "walk", "place": "Парк", "startsAt": time.Now().Add(2 * time.Hour).Format(time.RFC3339)}, &e); code != 400 || e["error"] != "title" {
		t.Fatalf("валидация события: %d %v", code, e)
	}
	var created struct {
		Meetup struct {
			Id    int64                  `json:"id"`
			Going int                    `json:"going"`
			IGo   bool                   `json:"iGo"`
			Host  *struct{ Name string } `json:"host"`
			Faces []any                  `json:"faces"`
			Dist  string                 `json:"dist"`
		} `json:"meetup"`
	}
	in := map[string]any{"title": "Прогулка по Ретиро", "about": "Неспешно", "kind": "walk", "place": "Вход у Пуэрта-де-Алькала",
		"startsAt": time.Now().Add(30 * time.Minute).Format(time.RFC3339), "hours": 2, "capacity": 2}
	if code := anna.do("POST", "/api/v1/meetups", in, &created); code != 200 || created.Meetup.Id == 0 || !created.Meetup.IGo || created.Meetup.Going != 1 || created.Meetup.Host == nil || created.Meetup.Host.Name != "Анна" {
		t.Fatalf("создание: %d %+v", code, created)
	}
	mid := itoa(created.Meetup.Id)

	var list struct {
		Meetups []map[string]any `json:"meetups"`
		Kinds   []any            `json:"kinds"`
	}
	if code := boris.do("GET", "/api/v1/meetups?days=7", nil, &list); code != 200 || len(list.Meetups) != 1 || list.Meetups[0]["iGo"] != false || len(list.Kinds) != 8 {
		t.Fatalf("список рядом: %d %+v", code, list)
	}
	var view struct {
		Meetup map[string]any   `json:"meetup"`
		People []map[string]any `json:"people"`
	}
	boris.do("GET", "/api/v1/meetups/"+mid, nil, &view)
	if len(view.People) != 0 { // пока не идёт — участников не видит
		t.Fatalf("участники чужому: %+v", view)
	}
	if code := boris.do("POST", "/api/v1/meetups/"+mid+"/join", nil, &created); code != 200 || !created.Meetup.IGo || created.Meetup.Going != 2 || len(created.Meetup.Faces) != 2 {
		t.Fatalf("пойду: %d %+v", code, created)
	}
	// «вам подходят»: Анна (ж, ищет м) подходит Борису (м, ищет ж) и наоборот; себя не считаем
	var fitv struct {
		Meetup struct {
			Fit int `json:"fit"`
		} `json:"meetup"`
	}
	boris.do("GET", "/api/v1/meetups/"+mid, nil, &fitv)
	if fitv.Meetup.Fit != 1 {
		t.Fatalf("Борису подходят: %+v", fitv)
	}
	anna.do("GET", "/api/v1/meetups/"+mid, nil, &fitv)
	if fitv.Meetup.Fit != 1 {
		t.Fatalf("Анне подходят: %+v", fitv)
	}
	// мест 2 — третий не влезает
	carl := register(t, h, "carl@n.io", "Карл")
	onboard(t, carl, "Карл", "m", "f")
	if code := carl.do("POST", "/api/v1/meetups/"+mid+"/join", nil, &e); code != 400 || e["error"] != "full" {
		t.Fatalf("переполнение: %d %v", code, e)
	}
	boris.do("GET", "/api/v1/meetups/"+mid, nil, &view)
	if len(view.People) != 1 || view.People[0]["name"] != "Анна" || view.People[0]["myVote"].(float64) != -1 {
		t.Fatalf("участники: %+v", view)
	}
	// «Я здесь»: за час до начала можно (начало через 30 минут)
	if code := boris.do("POST", "/api/v1/meetups/"+mid+"/checkin", nil, &created); code != 200 {
		t.Fatalf("checkin: %d %+v", code, created)
	}
	if code := carl.do("POST", "/api/v1/meetups/"+mid+"/checkin", nil, &e); code != 400 || e["error"] != "not_going" {
		t.Fatalf("checkin без «пойду»: %d %v", code, e)
	}
	anna.do("GET", "/api/v1/meetups/"+mid, nil, &view)
	if len(view.People) != 1 || view.People[0]["checkedIn"] != true {
		t.Fatalf("отметка не видна: %+v", view)
	}
	// ---- изменение: только организатор; новое время или место - пуш тем, кто идёт; описание - без пуша ----
	upd := map[string]any{"title": "Прогулка по Ретиро", "about": "Неспешно", "kind": "walk", "place": "Хрустальный дворец",
		"startsAt": in["startsAt"], "hours": 2, "capacity": 2}
	if code := boris.do("PUT", "/api/v1/meetups/"+mid, upd, &e); code != 403 || e["error"] != "forbidden" {
		t.Fatalf("изменение не организатором: %d %v", code, e)
	}
	var updated struct {
		Meetup map[string]any `json:"meetup"`
	}
	// точка в Барселоне - дальше 150 км от Анны в Мадриде
	far := map[string]any{}
	for k, v := range upd {
		far[k] = v
	}
	far["lat"], far["lng"] = 41.3874, 2.1686
	if code := anna.do("PUT", "/api/v1/meetups/"+mid, far, &e); code != 400 || e["error"] != "place" {
		t.Fatalf("далёкая точка: %d %v", code, e)
	}
	upd["lat"], upd["lng"] = 40.4153, -3.6845 // Хрустальный дворец в Ретиро
	if code := anna.do("PUT", "/api/v1/meetups/"+mid, upd, &updated); code != 200 || updated.Meetup["place"] != "Хрустальный дворец" || updated.Meetup["going"].(float64) != 2 || updated.Meetup["lat"].(float64) != 40.4153 {
		t.Fatalf("изменение: %d %+v", code, updated)
	}
	for i := 0; i < 50; i++ {
		if n, _ := app.Queue.Size(""); n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := app.Queue.RunOnce(context.Background(), "", 10); n != 1 {
		t.Fatalf("пуш об изменении: задач %d", n)
	}
	mu.Lock()
	if len(got) != 1 || got[0][0].Title != "Событие изменилось" || got[0][0].Data["url"] != "/meetup/"+mid || !strings.Contains(got[0][0].Body, "место") {
		mu.Unlock()
		t.Fatalf("пуш об изменении: %+v", got)
	}
	got = nil
	mu.Unlock()
	upd["about"] = "Берите воду"
	anna.do("PUT", "/api/v1/meetups/"+mid, upd, &updated)
	time.Sleep(150 * time.Millisecond)
	if n, _ := app.Queue.Size(""); n != 0 || updated.Meetup["about"] != "Берите воду" {
		t.Fatalf("описание: пуш не нужен, задач %d, %+v", n, updated.Meetup)
	}

	// в анкете Бориса у Анны — общее событие
	var prof map[string]any
	anna.do("GET", "/api/v1/users/"+itoa(bme.Id), nil, &prof)
	if ms := prof["meetups"].([]any); len(ms) != 1 || ms[0].(map[string]any)["both"] != true {
		t.Fatalf("события в анкете: %v", prof["meetups"])
	}
	if code := anna.do("DELETE", "/api/v1/meetups/"+mid+"/join", nil, &e); code != 400 || e["error"] != "host" {
		t.Fatalf("организатор не может уйти: %d %v", code, e)
	}
	if code := boris.do("DELETE", "/api/v1/meetups/"+mid, nil, &e); code != 403 {
		t.Fatalf("удаление не организатором: %d", code)
	}
	if code := anna.do("DELETE", "/api/v1/meetups/"+mid, nil, &okr); code != 200 || !okr["ok"] {
		t.Fatalf("отмена: %d %v", code, okr)
	}
	if code := boris.do("GET", "/api/v1/meetups/"+mid, nil, &e); code != 404 {
		t.Fatalf("после отмены: %d", code)
	}

	// ---- push: у Бориса нет открытой ленты → лайк Анны уходит пушем через очередь ----
	var vote map[string]any
	anna.do("POST", "/api/v1/votes", map[string]any{"target": bme.Id, "liked": true}, &vote)
	for i := 0; i < 50; i++ { // hub зовёт Offline в горутине — ждём, пока задача ляжет в очередь
		if n, _ := app.Queue.Size(""); n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := app.Queue.RunOnce(context.Background(), "", 10); n != 1 {
		t.Fatalf("задач в очереди выполнено: %d", n)
	}
	mu.Lock()
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Body != "Кому-то понравилась ваша анкета" || got[0][0].Data["url"] != "/likes" {
		mu.Unlock()
		t.Fatalf("пуш: %+v", got)
	}
	got = nil
	mu.Unlock()
	// dead удалён ещё на пуше об изменении события - этот ушёл только на live
	if n := app.Db.CreateCommand("SELECT COUNT(*) FROM {{push_tokens}}").MustInt(); n != 1 {
		t.Fatalf("мёртвый токен не удалён: %d", n)
	}

	// ---- «Кто был»: событие закончилось → в «Вы были недавно» и пуш участникам, один раз ----
	in2 := map[string]any{"title": "Квиз", "kind": "games", "place": "Бар", "startsAt": time.Now().Add(time.Hour).Format(time.RFC3339), "hours": 2}
	anna.do("POST", "/api/v1/meetups", in2, &created)
	pid := created.Meetup.Id
	boris.do("POST", "/api/v1/meetups/"+itoa(pid)+"/join", nil, &created)
	now := time.Now().UTC()
	app.Db.CreateCommand("UPDATE {{meetups}} SET starts_at = :s, ends_at = :e WHERE id = :id",
		db.P{":s": now.Add(-3 * time.Hour), ":e": now.Add(-time.Hour), ":id": pid}).MustExecute()
	var plist struct {
		Meetups []struct{ Id int64 } `json:"meetups"`
		Past    []struct {
			Id     int64 `json:"id"`
			ToLike int   `json:"toLike"`
		} `json:"past"`
	}
	boris.do("GET", "/api/v1/meetups?days=30", nil, &plist)
	if len(plist.Past) != 1 || plist.Past[0].Id != pid || plist.Past[0].ToLike != 1 { // Борис Анне ещё не отвечал
		t.Fatalf("Вы были недавно (Борис): %+v", plist)
	}
	anna.do("GET", "/api/v1/meetups?days=30", nil, &plist)
	if len(plist.Past) != 1 || plist.Past[0].ToLike != 0 { // Анна уже поставила Борису симпатию выше
		t.Fatalf("Вы были недавно (Анна): %+v", plist)
	}
	for _, m := range plist.Meetups {
		if m.Id == pid {
			t.Fatalf("прошедшее событие в афише")
		}
	}
	if n := meetups.After(now); n != 1 {
		t.Fatalf("пуш «Кто был»: событий %d", n)
	}
	if n := meetups.After(now); n != 0 {
		t.Fatalf("пуш «Кто был» второй раз: %d", n)
	}
	// пуш уходит обоим (Offline в горутине) - крутим очередь, пока Борису не придёт
	for i := 0; i < 50; i++ {
		app.Queue.RunOnce(context.Background(), "", 10)
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0][0].Title != "Кто был на событии" || got[0][0].Data["url"] != "/meetup/"+itoa(pid) || !strings.Contains(got[0][0].Body, "Квиз") {
		t.Fatalf("пуш «Кто был»: %+v", got)
	}
	_ = queue.P{}
}
