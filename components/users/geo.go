package users

import (
	"fmt"
	"math"
	"time"

	"whales.team/go1/db"
)

/*
Защита места человека в «Рядом», колоде и анкетах — по образцу «Людей рядом» Telegram1 (PRIVACY.md, 0207):

  - точка не хранится: при сохранении анкеты превращается в центр квадрата сетки CellM (SnapCell), в базе — только он;
  - расстояние другим — между центрами квадратов и округлённое (DistBucketKm): замеры из разных точек не дают
    места точнее квадрата (защита от трилатерации);
  - сменить квадрат можно не больше GeoMovesMax раз за GeoMovesWindow (TakeGeoMove): иначе «прыгают» по городу
    ради замеров.

CellM — пол, а не настройка: меньше не делать, от него прямо зависит, насколько точно можно найти человека.
*/

const (
	CellM          = 500
	GeoMovesMax    = 3
	GeoMovesWindow = 24 * time.Hour
)

const cellLat = CellM / 111320.0 // сторона квадрата в градусах широты

// cellOf — номер квадрата: строка по широте и столбец по долготе (ширина столбца — по широте середины строки).
func cellOf(lat, lng float64) (row, col int64, cellLng float64) {
	r := math.Floor(lat / cellLat)
	cellLng = cellLat / math.Max(0.2, math.Cos((r+0.5)*cellLat*math.Pi/180))
	return int64(r), int64(math.Floor(lng / cellLng)), cellLng
}

// SnapCell — центр квадрата, в который попала точка. Повторный вызов на центре даёт тот же центр.
func SnapCell(lat, lng float64) (float64, float64) {
	r, c, cellLng := cellOf(lat, lng)
	return round6((float64(r) + 0.5) * cellLat), round6((float64(c) + 0.5) * cellLng)
}

// SameCell — две точки в одном квадрате.
func SameCell(lat1, lng1, lat2, lng2 float64) bool {
	r1, c1, _ := cellOf(lat1, lng1)
	r2, c2, _ := cellOf(lat2, lng2)
	return r1 == r2 && c1 == c2
}

func round6(x float64) float64 { return math.Round(x*1e6) / 1e6 }

// DistBucketKm — расстояние до человека, которое можно показывать: 1 — «меньше 1 км», до 50 км — целыми,
// дальше — с шагом 5.
func DistBucketKm(km float64) float64 {
	switch {
	case km < 1:
		return 1
	case km < 50:
		return math.Round(km)
	default:
		return math.Round(km/5) * 5
	}
}

// DistLabelPeople — подпись расстояния до человека: «меньше 1 км», «4 км», «55 км».
func DistLabelPeople(km any) string {
	d := db.Row{"v": km}.Float("v")
	if d < 1 {
		return "меньше 1 км"
	}
	return fmt.Sprintf("%.0f км", DistBucketKm(d))
}

/*
TakeGeoMove — можно ли u перейти в квадрат (lat, lng). Возвращает поля счётчика для UPDATE вместе с анкетой (nil —
квадрат тот же, считать нечего) и ok=false, если смен за окно уже GeoMovesMax. Счётчик пишется в той же записи,
что и место: несохранённая анкета смену не съедает.
*/
func TakeGeoMove(u *User, lat, lng float64, now time.Time) (set map[string]any, ok bool) {
	if u == nil || (u.Lat == 0 && u.Lng == 0) || SameCell(u.Lat, u.Lng, lat, lng) {
		return nil, true // первое место (онбординг) или тот же квадрат
	}
	moves, since := u.GeoMoves, u.GeoMovesSince
	if since.IsZero() || now.Sub(since) >= GeoMovesWindow {
		moves, since = 0, now.UTC()
	}
	if moves >= GeoMovesMax {
		return nil, false
	}
	return map[string]any{"geo_moves": moves + 1, "geo_moves_since": since}, true
}
