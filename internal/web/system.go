package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"psp_admin/internal/api"
)

// registerSystem — маршруты секции «Система».
func (s *Server) registerSystem(mux *http.ServeMux) {
	mux.HandleFunc("GET /system", s.system)
	mux.HandleFunc("POST /system/snapshot", s.sysSnapshot)
	mux.HandleFunc("POST /system/prune", s.sysPrune)
}

// Пределы ручного prune (совпадают с валидацией бэкенда POST /admin/prune).
// Если /admin/info доступен и retention_days > 0, верхняя граница сужается
// до retention_days: удалять снапшоты «внутри» окна хранения бессмысленно.
const (
	sysPruneMinDays     = 1
	sysPruneDefaultDays = 365
	sysPruneHardMaxDays = 3650
)

// systemData — данные страницы «Система».
// Все вычисления (доли, проценты, форматирование, сортировки) сделаны в Go,
// шаблон только отображает готовые поля.
type systemData struct {
	PageBase

	// Health — агрегированный индикатор доступности бэкенда и БД.
	Health sysHealth

	// Info — GET /api/v1/admin/info; при ошибке InfoOK=false и InfoErr.
	InfoOK    bool
	Info      *api.AdminInfo
	InfoErr   string
	InfoAt    string // время Info, локально отформатированное
	PublicURL string
	Features  []sysFeature
	Limits    []sysKV

	// Stats — GET /api/v1/admin/stats; ошибка не ломает страницу.
	Stats    api.Stats
	StatsOK  bool
	StatsErr string

	// Метрики /metrics.
	MetricsErr string
	HasMetrics bool
	Sources    []sysSourceRow
	SourceTot  sysSourceTotals
	HasSources bool
	Caches     []sysCacheRow
	CacheTot   sysCacheTotals
	HasCaches  bool
	Snapshot   sysSnapshot
	Digest     []sysDigestRow
	DigestTot  int64
	DigestOK   int64
	DigestFail int64
	HasDigest  bool
	Routes     []sysRouteRow
	RouteTot   sysRouteTotals
	HasRoutes  bool
	Runtime    sysRuntime

	// Параметры формы prune и подсказки из Info.
	PruneDefault int
	PruneMax     int
	PruneHint    string

	// Для пояснения последствий глобальных действий.
	SnapshotInterval string
	SnapshotPoll     string

	// Updated — время сборки страницы.
	Updated string
}

// sysHealth — индикатор health: db_ok из info + доступность бэкенда.
type sysHealth struct {
	State  string // "ok" | "warn" | "bad"
	Label  string
	Detail string
}

// sysFeature — фича бэкенда (OAuth, FIRMS, OpenAQ).
type sysFeature struct {
	Name string
	Text string
	On   bool
}

// sysKV — строка «параметр / значение» с пояснением.
type sysKV struct {
	Label string
	Value string
	Hint  string
}

// sysSourceRow — строка таблицы источников.
type sysSourceRow struct {
	Name       string
	OK         int64
	Error      int64
	Total      int64
	SuccessPct float64
	ErrorPct   float64
	State      string // "ok" | "warn" | "bad"
	Status     string // человекочитаемый статус
}

// sysSourceTotals — итог по всем источникам.
type sysSourceTotals struct {
	OK         int64
	Error      int64
	Total      int64
	SuccessPct float64
	ErrorPct   float64
	State      string
	Status     string
}

// sysCacheRow — строка таблицы кэшей.
type sysCacheRow struct {
	Name   string
	Hit    int64
	Miss   int64
	Total  int64
	HitPct float64
}

// sysCacheTotals — итог по кэшам.
type sysCacheTotals struct {
	Hit    int64
	Miss   int64
	Total  int64
	HitPct float64
}

// sysSnapshot — состояние снапшотера.
type sysSnapshot struct {
	HasData       bool // был ли хоть один проход (метрики не нулевые)
	PassSec       float64
	PassHuman     string
	UsersLastPass int64
}

// sysDigestRow — строка таблицы доставок дайджеста.
type sysDigestRow struct {
	Result string // сырой результат из метрики (ok/error/…)
	Label  string // человекочитаемая подпись
	Count  int64
	State  string // "ok" | "bad"
}

// sysRouteRow — строка таблицы HTTP-маршрутов.
type sysRouteRow struct {
	Route        string
	Count        int64
	Errors       int64 // 4xx + 5xx
	ClientErrors int64 // 4xx
	ServerErrors int64 // 5xx
	ErrorPct     float64
	AvgSec       float64
	AvgHuman     string
	TotalSec     float64
	TotalHuman   string
	State        string // "ok" | "warn" | "bad"
	Status       string // "норма" | "4xx" | "5xx"
}

// sysRouteTotals — итог по HTTP-маршрутам.
type sysRouteTotals struct {
	Count        int64
	Errors       int64
	ClientErrors int64
	ServerErrors int64
	ErrorPct     float64
	TotalSec     float64
	TotalHuman   string
	State        string
	Status       string
}

// sysRuntime — Go runtime бэкенда (из стандартных go_*/process_* метрик /metrics).
type sysRuntime struct {
	Available  bool
	GoVersion  string
	Uptime     string
	StartAt    string
	Goroutines string
	HeapAlloc  string
	GCCount    string
	Details    []sysKV
}

// system — GET /system: диагностическая панель.
func (s *Server) system(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := systemData{
		PageBase:     baseOf(r),
		PruneDefault: sysPruneDefaultDays,
		PruneMax:     sysPruneHardMaxDays,
		PruneHint:    fmt.Sprintf("Параметры бэкенда недоступны. Допустимое окно: от %d до %d дн.", sysPruneMinDays, sysPruneHardMaxDays),
		Updated:      time.Now().Format("02.01.2006 15:04:05"),
	}
	data.Title = "Система"
	data.Nav = "system"

	// 1. Конфигурация и лимиты бэкенда.
	if info, err := s.cli.Info(ctx); err == nil && info != nil {
		data.InfoOK = true
		data.Info = info
		data.InfoAt = sysFormatTime(info.Time)
		data.PublicURL = strings.TrimSpace(info.PublicURL)
		data.SnapshotInterval = sysDurLabel(info.SnapshotInterval)
		data.SnapshotPoll = sysDurLabel(info.SnapshotPoll)
		data.Features, data.Limits = sysBuildInfo(info)
		if info.RetentionDays > 0 {
			maxDays := info.RetentionDays
			if maxDays > sysPruneHardMaxDays {
				maxDays = sysPruneHardMaxDays
			}
			data.PruneMax = maxDays
			data.PruneDefault = maxDays
			if data.PruneDefault < sysPruneMinDays {
				data.PruneDefault = sysPruneMinDays
			}
			data.PruneHint = fmt.Sprintf("Срок хранения в конфигурации: %d дн. Допустимое окно: от %d до %d дн.", info.RetentionDays, sysPruneMinDays, maxDays)
		} else {
			data.PruneHint = fmt.Sprintf("Автоматическая очистка выключена (срок хранения 0 дн.). Допустимое окно: от %d до %d дн.", sysPruneMinDays, sysPruneHardMaxDays)
		}
	} else {
		if err == nil {
			err = fmt.Errorf("пустой ответ")
		}
		data.InfoErr = sysErrText(err)
	}

	// 2. Сводка по данным БД (необязательна: ошибка не ломает диагностику).
	if st, err := s.cli.Stats(ctx); err == nil {
		data.Stats = st
		data.StatsOK = true
	} else {
		data.StatsErr = sysErrText(err)
	}

	// 3. Метрики /metrics: источники, кэши, снапшот, маршруты, runtime.
	if txt, err := s.cli.MetricsText(ctx); err == nil {
		data.HasMetrics = true
		m := api.ParseMetrics(txt)
		ex := sysParseExtraMetrics(txt)
		sysBuildMetrics(&data, m, ex, time.Now())
	} else {
		data.MetricsErr = sysErrText(err)
	}

	// 4. Health: db_ok из info + фактическая доступность бэкенда.
	data.Health = sysHealthOf(data)

	s.render(w, "system", data)
}

// sysSnapshot — POST /system/snapshot: принудительный проход снапшотера по всем.
// Сам проход может быть долгим; подтверждение — на стороне браузера (data-confirm).
func (s *Server) sysSnapshot(w http.ResponseWriter, r *http.Request) {
	written, err := s.cli.SnapshotAll(r.Context())
	if err != nil {
		redirect(w, r, "/system", "", err.Error(), nil)
		return
	}
	redirect(w, r, "/system", "snapshot_all", "", url.Values{"ft": {fmt.Sprintf("Записано снапшотов: %d.", written)}})
}

// sysPrune — POST /system/prune: ручной retention (удаление старых снапшотов
// без оценок за окном days). Верхняя граница — retention_days из info, если
// он доступен (иначе 3650, как в бэкенде). Валидация до вызова API: при
// неверном days бэкенд не трогаем.
func (s *Server) sysPrune(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	raw := strings.TrimSpace(r.PostFormValue("days"))
	days, err := strconv.Atoi(raw)
	maxDays, hint := s.sysPruneMaxDays(r.Context())
	if err != nil || days < sysPruneMinDays || days > maxDays {
		redirect(w, r, "/system", "", fmt.Sprintf("Укажите целое число дней от %d до %d. %s", sysPruneMinDays, maxDays, hint), nil)
		return
	}
	pruned, err := s.cli.Prune(r.Context(), days)
	if err != nil {
		redirect(w, r, "/system", "", err.Error(), nil)
		return
	}
	redirect(w, r, "/system", "prune", "", url.Values{"ft": {fmt.Sprintf("Удалено снапшотов: %d (окно %d дн.).", pruned, days)}})
}

// sysPruneMaxDays — верхняя граница окна prune и подсказка для ошибки.
// Info запрашивается только на POST /prune (страница GET уже показывает лимит).
func (s *Server) sysPruneMaxDays(ctx context.Context) (int, string) {
	if info, err := s.cli.Info(ctx); err == nil && info != nil && info.RetentionDays > 0 {
		maxDays := info.RetentionDays
		if maxDays > sysPruneHardMaxDays {
			maxDays = sysPruneHardMaxDays
		}
		return maxDays, fmt.Sprintf("Срок хранения в конфигурации: %d дн.", info.RetentionDays)
	}
	return sysPruneHardMaxDays, "Параметры бэкенда недоступны. Допустимое окно: от 1 до 3650 дн."
}

// sysHealthOf — сводный индикатор: db_ok из info + доступность /metrics и /stats.
func sysHealthOf(d systemData) sysHealth {
	switch {
	case d.InfoOK && d.Info.DBOK:
		detail := "база данных доступна"
		if d.HasMetrics {
			detail += " · метрики доступны"
		} else {
			detail += " · метрики недоступны"
		}
		return sysHealth{State: "ok", Label: "Бэкенд и БД в норме", Detail: detail}
	case d.InfoOK && !d.Info.DBOK:
		return sysHealth{State: "bad", Label: "БД недоступна", Detail: "проверьте PostgreSQL и подключение бэкенда"}
	case d.HasMetrics || d.StatsOK:
		detail := "GET /admin/info недоступен: " + d.InfoErr
		if d.HasMetrics {
			detail += " · метрики доступны"
		} else {
			detail += " · метрики недоступны"
		}
		return sysHealth{State: "warn", Label: "Бэкенд отвечает, конфигурация недоступна", Detail: detail}
	default:
		return sysHealth{State: "bad", Label: "Бэкенд недоступен", Detail: "конфигурация: " + d.InfoErr + " · метрики: " + d.MetricsErr}
	}
}

// sysBuildInfo — фичи и лимиты из AdminInfo для отображения.
func sysBuildInfo(in *api.AdminInfo) ([]sysFeature, []sysKV) {
	oauthText := strings.Join(in.OAuthEnabled, ", ")
	oauthOn := len(in.OAuthEnabled) > 0
	if !oauthOn {
		oauthText = "провайдеры не настроены"
	}
	features := []sysFeature{
		{Name: "OAuth", Text: oauthText, On: oauthOn},
		{Name: "FIRMS (пожары)", Text: sysOnOff(in.FirmsEnabled), On: in.FirmsEnabled},
		{Name: "OpenAQ (станции)", Text: sysOnOff(in.OpenAQEnabled), On: in.OpenAQEnabled},
	}

	retention := "не задан"
	if in.RetentionDays > 0 {
		retention = fmt.Sprintf("%d дн.", in.RetentionDays)
	}
	limits := []sysKV{
		{Label: "Срок хранения снапшотов", Value: retention, Hint: "0: не удалять автоматически"},
		{Label: "Дозаполнение истории, максимум", Value: fmt.Sprintf("%d дн.", in.BackfillMaxDays), Hint: "глубина ручного дозаполнения истории"},
		{Label: "Rate limit", Value: fmt.Sprintf("%s rps / burst %d", sysFloat(in.RateRPS), in.RateBurst), Hint: "лимит запросов к API на клиента"},
		{Label: "Климатические нормы", Value: fmt.Sprintf("%d лет", in.ClimateYears), Hint: "глубина климатических норм"},
		{Label: "Снапшотер: интервал", Value: sysDurLabel(in.SnapshotInterval), Hint: "как часто пишутся снапшоты условий"},
		{Label: "Снапшотер: проверка", Value: sysDurLabel(in.SnapshotPoll), Hint: "как часто проверяется необходимость прохода"},
		{Label: "Снапшотер: воркеры", Value: strconv.Itoa(in.SnapshotWorkers), Hint: "параллельность прохода по пользователям"},
		{Label: "Радиус землетрясений", Value: fmt.Sprintf("%s км", sysFloat(in.SeismicRadiusKm)), Hint: "сейсмика вокруг точки пользователя"},
		{Label: "Радиус пожаров", Value: fmt.Sprintf("%s км · лимит %d", sysFloat(in.FireRadiusKm), in.FireLimit), Hint: "FIRMS: радиус поиска и максимум очагов"},
		{Label: "Радиус OpenAQ", Value: fmt.Sprintf("%s м", sysFloat(in.OpenAqRadiusM)), Hint: "поиск ближайших станций"},
	}
	return features, limits
}

// sysBuildMetrics — сводки по источникам, кэшам, снапшоту, дайджесту, маршрутам и runtime.
func sysBuildMetrics(d *systemData, m *api.Metrics, ex *sysExtraMetrics, now time.Time) {
	d.Sources, d.SourceTot = sysBuildSources(m.Sources)
	d.HasSources = len(d.Sources) > 0
	d.Caches, d.CacheTot = sysBuildCaches(m.Caches)
	d.HasCaches = len(d.Caches) > 0
	d.Snapshot, d.Digest, d.DigestTot = sysBuildSnapshot(m)
	for _, row := range d.Digest {
		if row.Result == "ok" {
			d.DigestOK += row.Count
		} else {
			d.DigestFail += row.Count
		}
	}
	d.HasDigest = len(d.Digest) > 0
	d.Routes, d.RouteTot = sysBuildRoutes(m.Routes, ex)
	d.HasRoutes = len(d.Routes) > 0
	d.Runtime = sysBuildRuntime(ex, now)
}

// sysBuildSources — строки таблицы источников: доли успеха/ошибок, статус,
// сортировка «проблемные сверху» (bad → warn → ok, затем по числу ошибок).
func sysBuildSources(sources []api.SourceStat) ([]sysSourceRow, sysSourceTotals) {
	rows := make([]sysSourceRow, 0, len(sources))
	var tot sysSourceTotals
	for _, s := range sources {
		row := sysSourceRow{Name: s.Name, OK: s.OK, Error: s.Error, Total: s.OK + s.Error}
		if row.Total > 0 {
			row.SuccessPct = float64(row.OK) / float64(row.Total) * 100
			row.ErrorPct = 100 - row.SuccessPct
		}
		row.State, row.Status = sysSourceState(row.Total, row.OK, row.Error, row.SuccessPct)
		rows = append(rows, row)
		tot.OK += row.OK
		tot.Error += row.Error
	}
	tot.Total = tot.OK + tot.Error
	if tot.Total > 0 {
		tot.SuccessPct = float64(tot.OK) / float64(tot.Total) * 100
		tot.ErrorPct = 100 - tot.SuccessPct
	}
	tot.State, tot.Status = sysSourceState(tot.Total, tot.OK, tot.Error, tot.SuccessPct)

	sort.SliceStable(rows, func(i, j int) bool {
		si, sj := sysSeverity(rows[i].State), sysSeverity(rows[j].State)
		if si != sj {
			return si > sj
		}
		if rows[i].Error != rows[j].Error {
			return rows[i].Error > rows[j].Error
		}
		return rows[i].Name < rows[j].Name
	})
	return rows, tot
}

// sysSourceState — статус источника: без ошибок — норма; при ошибках <10%
// (успех ≥90%) — предупреждение; иначе сбои.
func sysSourceState(total, ok, errs int64, successPct float64) (state, status string) {
	switch {
	case total == 0:
		return "warn", "нет данных"
	case errs == 0:
		return "ok", "норма"
	case ok == 0:
		return "bad", "сбои"
	case successPct >= 90:
		return "warn", "есть ошибки"
	default:
		return "bad", "сбои"
	}
}

// sysBuildCaches — таблица кэшей и общий hit rate.
func sysBuildCaches(caches []api.CacheStat) ([]sysCacheRow, sysCacheTotals) {
	rows := make([]sysCacheRow, 0, len(caches))
	var tot sysCacheTotals
	for _, c := range caches {
		row := sysCacheRow{Name: c.Name, Hit: c.Hit, Miss: c.Miss, Total: c.Hit + c.Miss, HitPct: c.HitRate()}
		rows = append(rows, row)
		tot.Hit += c.Hit
		tot.Miss += c.Miss
	}
	tot.Total = tot.Hit + tot.Miss
	if tot.Total > 0 {
		tot.HitPct = float64(tot.Hit) / float64(tot.Total) * 100
	}
	return rows, tot
}

// sysBuildSnapshot — состояние снапшотера, дайджесты и их сумма.
func sysBuildSnapshot(m *api.Metrics) (sysSnapshot, []sysDigestRow, int64) {
	users := int64(m.SnapshotUsers + 0.5)
	snap := sysSnapshot{
		PassSec:       m.SnapshotPass,
		PassHuman:     sysHumanDuration(m.SnapshotPass),
		UsersLastPass: users,
	}
	snap.HasData = m.SnapshotPass > 0 || users > 0

	labels := map[string]string{
		"ok":          "доставлено",
		"error":       "ошибка отправки",
		"bad_status":  "плохой HTTP-статус",
		"invalid_url": "некорректный URL",
	}
	rows := make([]sysDigestRow, 0, len(m.Digest))
	var total int64
	for _, d := range m.Digest {
		label := labels[d.Result]
		if label == "" {
			label = d.Result
		}
		state := "bad"
		if d.Result == "ok" {
			state = "ok"
		}
		rows = append(rows, sysDigestRow{Result: d.Result, Label: label, Count: d.Count, State: state})
		total += d.Count
	}
	return snap, rows, total
}

// sysBuildRoutes — таблица HTTP-маршрутов: запросы, ошибки 4xx/5xx, среднее
// и суммарное время. Сортировка: сначала маршруты с 5xx, затем с 4xx,
// внутри групп — по суммарному времени (топ «тяжёлых» сверху).
func sysBuildRoutes(routes []api.RouteStat, ex *sysExtraMetrics) ([]sysRouteRow, sysRouteTotals) {
	rows := make([]sysRouteRow, 0, len(routes))
	var tot sysRouteTotals
	for _, rs := range routes {
		row := sysRouteRow{Route: rs.Route, Count: rs.Count, AvgSec: rs.AvgSec, TotalSec: rs.AvgSec * float64(rs.Count)}
		if re := ex.routes[rs.Route]; re != nil {
			row.Errors = re.client4xx + re.server5xx
			row.ClientErrors = re.client4xx
			row.ServerErrors = re.server5xx
			if re.requests > 0 && row.Count == 0 {
				row.Count = re.requests
			}
			if re.durCount > 0 {
				row.TotalSec = re.totalSec
				row.AvgSec = re.totalSec / float64(re.durCount)
			}
		}
		if row.Count > 0 {
			row.ErrorPct = float64(row.Errors) / float64(row.Count) * 100
		}
		row.AvgHuman = sysHumanDuration(row.AvgSec)
		row.TotalHuman = sysHumanDuration(row.TotalSec)
		row.State, row.Status = sysRouteState(row.ServerErrors, row.Errors)
		rows = append(rows, row)

		tot.Count += row.Count
		tot.Errors += row.Errors
		tot.ClientErrors += row.ClientErrors
		tot.ServerErrors += row.ServerErrors
		tot.TotalSec += row.TotalSec
	}
	if tot.Count > 0 {
		tot.ErrorPct = float64(tot.Errors) / float64(tot.Count) * 100
	}
	tot.TotalHuman = sysHumanDuration(tot.TotalSec)
	tot.State, tot.Status = sysRouteState(tot.ServerErrors, tot.Errors)

	sort.SliceStable(rows, func(i, j int) bool {
		wi, wj := sysRouteWeight(rows[i]), sysRouteWeight(rows[j])
		if wi != wj {
			return wi > wj
		}
		if rows[i].TotalSec != rows[j].TotalSec {
			return rows[i].TotalSec > rows[j].TotalSec
		}
		if rows[i].Errors != rows[j].Errors {
			return rows[i].Errors > rows[j].Errors
		}
		return rows[i].Route < rows[j].Route
	})
	return rows, tot
}

// sysRouteState — статус маршрута: 5xx важнее 4xx; без ошибок — норма.
func sysRouteState(server5xx, errs int64) (state, status string) {
	switch {
	case server5xx > 0:
		return "bad", "5xx"
	case errs > 0:
		return "warn", "4xx"
	default:
		return "ok", "норма"
	}
}

// sysRouteWeight — приоритет сортировки маршрутов (5xx → 2, 4xx → 1).
func sysRouteWeight(r sysRouteRow) int {
	if r.ServerErrors > 0 {
		return 2
	}
	if r.Errors > 0 {
		return 1
	}
	return 0
}

// sysSeverity — приоритет сортировки источников.
func sysSeverity(state string) int {
	switch state {
	case "bad":
		return 2
	case "warn":
		return 1
	default:
		return 0
	}
}

// ---------- Парсинг дополнительных метрик /metrics ----------

// sysSampleRe — строка экспозиции Prometheus: name{labels} value.
var sysSampleRe = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(?:\{([^}]*)\})?\s+([0-9.eE+-]+)`)

// sysRouteExtra — агрегаты по маршруту из сырых метрик: ошибки по кодам и
// суммарное время (psp_http_requests_total / psp_http_duration_seconds_*).
type sysRouteExtra struct {
	requests  int64
	client4xx int64
	server5xx int64
	totalSec  float64
	durCount  int64
}

// sysExtraMetrics — то, чего нет в api.Metrics: runtime бэкенда и ошибки
// HTTP-маршрутов. api.ParseMetrics даёт источники/кэши/снапшот/дайджест,
// а здесь добираем go_*/process_* и разбивку psp_http_* по кодам.
type sysExtraMetrics struct {
	samples   map[string]float64
	routes    map[string]*sysRouteExtra
	goVersion string
}

func (ex *sysExtraMetrics) route(name string) *sysRouteExtra {
	re := ex.routes[name]
	if re == nil {
		re = &sysRouteExtra{}
		ex.routes[name] = re
	}
	return re
}

func (ex *sysExtraMetrics) sample(name string) (float64, bool) {
	v, ok := ex.samples[name]
	return v, ok
}

// sysParseExtraMetrics — разбор сырого текста /metrics (только нужные семейства).
func sysParseExtraMetrics(text string) *sysExtraMetrics {
	ex := &sysExtraMetrics{samples: map[string]float64{}, routes: map[string]*sysRouteExtra{}}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		mm := sysSampleRe.FindStringSubmatch(line)
		if mm == nil {
			continue
		}
		name, labels, valStr := mm[1], mm[2], mm[3]
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			continue
		}
		lbl := sysLabels(labels)
		switch name {
		case "go_info":
			if v := lbl["version"]; v != "" {
				ex.goVersion = v
			}
		case "psp_http_requests_total":
			re := ex.route(lbl["route"])
			re.requests += int64(val)
			if code, err := strconv.Atoi(lbl["code"]); err == nil {
				switch {
				case code >= 500:
					re.server5xx += int64(val)
				case code >= 400:
					re.client4xx += int64(val)
				}
			}
		case "psp_http_duration_seconds_sum":
			ex.route(lbl["route"]).totalSec += val
		case "psp_http_duration_seconds_count":
			ex.route(lbl["route"]).durCount += int64(val)
		case "psp_http_duration_seconds_bucket":
			// Гистограмма по бакетам не нужна: сумма и количество берём из *_sum/*_count.
		default:
			ex.samples[name] = val
		}
	}
	return ex
}

// sysLabels — `a="1",b="2"` → map (значения в кавычках); как в api/metrics.go.
func sysLabels(s string) map[string]string {
	out := map[string]string{}
	if s == "" {
		return out
	}
	for _, pair := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return out
}

// sysBuildRuntime — Go runtime бэкенда и аптайм процесса из go_*/process_* метрик.
func sysBuildRuntime(ex *sysExtraMetrics, now time.Time) sysRuntime {
	rt := sysRuntime{}
	val := func(names ...string) (float64, bool) {
		for _, n := range names {
			if v, ok := ex.sample(n); ok {
				return v, true
			}
		}
		return 0, false
	}

	if v, ok := val("go_goroutines"); ok {
		rt.Available = true
		rt.Goroutines = fmt.Sprintf("%.0f", v)
	}
	if v, ok := val("go_memstats_heap_alloc_bytes", "go_memstats_alloc_bytes"); ok {
		rt.Available = true
		rt.HeapAlloc = sysBytes(v)
	}

	// GC: количество циклов и суммарные/средние паузы.
	gcCount, hasGC := val("go_gc_duration_seconds_count")
	gcSum, hasGCSum := val("go_gc_duration_seconds_sum")
	if hasGC {
		rt.GCCount = fmt.Sprintf("%.0f", gcCount)
	}
	var gcTotal, gcAvg string
	if hasGC && gcCount > 0 {
		gcTotal = sysPauseMs(gcSum)
		if hasGCSum {
			gcAvg = sysPauseMs(gcSum / gcCount)
		}
	}

	// Аптайм процесса по process_start_time_seconds.
	startAt, uptime := "", ""
	if start, ok := val("process_start_time_seconds"); ok && start > 0 {
		t := time.Unix(int64(start), 0)
		startAt = t.Local().Format("02.01.2006 15:04:05")
		if up := now.Sub(t).Seconds(); up >= 0 {
			uptime = sysUptime(up)
		}
	}
	rt.StartAt = startAt
	rt.Uptime = uptime

	rt.GoVersion = ex.goVersion

	// Дополнительные детали (только присутствующие метрики; пустые не выводим).
	add := func(label, value string) {
		if value != "" {
			rt.Details = append(rt.Details, sysKV{Label: label, Value: value})
		}
	}
	if v, ok := val("go_threads"); ok {
		add("Потоки ОС (threads)", fmt.Sprintf("%.0f", v))
	}
	if v, ok := val("go_memstats_heap_inuse_bytes"); ok {
		add("Heap in use", sysBytes(v))
	}
	if v, ok := val("go_memstats_heap_sys_bytes"); ok {
		add("Heap sys", sysBytes(v))
	}
	if v, ok := val("go_memstats_sys_bytes"); ok {
		add("Память Go (sys)", sysBytes(v))
	}
	if v, ok := val("process_resident_memory_bytes"); ok {
		add("RSS процесса", sysBytes(v))
	}
	if hasGC && gcCount > 0 {
		add("Паузы GC", fmt.Sprintf("всего %s, в среднем %s за цикл", gcTotal, gcAvg))
	}
	if v, ok := val("process_cpu_seconds_total"); ok {
		add("CPU процесса", fmt.Sprintf("%.2f с", v))
	}
	if v, ok := val("process_open_fds"); ok {
		add("Открытых дескрипторов", fmt.Sprintf("%.0f", v))
	}
	if rt.GoVersion != "" || rt.Uptime != "" || rt.StartAt != "" || rt.Goroutines != "" || rt.HeapAlloc != "" || rt.GCCount != "" || len(rt.Details) > 0 {
		rt.Available = true
	}
	return rt
}

// ---------- Форматирование ----------

// sysFormatTime — RFC3339 из Info.Time → локальное «02.01.2006 15:04:05»;
// при ошибке парсинга возвращает исходную строку.
// sysErrText — текст ошибки для показа в предложении: без хвостовых точек
// и пробелов, чтобы шаблон мог единообразно добавить свою точку.
func sysErrText(err error) string {
	return strings.TrimRight(strings.TrimSpace(err.Error()), ". ")
}

func sysFormatTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Local().Format("02.01.2006 15:04:05")
	}
	return s
}

// sysFloat — компактное число без лишних нулей: 5 → "5", 1000 → "1000", 0.5 → "0.5".
func sysFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// sysOnOff — «включён» / «выключен».
func sysOnOff(on bool) string {
	if on {
		return "включён"
	}
	return "выключен"
}

// sysDurLabel — компактная подпись для конфигурационных длительностей
// (snapshot_interval/snapshot_poll в Go-формате «15m0s» → «15 мин»).
// Если строка не парсится как duration, возвращается как есть.
func sysDurLabel(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return s
	}
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	sec := int((d % time.Minute) / time.Second)
	switch {
	case h > 0 && m == 0 && sec == 0:
		return fmt.Sprintf("%d ч", h)
	case h > 0 && sec == 0:
		return fmt.Sprintf("%d ч %d мин", h, m)
	case h > 0:
		return fmt.Sprintf("%d ч %d мин %d с", h, m, sec)
	case m > 0 && sec == 0:
		return fmt.Sprintf("%d мин", m)
	case m > 0:
		return fmt.Sprintf("%d мин %d с", m, sec)
	default:
		return fmt.Sprintf("%d с", sec)
	}
}

// sysHumanDuration — человекочитаемая длительность: мс / с / м с / ч м.
func sysHumanDuration(sec float64) string {
	if sec <= 0 {
		return "0 мс"
	}
	if sec < 1 {
		ms := sec * 1000
		switch {
		case ms < 0.1:
			return "<0.1 мс"
		case ms < 10:
			return fmt.Sprintf("%.2f мс", ms)
		case ms < 100:
			return fmt.Sprintf("%.1f мс", ms)
		default:
			return fmt.Sprintf("%.0f мс", ms)
		}
	}
	if sec < 60 {
		return fmt.Sprintf("%.2f с", sec)
	}
	s := int64(sec)
	if s < 3600 {
		return fmt.Sprintf("%d м %02d с", s/60, s%60)
	}
	return fmt.Sprintf("%d ч %02d м", s/3600, (s%3600)/60)
}

// sysPauseMs — пауза GC в миллисекундах/секундах.
func sysPauseMs(sec float64) string {
	ms := sec * 1000
	switch {
	case ms < 0.1:
		return "<0.1 мс"
	case ms < 10:
		return fmt.Sprintf("%.2f мс", ms)
	case ms < 1000:
		return fmt.Sprintf("%.1f мс", ms)
	default:
		return fmt.Sprintf("%.2f с", sec)
	}
}

// sysBytes — размер в двоичных единицах: «4.2 МиБ».
func sysBytes(v float64) string {
	if v <= 0 {
		return "0 Б"
	}
	units := []string{"Б", "КиБ", "МиБ", "ГиБ", "ТиБ"}
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// sysUptime — аптайм процесса: «3 ч 41 м» / «2 д 03 ч» / «12 м».
func sysUptime(sec float64) string {
	if sec < 0 {
		return ""
	}
	s := int64(sec)
	d, h, m := s/86400, (s%86400)/3600, (s%3600)/60
	switch {
	case d > 0:
		return fmt.Sprintf("%d д %02d ч", d, h)
	case h > 0:
		return fmt.Sprintf("%d ч %02d м", h, m)
	case m > 0:
		return fmt.Sprintf("%d м", m)
	default:
		return fmt.Sprintf("%d с", s)
	}
}
