package web

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"psp_admin/internal/api"
)

// registerDashboard — маршруты секции «Дашборд».
func (s *Server) registerDashboard(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.dashboard)
}

const (
	// defaultSnapshotInterval — интервал снапшотера, если /admin/info недоступен.
	defaultSnapshotInterval = 15 * time.Minute
	// activeWindow — окно «недавней активности» пользователя.
	activeWindow = 24 * time.Hour
	// recentLimit — сколько последних пользователей показывать в обзоре.
	recentLimit = 5
	// topRoutesLimit — сколько маршрутов показывать в топе.
	topRoutesLimit = 8
)

// dashboardData — всё, что нужно странице «Дашборд».
// Вычисления (сортировки, проценты, свежесть, статусы, CSS-классы тонов)
// сделаны в Go; шаблон только отображает готовые значения.
type dashboardData struct {
	PageBase
	Now time.Time

	// GET /api/v1/admin/stats
	StatsOK  bool
	Stats    api.Stats
	StatsErr string

	// GET /api/v1/admin/users
	UsersOK    bool
	UsersCount int64
	UsersErr   string
	Active24h  int // пользователей с активностью за сутки
	RatedUsers int // пользователей, у которых есть оценки
	Recent     []dashUser
	RecentNote string
	RecentSub  string

	// GET /api/v1/admin/info — может быть недоступен, если бэкенд ещё
	// не обновлён; страница при этом деградирует, а не падает.
	InfoOK           bool
	Info             *api.AdminInfo
	InfoNote         string
	InfoNoticeClass  string
	InfoRows         []dashFact
	SnapshotSchedule string

	// GET /metrics
	M          *api.Metrics
	MetricsErr string

	// KPI-карточки, индикаторы здоровья и предупреждения
	Cards  []dashCard
	Fresh  freshness
	Health []dashBadge
	Alerts []dashAlert
	// AllClear — нет замечаний и все ключевые источники данных доступны.
	AllClear bool

	// Внешние источники
	Sources   []dashSource
	SourceOK  int64
	SourceErr int64

	// Кэши
	Caches          []dashCache
	CacheHitRate    float64
	CacheLookups    int64
	CacheBadge      string
	CacheBadgeClass string

	// Утренние дайджесты
	Digest       []dashDigest
	DigestTotal  int64
	DigestErrors int64

	// HTTP-маршруты
	TopRoutes   []api.RouteStat
	RoutesTotal int64
	RoutesNote  string

	// Go runtime и процесс из /metrics (go_*, process_*) — если есть в экспозиции
	Runtime *runtimeStats
}

// dashCard — готовая KPI-карточка.
type dashCard struct {
	Label      string
	Value      string
	Meta       string
	Tone       string // CSS-суффикс: "" | "ok" | "accent" | "bad"
	Badge      string
	BadgeClass string
}

// dashBadge — индикатор состояния в сводной строке.
type dashBadge struct {
	Text  string
	Class string
	Title string
}

// dashAlert — предупреждение «требует внимания».
type dashAlert struct {
	Tone     string // "warn" | "bad"
	Text     string
	LinkText string
	Link     string
}

// dashFact — строка «параметр окружения → значение».
type dashFact struct {
	Label      string
	Value      string
	BadgeClass string // если задан, значение выводится бейджем
}

// dashUser — строка последней активности пользователя.
type dashUser struct {
	ID               int64
	Name             string
	RatingsCount     int64
	LastObsAgo       string
	LastObsAbs       string
	LastRatingAgo    string
	LastRatingAbs    string
	StatusLabel      string
	StatusBadgeClass string
	Active           bool
}

// dashSource — состояние одного внешнего источника.
type dashSource struct {
	Name       string
	OK         int64
	Errors     int64
	Status     string
	BadgeClass string
}

// dashCache — строка кэша с готовым процентом попаданий.
type dashCache struct {
	Name    string
	Hit     int64
	Miss    int64
	HitRate float64
	Lookups int64
}

// dashDigest — результат доставки дайджеста.
type dashDigest struct {
	Result     string // человекочитаемая подпись
	Count      int64
	BadgeClass string
}

// freshness — свежесть последних данных относительно интервала снапшотера.
type freshness struct {
	Ago        string // «5 мин назад»
	Abs        string // «17.12.26 17:34»
	Label      string // «свежие» | «устаревают» | «устарели» | «нет данных»
	Tone       string // "ok" | "warn" | "bad" | "muted"
	BadgeClass string
}

// runtimeStats — состояние процесса бэкенда из стандартных go_*/process_*
// метрик Prometheus (в api.Metrics их нет, парсим локально).
type runtimeStats struct {
	GoVersion  string
	Goroutines int64
	HeapMB     float64 // go_memstats_alloc_bytes
	SysMB      float64 // go_memstats_sys_bytes
	RSSMB      float64 // process_resident_memory_bytes
	CPUSec     float64 // process_cpu_seconds_total
	GC         int64   // go_gc_duration_seconds_count
	Uptime     string  // от process_start_time_seconds до now
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	// Четыре независимых запроса к бэкенду — параллельно, чтобы страница
	// не складывала их таймауты последовательно.
	var (
		wg      sync.WaitGroup
		st      api.Stats
		stErr   error
		ul      api.UserList
		ulErr   error
		info    *api.AdminInfo
		infoErr error
		mtxt    string
		mErr    error
	)
	wg.Add(4)
	go func() { defer wg.Done(); st, stErr = s.cli.Stats(ctx) }()
	go func() { defer wg.Done(); ul, ulErr = s.cli.Users(ctx) }()
	go func() { defer wg.Done(); info, infoErr = s.cli.Info(ctx) }()
	go func() { defer wg.Done(); mtxt, mErr = s.cli.MetricsText(ctx) }()
	wg.Wait()

	now := time.Now()
	data := dashboardData{
		PageBase: baseOf(r),
		Now:      now,
	}
	data.Title = "Дашборд"

	// --- Stats ---
	if stErr == nil {
		data.Stats, data.StatsOK = st, true
	} else {
		data.StatsErr = stErr.Error()
		data.FlashErr = "Бэкенд недоступен: " + stErr.Error()
	}

	// --- Пользователи и активности ---
	var items []api.UserStat
	if ulErr == nil {
		items = ul.Items
		data.UsersOK = true
		data.UsersCount = ul.Count
		if data.UsersCount == 0 && len(items) > 0 {
			data.UsersCount = int64(len(items))
		}
		data.Recent, data.Active24h, data.RatedUsers = buildRecentUsers(now, items, recentLimit)
		data.RecentSub = recentSubtitle(len(data.Recent))
		if len(items) > recentLimit {
			data.RecentNote = fmt.Sprintf("Показаны %d из %d", len(data.Recent), len(items))
		}
	} else {
		if !sameErr(ulErr, stErr) {
			data.UsersErr = ulErr.Error()
		}
		data.RecentNote = "Список пользователей недоступен"
		data.RecentSub = recentSubtitle(0)
	}

	// --- Info (окружение/фичи/лимиты); при ошибке — деградируем ---
	interval := defaultSnapshotInterval
	if infoErr == nil && info != nil {
		data.Info, data.InfoOK = info, true
		data.InfoRows, data.SnapshotSchedule = buildInfoRows(info)
		if pd, err := time.ParseDuration(info.SnapshotInterval); err == nil && pd > 0 {
			interval = pd
		}
	} else {
		data.InfoNote, data.InfoNoticeClass = infoUnavailable(infoErr, stErr)
	}

	// --- Последний снапшот: Stats.LastObsAt, при недоступности stats — max по users ---
	lastObs := latestObservation(st, data.StatsOK, items, data.UsersOK)
	data.Fresh = freshnessOf(now, lastObs, interval)

	// --- Metrics ---
	if mErr == nil {
		data.M = api.ParseMetrics(mtxt)
		buildMetricsParts(&data)
		data.Runtime = parseRuntimeMetrics(mtxt, now)
	} else if !sameErr(mErr, stErr) {
		data.MetricsErr = mErr.Error()
	}

	// --- Производные сводки ---
	data.Health = buildHealth(&data)
	data.Cards = buildCards(&data)
	data.Alerts = buildAlerts(&data)
	data.AllClear = len(data.Alerts) == 0 && data.StatsOK && data.InfoOK && data.Info.DBOK &&
		data.M != nil && data.Fresh.Tone == "ok"

	s.render(w, "dashboard", data)
}

// ---------- Сборка данных ----------

// recentSubtitle — подпись панели «Активность пользователей» с верной
// формой слова «пользователь» для числа показанных строк.
func recentSubtitle(n int) string {
	switch {
	case n == 1:
		return "Последний пользователь по свежести наблюдений и оценок."
	case n > 1:
		return fmt.Sprintf("Последние %d %s по свежести наблюдений и оценок.", n, pluralUsers(n))
	default:
		return "Кто из пользователей недавно получал прогноз и ставил оценки."
	}
}

// pluralUsers — форма слова «пользователь» для числа n.
func pluralUsers(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return "пользователь"
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return "пользователя"
	default:
		return "пользователей"
	}
}

// buildRecentUsers сортирует пользователей по последней активности (снапшот,
// оценка, а для «спящих» — дата создания), берёт последних limit и считает
// агрегаты за сутки.
func buildRecentUsers(now time.Time, items []api.UserStat, limit int) ([]dashUser, int, int) {
	type row struct {
		key time.Time
		du  dashUser
		id  int64
	}
	rows := make([]row, 0, len(items))
	active, rated := 0, 0
	for _, u := range items {
		var lastActivity time.Time
		if u.LastObsAt != nil && !u.LastObsAt.IsZero() {
			lastActivity = *u.LastObsAt
		}
		if u.LastRatingAt != nil && !u.LastRatingAt.IsZero() && u.LastRatingAt.After(lastActivity) {
			lastActivity = *u.LastRatingAt
		}
		isActive := !lastActivity.IsZero() && now.Sub(lastActivity) <= activeWindow
		if isActive {
			active++
		}
		if u.RatingsCount > 0 {
			rated++
		}

		du := dashUser{
			ID:               u.ID,
			Name:             u.Name,
			RatingsCount:     u.RatingsCount,
			LastObsAgo:       "—",
			LastObsAbs:       "—",
			LastRatingAgo:    "—",
			LastRatingAbs:    "—",
			StatusLabel:      "нет данных",
			StatusBadgeClass: "badge",
			Active:           isActive,
		}
		if u.LastObsAt != nil && !u.LastObsAt.IsZero() {
			du.LastObsAgo = agoText(now.Sub(*u.LastObsAt))
			du.LastObsAbs = fmtTime(*u.LastObsAt)
		}
		if u.LastRatingAt != nil && !u.LastRatingAt.IsZero() {
			du.LastRatingAgo = agoText(now.Sub(*u.LastRatingAt))
			du.LastRatingAbs = fmtTime(*u.LastRatingAt)
		}
		switch {
		case lastActivity.IsZero():
			du.StatusLabel, du.StatusBadgeClass = "нет данных", "badge"
		case isActive:
			du.StatusLabel, du.StatusBadgeClass = "активен", "badge badge--ok"
		default:
			du.StatusLabel, du.StatusBadgeClass = "не активен", "badge"
		}
		key := lastActivity
		if key.IsZero() {
			key = u.CreatedAt
		}
		rows = append(rows, row{key: key, du: du, id: u.ID})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].key.Equal(rows[j].key) {
			return rows[i].key.After(rows[j].key)
		}
		return rows[i].id > rows[j].id
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]dashUser, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.du)
	}
	return out, active, rated
}

// latestObservation — время последнего наблюдения: из stats, иначе максимум
// по списку пользователей (если stats недоступен).
func latestObservation(st api.Stats, stOK bool, items []api.UserStat, usersOK bool) *time.Time {
	if stOK && st.LastObsAt != nil && !st.LastObsAt.IsZero() {
		t := *st.LastObsAt
		return &t
	}
	if !usersOK {
		return nil
	}
	var latest *time.Time
	for i := range items {
		t := items[i].LastObsAt
		if t == nil || t.IsZero() {
			continue
		}
		if latest == nil || t.After(*latest) {
			v := *t
			latest = &v
		}
	}
	return latest
}

// freshnessOf — оценка свежести данных относительно интервала снапшотера:
// до 2 интервалов — свежие, до 6 — устаревают, дальше — устарели.
func freshnessOf(now time.Time, last *time.Time, interval time.Duration) freshness {
	if last == nil || last.IsZero() {
		return freshness{Ago: "—", Abs: "—", Label: "нет данных", Tone: "muted", BadgeClass: "badge"}
	}
	if interval <= 0 {
		interval = defaultSnapshotInterval
	}
	age := now.Sub(*last)
	if age < 0 {
		age = 0
	}
	f := freshness{Ago: agoText(age), Abs: fmtTime(*last)}
	switch {
	case age <= 2*interval:
		f.Label, f.Tone = "свежие", "ok"
	case age <= 6*interval:
		f.Label, f.Tone = "устаревают", "warn"
	default:
		f.Label, f.Tone = "устарели", "bad"
	}
	f.BadgeClass = badgeClass(f.Tone)
	return f
}

// buildInfoRows — строки окружения из /admin/info и расписание снапшотера.
func buildInfoRows(info *api.AdminInfo) ([]dashFact, string) {
	rows := make([]dashFact, 0, 8)
	if info.DBOK {
		rows = append(rows, dashFact{Label: "База данных", Value: "OK", BadgeClass: "badge badge--ok"})
	} else {
		rows = append(rows, dashFact{Label: "База данных", Value: "недоступна", BadgeClass: "badge badge--bad"})
	}
	if len(info.OAuthEnabled) > 0 {
		names := make([]string, 0, len(info.OAuthEnabled))
		for _, p := range info.OAuthEnabled {
			names = append(names, oauthLabel(p))
		}
		rows = append(rows, dashFact{Label: "OAuth", Value: strings.Join(names, ", ")})
	} else {
		rows = append(rows, dashFact{Label: "OAuth", Value: "выключен"})
	}
	srcs := make([]string, 0, 2)
	if info.FirmsEnabled {
		srcs = append(srcs, "FIRMS (пожары)")
	}
	if info.OpenAQEnabled {
		srcs = append(srcs, "OpenAQ (воздух)")
	}
	if len(srcs) == 0 {
		rows = append(rows, dashFact{Label: "Доп. источники", Value: "выключены"})
	} else {
		rows = append(rows, dashFact{Label: "Доп. источники", Value: strings.Join(srcs, ", ")})
	}
	if info.RetentionDays > 0 {
		v := fmt.Sprintf("%d дн.", info.RetentionDays)
		if info.BackfillMaxDays > 0 {
			v += fmt.Sprintf(", дозаполнение до %d дн.", info.BackfillMaxDays)
		}
		rows = append(rows, dashFact{Label: "Хранение", Value: v})
	}
	schedule := ""
	parts := make([]string, 0, 3)
	if info.SnapshotInterval != "" {
		parts = append(parts, "каждые "+prettyDuration(info.SnapshotInterval))
	}
	if info.SnapshotPoll != "" {
		parts = append(parts, "poll "+prettyDuration(info.SnapshotPoll))
	}
	if info.SnapshotWorkers > 0 {
		parts = append(parts, fmt.Sprintf("воркеров: %d", info.SnapshotWorkers))
	}
	schedule = strings.Join(parts, ", ")
	if schedule != "" {
		rows = append(rows, dashFact{Label: "Снапшотер", Value: schedule})
	}
	if info.RateRPS > 0 || info.RateBurst > 0 {
		v := strconv.FormatFloat(info.RateRPS, 'f', -1, 64) + " rps"
		if info.RateBurst > 0 {
			v += fmt.Sprintf(", burst %d", info.RateBurst)
		}
		rows = append(rows, dashFact{Label: "Rate limit", Value: v})
	}
	if info.PublicURL != "" {
		rows = append(rows, dashFact{Label: "Публичный URL", Value: info.PublicURL})
	}
	return rows, schedule
}

// buildMetricsParts — производные от /metrics: источники, кэши, дайджест,
// топ маршрутов. Вызывается только при data.M != nil.
func buildMetricsParts(d *dashboardData) {
	m := d.M

	// Внешние источники.
	for _, s := range m.Sources {
		ds := dashSource{Name: s.Name, OK: s.OK, Errors: s.Error, Status: "OK", BadgeClass: "badge badge--ok"}
		if s.Error > 0 {
			ds.Status, ds.BadgeClass = "есть ошибки", "badge badge--bad"
		}
		d.Sources = append(d.Sources, ds)
		d.SourceOK += s.OK
		d.SourceErr += s.Error
	}
	// Кэши: общий hit rate.
	var hits, misses int64
	for _, c := range m.Caches {
		dc := dashCache{Name: c.Name, Hit: c.Hit, Miss: c.Miss, HitRate: c.HitRate(), Lookups: c.Hit + c.Miss}
		d.Caches = append(d.Caches, dc)
		hits += c.Hit
		misses += c.Miss
	}
	d.CacheLookups = hits + misses
	if d.CacheLookups > 0 {
		d.CacheHitRate = float64(hits) / float64(d.CacheLookups) * 100
	}
	switch {
	case d.CacheLookups == 0:
		d.CacheBadge, d.CacheBadgeClass = "нет обращений", "badge"
	case d.CacheHitRate >= 70:
		d.CacheBadge, d.CacheBadgeClass = fmt.Sprintf("hit rate %.1f%%", d.CacheHitRate), "badge badge--ok"
	case d.CacheHitRate < 40:
		d.CacheBadge, d.CacheBadgeClass = fmt.Sprintf("hit rate %.1f%%", d.CacheHitRate), "badge badge--warn"
	default:
		d.CacheBadge, d.CacheBadgeClass = fmt.Sprintf("hit rate %.1f%%", d.CacheHitRate), "badge"
	}

	// Дайджесты: result=ok — успешная доставка, остальные — ошибки.
	digestLabels := map[string]string{
		"ok":          "Доставлено",
		"error":       "Ошибка отправки",
		"bad_status":  "Плохой HTTP-статус",
		"invalid_url": "Неверный URL",
	}
	for _, dg := range m.Digest {
		label, ok := digestLabels[dg.Result]
		if !ok {
			label = dg.Result
		}
		dd := dashDigest{Result: label, Count: dg.Count, BadgeClass: "badge badge--ok"}
		if dg.Result != "ok" {
			dd.BadgeClass = "badge badge--bad"
			d.DigestErrors += dg.Count
		}
		d.DigestTotal += dg.Count
		d.Digest = append(d.Digest, dd)
	}

	// Маршруты: всего запросов и топ по количеству.
	if len(m.Routes) > 0 {
		routes := make([]api.RouteStat, len(m.Routes))
		copy(routes, m.Routes)
		sort.SliceStable(routes, func(i, j int) bool {
			if routes[i].Count != routes[j].Count {
				return routes[i].Count > routes[j].Count
			}
			return routes[i].Route < routes[j].Route
		})
		for _, rt := range routes {
			d.RoutesTotal += rt.Count
		}
		if total := len(routes); total > topRoutesLimit {
			d.RoutesNote = fmt.Sprintf("Показаны топ-%d из %d маршрутов", topRoutesLimit, total)
			routes = routes[:topRoutesLimit]
		}
		d.TopRoutes = routes
	}
}

// buildHealth — сводные индикаторы состояния для строки статуса.
func buildHealth(d *dashboardData) []dashBadge {
	out := make([]dashBadge, 0, 4)

	if d.StatsOK {
		out = append(out, dashBadge{Text: "Бэкенд отвечает", Class: "badge badge--ok", Title: "GET /api/v1/admin/stats выполнен успешно"})
	} else {
		out = append(out, dashBadge{Text: "Бэкенд недоступен", Class: "badge badge--bad", Title: "GET /api/v1/admin/stats не выполнен"})
	}

	switch {
	case d.InfoOK && d.Info.DBOK:
		out = append(out, dashBadge{Text: "БД в порядке", Class: "badge badge--ok", Title: "По данным /api/v1/admin/info"})
	case d.InfoOK:
		out = append(out, dashBadge{Text: "БД недоступна", Class: "badge badge--bad", Title: "По данным /api/v1/admin/info"})
	default:
		out = append(out, dashBadge{Text: "БД: нет данных", Class: "badge", Title: "Эндпоинт /api/v1/admin/info недоступен"})
	}

	switch d.Fresh.Tone {
	case "ok":
		out = append(out, dashBadge{Text: "Данные свежие", Class: "badge badge--ok", Title: freshnessTitle(d)})
	case "warn":
		out = append(out, dashBadge{Text: "Данные устаревают", Class: "badge badge--warn", Title: freshnessTitle(d)})
	case "bad":
		out = append(out, dashBadge{Text: "Данные устарели", Class: "badge badge--bad", Title: freshnessTitle(d)})
	default:
		out = append(out, dashBadge{Text: "Данных ещё нет", Class: "badge", Title: "Наблюдений пока не было"})
	}

	switch {
	case d.M == nil:
		out = append(out, dashBadge{Text: "Источники: нет данных", Class: "badge", Title: "Метрики недоступны"})
	case d.SourceErr == 0:
		out = append(out, dashBadge{Text: "Источники без ошибок", Class: "badge badge--ok", Title: fmt.Sprintf("Успешных походов: %d", d.SourceOK)})
	default:
		out = append(out, dashBadge{
			Text:  fmt.Sprintf("Ошибки источников: %d", d.SourceErr),
			Class: "badge badge--warn",
			Title: fmt.Sprintf("Успешных походов: %d, ошибок: %d; счётчики с момента запуска процесса", d.SourceOK, d.SourceErr),
		})
	}
	return out
}

func freshnessTitle(d *dashboardData) string {
	return fmt.Sprintf("Последнее наблюдение: %s (%s)", d.Fresh.Abs, d.Fresh.Ago)
}

// buildAlerts — что требует внимания оператора. Ошибка «бэкенд недоступен»
// уже показана flash-сообщением над содержимым и здесь не дублируется.
func buildAlerts(d *dashboardData) []dashAlert {
	out := make([]dashAlert, 0, 5)
	const link = "/system"

	if d.InfoOK && !d.Info.DBOK {
		out = append(out, dashAlert{
			Tone:     "bad",
			Text:     "База данных недоступна: бэкенд сообщает об ошибке БД, запись и часть чтений могут не работать.",
			LinkText: "Открыть раздел «Система»",
			Link:     link,
		})
	}
	switch d.Fresh.Label {
	case "устаревают":
		out = append(out, dashAlert{
			Tone:     "warn",
			Text:     fmt.Sprintf("Данные снапшотера устаревают: последнее наблюдение %s (%s).", d.Fresh.Abs, d.Fresh.Ago),
			LinkText: "Проверить снапшотер",
			Link:     link,
		})
	case "устарели":
		out = append(out, dashAlert{
			Tone:     "bad",
			Text:     fmt.Sprintf("Данные снапшотера устарели: последнее наблюдение %s (%s). Фоновый проход, возможно, не работает.", d.Fresh.Abs, d.Fresh.Ago),
			LinkText: "Проверить снапшотер",
			Link:     link,
		})
	case "нет данных":
		if d.StatsOK {
			out = append(out, dashAlert{
				Tone:     "warn",
				Text:     "Наблюдений ещё не было: снапшотер не записал ни одного снимка условий.",
				LinkText: "Проверить снапшотер",
				Link:     link,
			})
		}
	}
	if d.M != nil && d.SourceErr > 0 {
		out = append(out, dashAlert{
			Tone:     "warn",
			Text:     fmt.Sprintf("Ошибки внешних источников: %d (успешных походов: %d, счётчики с момента запуска процесса).", d.SourceErr, d.SourceOK),
			LinkText: "Подробности в разделе «Система»",
			Link:     link,
		})
	}
	if d.DigestErrors > 0 {
		out = append(out, dashAlert{
			Tone:     "bad",
			Text:     fmt.Sprintf("Ошибки доставки утренних дайджестов: %d из %d попыток. Проверьте webhook-адрес и доступность получателя.", d.DigestErrors, d.DigestTotal),
			LinkText: "Подробности в разделе «Система»",
			Link:     link,
		})
	}
	if d.CacheLookups > 0 && d.CacheHitRate < 40 {
		out = append(out, dashAlert{
			Tone:     "warn",
			Text:     fmt.Sprintf("Низкий hit rate кэшей: %.1f%% при %d обращениях, растёт нагрузка на внешние источники.", d.CacheHitRate, d.CacheLookups),
			LinkText: "Статистика в разделе «Система»",
			Link:     link,
		})
	}
	return out
}

// buildCards — KPI-карточки обзора.
func buildCards(d *dashboardData) []dashCard {
	cards := make([]dashCard, 0, 4)

	// 1. Пользователи.
	c := dashCard{Label: "Пользователей", Value: "—"}
	switch {
	case d.StatsOK:
		c.Value = strconv.FormatInt(d.Stats.Users, 10)
	case d.UsersOK:
		c.Value = strconv.FormatInt(d.UsersCount, 10)
	}
	if d.UsersOK && d.UsersCount > 0 {
		c.Meta = fmt.Sprintf("активность за 24 ч: %d из %d", d.Active24h, d.UsersCount)
	} else if d.UsersOK {
		c.Meta = "пока никого"
	}
	cards = append(cards, c)

	// 2. Наблюдения (снапшоты условий).
	c = dashCard{Label: "Наблюдений", Value: "—", Meta: "снапшоты условий"}
	if d.StatsOK {
		c.Value = strconv.FormatInt(d.Stats.Observations, 10)
		if d.Stats.Users > 0 {
			c.Meta = fmt.Sprintf("в среднем %.0f на пользователя", float64(d.Stats.Observations)/float64(d.Stats.Users))
		}
	}
	cards = append(cards, c)

	// 3. Оценки самочувствия.
	c = dashCard{Label: "Оценок", Value: "—", Meta: "самооценки 0–100"}
	if d.StatsOK {
		c.Value = strconv.FormatInt(d.Stats.Ratings, 10)
		if d.UsersOK && d.UsersCount > 0 {
			c.Meta = fmt.Sprintf("у %d из %d пользователей", d.RatedUsers, d.UsersCount)
		}
	}
	cards = append(cards, c)

	// 4. Свежесть последнего наблюдения.
	c = dashCard{Label: "Последнее наблюдение", Value: d.Fresh.Ago, Badge: d.Fresh.Label, BadgeClass: d.Fresh.BadgeClass}
	switch d.Fresh.Tone {
	case "ok":
		c.Tone = "ok"
	case "warn":
		c.Tone = "accent"
	case "bad":
		c.Tone = "bad"
	}
	if d.Fresh.Label == "нет данных" {
		c.Value = "—"
		if d.StatsOK {
			c.Meta = "наблюдений ещё не было"
		}
	} else {
		c.Meta = d.Fresh.Abs
	}
	cards = append(cards, c)

	return cards
}

var goVersionRe = regexp.MustCompile(`version="([^"]+)"`)

// parseRuntimeMetrics вытаскивает go_*/process_* метрики из сырого текста
// /metrics. Возвращает nil, если таких метрик нет.
func parseRuntimeMetrics(text string, now time.Time) *runtimeStats {
	vals := map[string]float64{}
	ver := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name := line
		if i := strings.IndexAny(name, "{ "); i >= 0 {
			name = name[:i]
		}
		if name == "go_info" {
			if m := goVersionRe.FindStringSubmatch(line); m != nil {
				ver = m[1]
			}
			continue
		}
		switch name {
		case "go_goroutines", "go_memstats_alloc_bytes", "go_memstats_sys_bytes",
			"process_resident_memory_bytes", "process_cpu_seconds_total",
			"go_gc_duration_seconds_count", "process_start_time_seconds":
		default:
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if v, err := strconv.ParseFloat(fields[len(fields)-1], 64); err == nil {
			vals[name] = v
		}
	}
	if len(vals) == 0 {
		return nil
	}
	rt := &runtimeStats{
		GoVersion:  ver,
		Goroutines: int64(vals["go_goroutines"]),
		HeapMB:     vals["go_memstats_alloc_bytes"] / (1 << 20),
		SysMB:      vals["go_memstats_sys_bytes"] / (1 << 20),
		RSSMB:      vals["process_resident_memory_bytes"] / (1 << 20),
		CPUSec:     vals["process_cpu_seconds_total"],
		GC:         int64(vals["go_gc_duration_seconds_count"]),
	}
	if start, ok := vals["process_start_time_seconds"]; ok && start > 0 {
		rt.Uptime = uptimeText(now.Sub(time.Unix(int64(start), 0)))
	}
	return rt
}

// ---------- Мелочи ----------

// badgeClass — CSS-класс бейджа по тону.
func badgeClass(tone string) string {
	switch tone {
	case "ok":
		return "badge badge--ok"
	case "warn":
		return "badge badge--warn"
	case "bad":
		return "badge badge--bad"
	case "info":
		return "badge badge--info"
	case "accent":
		return "badge badge--accent"
	}
	return "badge"
}

// oauthLabel — человекочитаемое имя OAuth-провайдера.
func oauthLabel(p string) string {
	switch strings.ToLower(p) {
	case "yandex":
		return "Яндекс"
	case "vk":
		return "VK ID"
	case "google":
		return "Google"
	}
	return p
}

// sameErr — одинаковый ли текст ошибки (чтобы не дублировать общий
// «бэкенд недоступен» в каждом блоке).
func sameErr(a, b error) bool {
	return a != nil && b != nil && a.Error() == b.Error()
}

// infoUnavailable — человекочитаемая причина, почему нет /admin/info, и
// класс уведомления. 404 — это «бэкенд ещё не обновлён», не ошибка страницы.
func infoUnavailable(infoErr, statsErr error) (note, noticeClass string) {
	if infoErr == nil {
		return "Данные о конфигурации не получены.", "notice notice--info"
	}
	msg := infoErr.Error()
	switch {
	case strings.Contains(msg, "HTTP 404"):
		return "Эндпоинт /api/v1/admin/info ещё не развёрнут на бэкенде (HTTP 404). Блок окружения появится после обновления бэкенда, остальные данные загружены.", "notice notice--info"
	case sameErr(infoErr, statsErr):
		return "Бэкенд недоступен: конфигурацию получить не удалось.", "notice notice--bad"
	default:
		return "Не удалось получить конфигурацию бэкенда: " + msg, "notice notice--warn"
	}
}

// fmtTime — абсолютное время в локальной зоне (как dt в шаблоне).
func fmtTime(t time.Time) string {
	return t.Local().Format("02.01.06 15:04")
}

// agoText — относительное время: «только что», «5 мин назад», «3 ч назад»,
// «вчера», «4 дн назад».
func agoText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "только что"
	case d < time.Hour:
		return fmt.Sprintf("%d мин назад", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d ч назад", int(d.Hours()))
	case d < 48*time.Hour:
		return "вчера"
	default:
		return fmt.Sprintf("%d дн назад", int(d.Hours()/24))
	}
}

// uptimeText — «2 дн 3 ч», «3 ч 12 мин», «5 мин».
func uptimeText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%d дн %d ч", days, hours)
	case hours > 0:
		return fmt.Sprintf("%d ч %02d мин", hours, mins)
	default:
		return fmt.Sprintf("%d мин", mins)
	}
}

// prettyDuration — «15m0s» → «15 мин», «1h0m0s» → «1 ч», «30s» → «30 с».
func prettyDuration(raw string) string {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return raw
	}
	switch {
	case d >= time.Hour && d%time.Hour == 0:
		return fmt.Sprintf("%d ч", int(d/time.Hour))
	case d >= time.Minute && d%time.Minute == 0:
		return fmt.Sprintf("%d мин", int(d/time.Minute))
	case d >= time.Second:
		return fmt.Sprintf("%d с", int(d/time.Second))
	default:
		return raw
	}
}
