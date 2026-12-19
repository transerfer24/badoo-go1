package main

import (
	"fmt"
	"math"
	"net/http/httptest"
	"testing"

	"badoo/components/users"

	"whales.team/go1/app"
)

// Сетка 500 м: центр квадрата устойчив, соседние точки в одном квадрате, расстояние — только шагами.
func TestGeoCells(t *testing.T) {
	lat, lng := users.SnapCell(40.4168, -3.7038)
	if la, ln := users.SnapCell(lat, lng); la != lat || ln != lng {
		t.Fatalf("центр квадрата сдвинулся: %v,%v → %v,%v", lat, lng, la, ln)
	}
	if !users.SameCell(40.4168, -3.7038, lat, lng) {
		t.Fatal("точка и центр её квадрата — в разных квадратах")
	}
	if d := users.HaversineKm(40.4168, -3.7038, lat, lng); d > 0.36 { // половина диагонали квадрата 500 м
		t.Fatalf("центр квадрата дальше половины диагонали: %.3f км", d)
	}
	if users.SameCell(40.4168, -3.7038, 40.4268, -3.7038) { // 1,1 км к северу
		t.Fatal("точки в километре друг от друга попали в один квадрат")
	}
	for km, want := range map[float64]float64{0.2: 1, 0.99: 1, 3.4: 3, 3.6: 4, 49.4: 49, 52: 50, 53: 55} {
		if got := users.DistBucketKm(km); got != want {
			t.Errorf("DistBucketKm(%v) = %v, ждали %v", km, got, want)
		}
	}
	if s := users.DistLabelPeople(3.4); s != "3 км" {
		t.Errorf("подпись 3.4 км: %q", s)
	}
}

// Точка в базу ложится квадратом, смена квадрата ограничена, расстояние в API — целые километры,
// невидимка по прямой ссылке открывается только тому, кого она лайкнула.
func TestGeoPrivacy(t *testing.T) {
	nsrv := httptest.NewServer(&fakeNeuronet{secret: "s3cr3t", accounts: map[string]string{}, uids: map[string]int{}, sent: map[string]int{}})
	defer nsrv.Close()
	h := newTestApp(t, nsrv.URL)
	anna := register(t, h, "geo-anna@example.com", "Анна")
	annaMe := onboard(t, anna, "Анна", "f", "m")
	bob := register(t, h, "geo-bob@example.com", "Боб")
	bobMe := onboard(t, bob, "Боб", "m", "f")

	where := func(id int64) (float64, float64) {
		r := app.Db.CreateCommand("SELECT lat, lng FROM {{users}} WHERE id = :id").BindValue(":id", id).MustRow()
		return r.Float("lat"), r.Float("lng")
	}
	lat, lng := where(annaMe.Id)
	if sl, sn := users.SnapCell(40.4168, -3.7038); lat != sl || lng != sn {
		t.Fatalf("в базе не центр квадрата: %v,%v (ждали %v,%v)", lat, lng, sl, sn)
	}

	move := func(c *client, city string, lat, lng float64) (int, map[string]any) {
		var out map[string]any
		in := map[string]any{"name": "Анна", "birthdate": "1992-03-04", "gender": "f", "seeking": "m", "city": city,
			"lat": lat, "lng": lng, "bio": "Привет", "intent": "serious"}
		return c.do("PUT", "/api/v1/me", in, &out), out
	}
	// три смены квадрата в пределах Мадрида проходят
	for i := 1; i <= users.GeoMovesMax; i++ {
		if code, out := move(anna, "Мадрид", 40.4168+float64(i)*0.02, -3.7038); code != 200 {
			t.Fatalf("смена %d: %d %v", i, code, out)
		}
	}
	lat3, lng3 := where(annaMe.Id)
	// четвёртая в том же городе — молча остаётся прежний квадрат (телефон ходит по городу)
	if code, out := move(anna, "Мадрид", 40.3, -3.6); code != 200 {
		t.Fatalf("четвёртая смена в городе: %d %v", code, out)
	}
	if la, ln := where(annaMe.Id); la != lat3 || ln != lng3 {
		t.Fatalf("сверх лимита квадрат сменился: %v,%v → %v,%v", lat3, lng3, la, ln)
	}
	// смена города сверх лимита — понятный отказ
	if code, out := move(anna, "Барселона", 41.3874, 2.1686); code != 400 || out["error"] != "validation" {
		t.Fatalf("смена города сверх лимита: %d %v", code, out)
	}
	// тот же квадрат — не смена: сохранять анкету можно сколько угодно
	if code, out := move(anna, "Мадрид", lat3, lng3); code != 200 {
		t.Fatalf("тот же квадрат: %d %v", code, out)
	}
	// окно прошло — снова можно
	app.Db.CreateCommand("UPDATE {{users}} SET geo_moves_since = :t WHERE id = :id").
		BindValue(":t", "2000-01-01 00:00:00").BindValue(":id", annaMe.Id).MustExecute()
	if code, out := move(anna, "Барселона", 41.3874, 2.1686); code != 200 {
		t.Fatalf("после суток: %d %v", code, out)
	}
	move(anna, "Мадрид", 40.4268, -3.7038) // обратно к Бобу

	// расстояние в API — целыми шагами
	var u struct {
		User struct {
			DistKm float64 `json:"distKm"`
			Dist   string  `json:"dist"`
		} `json:"user"`
	}
	if code := bob.do("GET", fmt.Sprintf("/api/v1/users/%d", annaMe.Id), nil, &u); code != 200 {
		t.Fatalf("анкета Анны: %d", code)
	}
	if u.User.DistKm != math.Trunc(u.User.DistKm) || u.User.Dist == "" {
		t.Fatalf("расстояние не округлено: %+v", u.User)
	}

	// невидимка: по ссылке не открывается, пока она не лайкнула смотрящего
	app.Db.CreateCommand("UPDATE {{users}} SET invisible = 1 WHERE id = :id").BindValue(":id", annaMe.Id).MustExecute()
	if code := bob.do("GET", fmt.Sprintf("/api/v1/users/%d", annaMe.Id), nil, nil); code != 404 {
		t.Fatalf("невидимка открылась по ссылке: %d", code)
	}
	anna.do("POST", "/api/v1/votes", map[string]any{"target": bobMe.Id, "liked": true}, nil)
	if code := bob.do("GET", fmt.Sprintf("/api/v1/users/%d", annaMe.Id), nil, nil); code != 200 {
		t.Fatalf("невидимка не видна тому, кого лайкнула: %d", code)
	}
}
