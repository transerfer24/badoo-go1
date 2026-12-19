package migrations

import (
	"badoo/components/users"

	"whales.team/go1/db"
)

/*
Место человека — только квадрат сетки 500 м (components/users/geo.go, по образцу «Людей рядом» Telegram1):

  - users.lat/lng уже сохранённых анкет переводятся в центр своего квадрата — точных точек в базе не остаётся;
  - geo_moves / geo_moves_since — сколько раз за сутки человек сменил квадрат (не больше users.GeoMovesMax).

API приложения не меняется: поля те же, расстояние просто грубее. Откат убирает счётчик; точные точки не вернуть —
их больше нигде нет, и так задумано.
*/

func init() {
	Register(db.Migration{
		Version: "m261220_120000_geo_cells",
		Up: func(m *db.Schema) error {
			for _, col := range []*db.Column{
				db.Int("geo_moves").NotNull().DefaultValue(0),
				db.DateTime("geo_moves_since").Nullable(),
			} {
				if err := m.AddColumn("{{users}}", col); err != nil {
					return err
				}
			}
			for _, r := range m.CreateCommand("SELECT id, lat, lng FROM {{users}} WHERE lat <> 0 OR lng <> 0").MustAll() {
				lat, lng := users.SnapCell(r.Float("lat"), r.Float("lng"))
				if err := m.Execute("UPDATE {{users}} SET lat = :lat, lng = :lng WHERE id = :id",
					db.P{":lat": lat, ":lng": lng, ":id": r.Int64("id")}); err != nil {
					return err
				}
			}
			return nil
		},
		Down: func(m *db.Schema) error {
			for _, col := range []string{"geo_moves_since", "geo_moves"} {
				if err := m.DropColumn("{{users}}", col); err != nil {
					return err
				}
			}
			return nil
		},
	})
}
