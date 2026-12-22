// Package config — конфигурация Amura (Badoo) на Go1. Аналог config/web.php в Yii2.
// Секреты и адреса — в .env (не коммитится), см. .env.example.
package config

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"badoo/commands"
	"badoo/components/auth"
	"badoo/components/hub"
	"badoo/components/icons"
	"badoo/components/push"
	"badoo/components/users"
	"badoo/controllers"
	"badoo/modules/control"

	"whales.team/go1"
	"whales.team/go1/config"
	"whales.team/go1/db"
	"whales.team/go1/mail"
	"whales.team/go1/metrics"
	"whales.team/go1/modules/admin"
	"whales.team/go1/modules/files"
	"whales.team/go1/rbac"
	"whales.team/go1/web"
)

// .env читается первым — до инициализации переменных ниже (init() сработал бы позже них).
var _ = config.LoadDotEnv(".env")

// COOKIE_KEY=новый,старый — ротация ключа без разлогина (старым только читаем).
var cookieKey, cookiePrev = web.Keys(config.Env("COOKIE_KEY"))

var App = go1.Config{
	Id:       "badoo",
	Name:     "eDating",
	Language: "ru",
	// MySQL хостинга (dreampro_wbadoo). Таблицы без префикса — схема та же, что была в SQLite-версии,
	// чтобы SQL из старого бэкенда переносился как есть: {{users}}, {{votes}}, {{matches}}…
	// Пул соединений: на shared-MySQL лимит соединений на пользователя небольшой, а web, worker и cron — три процесса
	// со своими пулами. ConnMaxLifetime меньше wait_timeout хостинга — иначе «invalid connection» на протухшем.
	Db: db.Config{
		DSN:             config.Env("DB_DSN"),
		TablePrefix:     "",
		MaxOpen:         config.EnvInt("DB_MAX_OPEN", 8),
		MaxIdle:         config.EnvInt("DB_MAX_IDLE", 4),
		ConnMaxLifetime: config.EnvDuration("DB_CONN_LIFETIME", 3*time.Minute),
	},
	Web: web.Config{
		Addr:       config.Env("ADDR", ":8080"),
		TrustProxy: config.Env("TRUST_PROXY") == "1", // хостинг проксирует в приложение, реальный IP в X-Real-IP
		// не писать в журнал успешные long-poll и SSE (по строке на каждого открытого клиента каждые 25–50 с),
		// статику, аватары и healthz — ошибки по ним пишутся как обычно
		AccessLogSkip: []string{"/api/events", "/api/v1/events", "/static/", "/theme/", "/plugins/", "/avatar/", "/healthz", "/readyz"},
	},
	// CORS только для API приложения (как corsV1): авторизация заголовком, cookie не участвуют — любой origin безопасен.
	// Нативному приложению CORS не нужен, это для веб-сборки Expo и отладки из браузера.
	Middlewares: []web.Middleware{apiCors},
	// Сессии в зашифрованной cookie — для веб-версии. CSRF включается автоматически.
	Session: web.SessionConfig{Key: cookieKey, PreviousKeys: cookiePrev},
	// Пользователи — своя таблица users (как в старом бэкенде): вход через Neuronet, у мобильного приложения —
	// Bearer-токен из таблицы sessions. Модуль user ядра не нужен: пароли живут в Neuronet.
	Auth: web.AuthConfig{
		Finder:          auth.Finder{},
		LoginUrl:        "/login",
		EnableAutoLogin: true,
		Checker:         rbac.New(nil), // роль admin — для /admin
	},
	Redis: config.Env("REDIS_URL"), // на shared пусто: кеш в памяти, очередь в БД
	Mail: mail.Config{
		Host: config.Env("SMTP_HOST"), Port: config.EnvInt("SMTP_PORT", 587),
		Username: config.Env("SMTP_USER"), Password: config.Env("SMTP_PASS"),
		From: config.Env("MAIL_FROM", "noreply@badoo.whales.team"),
	},
	Metrics:    metrics.Config{Enabled: true, Token: config.Env("METRICS_TOKEN")}, // /metrics (по токену), /healthz, /readyz
	AlertUsers: []int64{1},
	SentryDSN:  config.Env("SENTRY_DSN"),
	Modules: []go1.Module{
		admin.New(admin.Config{Title: "eDating", Role: "admin"}),
		// Фото анкет — общий бакет S3 проектов, папка S3_PREFIX (badoo/prod/); без S3_KEY — локально в web/uploads.
		files.New(files.Config{Storage: photoStorage(), Admin: true}),
		// Админка /control (как в StockGo1): дашборд, пользователи, переписка, жалобы, верификация, фото, встречи, права.
		control.New(),
	},
	Params: map[string]any{
		// Вход только через Neuronet (как wealthbook.app/signin): почта → пароль / код из письма → регистрация.
		"neuronet.url":     config.Env("NEURONET_URL", "https://neuronet.app/apisignin"),
		"neuronet.service": config.EnvInt("NEURONET_SERVICE", 0),
		"neuronet.secret":  config.Env("NEURONET_SECRET"),
		// Push через Expo (backend/push.go): антиспам раз в 20 с на человека и тип.
		"push.enabled":      config.Env("PUSH", "1") == "1",
		"push.url":          config.Env("EXPO_PUSH_URL", "https://exp.host/--/api/v2/push/send"),
		"push.access_token": config.Env("EXPO_ACCESS_TOKEN"),
		// Режимы: dev — верификация селфи сразу, Premium без оплаты; chat_verify — писать могут только подтверждённые.
		"photos.prefix":     config.Env("S3_PREFIX", "badoo/prod/"), // папка Amura в общем бакете
		"amura.dev":         config.Env("AMURA_DEV", "1") == "1",
		"amura.chat_verify": config.Env("AMURA_CHAT_VERIFY", "0") == "1",
		// Правила и политика (/terms, /privacy; на них ссылаются приложение и сторы): кто оператор и куда писать.
		"legal.owner": config.Env("LEGAL_OWNER", "eDating"),
		"legal.email": config.Env("SUPPORT_EMAIL"),
	},
	Controllers: []any{
		&controllers.SiteController{},
		&controllers.DownloadController{},
		&controllers.QuickauthController{}, // быстрый вход по ссылке с ключом (QUICKAUTH_KEY/QUICKAUTH_EMAILS в .env)
		&controllers.AuthController{},
		&controllers.EncountersController{},
		&controllers.MeController{},
		&controllers.PeopleController{},
		&controllers.SocialController{},
		// API v1 — мобильное приложение
		&controllers.ApiMetaController{}, &controllers.ApiAuthController{}, &controllers.ApiMeController{},
		&controllers.ApiPeopleController{}, &controllers.ApiSocialController{}, &controllers.ApiPremiumController{},
		&controllers.ApiMeetupsController{},
	},
	Commands: commands.All,
	// Маршруты как в старом main.go routes(); API v1 и остальные страницы — по мере переноса (PLAN.md).
	Rules: web.Rules{
		{"", "site/index"},
		{"GET login", "auth/login"},
		{"GET quickauth/login", "quickauth/login"},
		{"POST login/<step:[a-z-]+>", "auth/step"},
		{"POST logout", "auth/logout"},
		{"onboarding", "auth/onboarding"},
		{"encounters", "encounters/index"},
		{"GET avatar/<id:\\d+>.svg", "site/avatar"},
		{"GET terms", "site/terms"},
		{"GET privacy", "site/privacy"},
		// приложение для Android: APK и «что свежее» (controllers/download.go)
		{"GET download/edating.apk", "download/apk"},
		{"GET download/version.json", "download/version"},
		{"me", "me/index"},
		{"POST me/photos", "me/photo-upload"},
		{"POST me/photos/<id:\\d+>/delete", "me/photo-delete"},
		{"POST me/photos/<id:\\d+>/main", "me/photo-main"},
		{"settings", "me/settings"},
		{"POST settings/delete", "me/delete-account"},
		{"GET premium", "me/premium"},
		{"POST premium/activate", "me/premium-activate"},
		{"POST premium/cancel", "me/premium-cancel"},
		{"verify", "me/verify"},
		{"GET api/encounters", "encounters/cards"},
		{"POST api/vote", "encounters/vote"},
		{"POST api/undo", "encounters/undo"},
		{"GET nearby", "people/nearby"},
		{"GET u/<id:\\d+>", "people/profile"},
		{"POST u/<id:\\d+>/vote", "people/vote"},
		{"POST u/<id:\\d+>/block", "people/block"},
		{"POST u/<id:\\d+>/report", "people/report"},
		{"GET likes", "social/likes"},
		{"GET visitors", "social/visitors"},
		{"GET messages", "social/messages"},
		{"GET chat/<id:\\d+>", "social/chat"},
		{"GET api/chat/<id:\\d+>/messages", "social/chat-messages"},
		{"POST api/chat/<id:\\d+>/send", "social/chat-send"},
		{"POST api/chat/<id:\\d+>/read", "social/chat-read"},
		{"GET api/events", "social/events"},
		{"GET api/counts", "social/counts"},

		// ---------- API v1 мобильного приложения: пути и JSON как у старого бэкенда (api_v1.go) ----------
		{"GET api/v1/meta", "api-meta/index"},
		{"POST api/v1/auth/<action:(email|password|send-code|verify-code|register|logout|signup|login)>", "api-auth/<action>"},
		{"GET api/v1/me", "api-me/index"},
		{"PUT api/v1/me", "api-me/update"},
		{"DELETE api/v1/me", "api-me/delete"},
		{"PUT api/v1/me/settings", "api-me/settings"},
		{"PUT api/v1/me/languages", "api-me/languages"},
		{"POST api/v1/me/photos", "api-me/photo-upload"},
		{"DELETE api/v1/me/photos/<id:\\d+>", "api-me/photo-delete"},
		{"POST api/v1/me/photos/<id:\\d+>/main", "api-me/photo-main"},
		{"POST api/v1/me/verify", "api-me/verify"},
		{"POST api/v1/me/push", "api-me/push-register"},
		{"DELETE api/v1/me/push", "api-me/push-unregister"},
		{"GET api/v1/encounters", "api-people/encounters"},
		{"POST api/v1/votes", "api-people/votes"},
		{"POST api/v1/undo", "api-people/undo"},
		{"GET api/v1/nearby", "api-people/nearby"},
		{"GET api/v1/users/<id:\\d+>", "api-people/user"},
		{"POST api/v1/users/<id:\\d+>/block", "api-people/block"},
		{"POST api/v1/users/<id:\\d+>/report", "api-people/report"},
		{"GET api/v1/likes", "api-social/likes"},
		{"GET api/v1/visitors", "api-social/visitors"},
		{"GET api/v1/counts", "api-social/counts"},
		{"GET api/v1/chats", "api-social/chats"},
		{"GET api/v1/chats/<id:\\d+>", "api-social/chat"},
		{"GET api/v1/chats/<id:\\d+>/messages", "api-social/chat-messages"},
		{"POST api/v1/chats/<id:\\d+>/messages", "api-social/chat-send"},
		{"POST api/v1/chats/<id:\\d+>/read", "api-social/chat-read"},
		{"GET api/v1/events", "api-social/events"},
		{"GET api/v1/premium", "api-premium/index"},
		{"POST api/v1/premium", "api-premium/activate"},
		{"DELETE api/v1/premium", "api-premium/cancel"},
		{"GET api/v1/meetups", "api-meetups/index"},
		{"POST api/v1/meetups", "api-meetups/create"},
		{"GET api/v1/meetups/<id:\\d+>", "api-meetups/view"},
		{"PUT api/v1/meetups/<id:\\d+>", "api-meetups/update"},
		{"DELETE api/v1/meetups/<id:\\d+>", "api-meetups/delete"},
		{"POST api/v1/meetups/<id:\\d+>/join", "api-meetups/join"},
		{"DELETE api/v1/meetups/<id:\\d+>/join", "api-meetups/leave"},
		{"POST api/v1/meetups/<id:\\d+>/checkin", "api-meetups/checkin"},

		// ---------- Админка (модули admin и files ядра): неявный роутинг выключен в OnInit, поэтому пути — явно ----------
		{"GET admin", "admin/dashboard/index"},
		{"GET admin/<controller:[a-z-]+>", "admin/<controller>/index"},
		{"GET admin/<controller:[a-z-]+>/<action:(index|view|create|update)>", "admin/<controller>/<action>"},
		{"POST admin/<controller:[a-z-]+>/<action:(create|update|delete)>", "admin/<controller>/<action>"},
		{"GET files/file", "files/file/index"},
		{"GET files/file/<action:(index|view|create|update)>", "files/file/<action>"},
		{"POST files/file/<action:(create|update|delete)>", "files/file/<action>"},
	},
	OnInit: func(a *go1.Application) error {
		// Только явные правила выше: без этого любой экшен открыт по GET как /controller/action, и ссылка
		// вида /people/block?id=5 срабатывает с cookie (CSRF ядро проверяет лишь не-GET). make test → routes --check.
		a.Server.Router.EnableDefaultRouting = false

		// версия статики админки: {{asset "/theme/adm/css/main.css"}} → …?v=<запуск>: после выкладки — свежие файлы
		assetVersion := strconv.FormatInt(time.Now().Unix(), 36)
		a.Server.Views.AddFunc("asset", func(path string) string { return path + "?v=" + assetVersion })
		// Push: событие ушло человеку без открытой ленты (hub) → задача push.send в очереди → воркер шлёт в Expo.
		push.Register()
		hub.Offline = push.Notify

		// Лейауту нужна анкета текущего пользователя (аватар, Premium, onboarded) — функцией шаблона,
		// один раз на запрос: {{$me := me .Ctx}} (docs/style.md ядра, «Перенос с Yii», п. 2).
		a.Server.Views.AddFunc("me", users.Current)
		a.Server.Views.AddFunc("counts", users.Counts)
		a.Server.Views.AddFunc("intentLabels", func() map[string]string { return users.IntentLabels })
		// Веб-версия в дизайне dating2: {{icon "heart" 20}} — инлайн-SVG из components/icons.
		a.Server.Views.AddFunc("icon", icons.Icon)
		// Функции над строками выборок — Functions:: из WealthBook: {{age .birthdate}}, {{avatar .photo .id}}, {{dist .dist_km}}…
		for name, fn := range users.Funcs {
			a.Server.Views.AddFunc(name, fn)
		}
		return nil
	},
}

// photoStorage — S3, если заданы ключи; иначе локальная папка (разработка).
func photoStorage() files.Storage {
	if config.Env("S3_KEY") == "" {
		return files.Local{Dir: "web/uploads", BaseUrl: "/uploads"}
	}
	return files.S3{
		Endpoint: config.Env("S3_ENDPOINT", "https://s3.eu-central-1.amazonaws.com"),
		Region:   config.Env("S3_REGION", "eu-central-1"),
		Bucket:   config.Env("S3_BUCKET"),
		Key:      config.Env("S3_KEY"),
		Secret:   config.Env("S3_SECRET"),
		// папка внутри бакета — в имени файла при сохранении (Params["photos.prefix"]), у files.S3 префикса нет
	}
}

// apiCors — web.Cors ядра, но только на /api/v1/ и /uploads/ (остальной сайт работает по cookie, ему «*» не нужен).
func apiCors(next http.Handler) http.Handler {
	cors := web.Cors{Origins: []string{"*"}, Headers: []string{"Authorization", "Content-Type"}}.Middleware()(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/") || strings.HasPrefix(r.URL.Path, "/uploads/") {
			cors.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
