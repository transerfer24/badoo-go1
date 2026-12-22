package migrations

import "whales.team/go1/db"

/*
Пуш «Кто был» после события (meetups.After, cron раз в 10 минут) - отметка, что по событию он уже ушёл,
чтобы не слать дважды. Отдельная таблица, а не столбец в meetups: выборки событий (m.*) не меняются.
API приложения не меняется.
*/

func init() {
	Register(db.Migration{
		Version: "m261222_120000_meetup_after",
		Up: func(m *db.Schema) error {
			if err := m.CreateTable("{{meetup_after}}", []*db.Column{
				db.BigInt("meetup_id").NotNull(),
				db.DateTime("sent_at").NotNull(),
			}); err != nil {
				return err
			}
			return m.CreateIndex("uq_meetup_after", "{{meetup_after}}", []string{"meetup_id"}, true)
		},
		Down: func(m *db.Schema) error { return m.DropTable("{{meetup_after}}") },
	})
}
