package web

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"psp_admin/internal/api"
)

// registerUser — маршруты карточки пользователя.
//
// Формы (имена полей и маршруты сохраняют обратную совместимость):
//
//	POST /users/{id}/profile              — PATCH профиля (имя, email, язык, дата
//	                                        рождения, локация, дайджест, webhook);
//	POST /users/{id}/password             — установить/сменить пароль (password,
//	                                        password_confirm);
//	POST /users/{id}/oauth/{provider}/unlink — отвязать OAuth-провайдера;
//	POST /users/{id}/ratings              — добавить/заменить оценку (value, note,
//	                                        rated_for, rated_at, tz);
//	POST /users/{id}/ratings/{rid}/delete — удалить оценку;
//	POST /users/{id}/backfill             — дозаполнить историю (days);
//	POST /users/{id}/snapshot             — снапшот условий сейчас;
//	POST /users/{id}/notify               — быстрая форма дайджеста (hour, webhook_url);
//	POST /users/{id}/token                — перевыпуск API-токена;
//	POST /users/{id}/delete               — удаление пользователя (каскад).
func (s *Server) registerUser(mux *http.ServeMux) {
	mux.HandleFunc("GET /users/{id}", s.user)
	mux.HandleFunc("POST /users/{id}/profile", s.userProfile)
	mux.HandleFunc("POST /users/{id}/password", s.userPassword)
	mux.HandleFunc("POST /users/{id}/oauth/{provider}/unlink", s.userOAuthUnlink)
	mux.HandleFunc("POST /users/{id}/ratings", s.userRatingCreate)
	mux.HandleFunc("POST /users/{id}/ratings/{rid}/delete", s.userRatingDelete)
	mux.HandleFunc("POST /users/{id}/backfill", s.userBackfill)
	mux.HandleFunc("POST /users/{id}/snapshot", s.userSnapshot)
	mux.HandleFunc("POST /users/{id}/notify", s.userNotify)
	mux.HandleFunc("POST /users/{id}/token", s.userResetToken)
	mux.HandleFunc("POST /users/{id}/delete", s.userDelete)
}

// oauthProvider — строка блока «Способы входа»: известный провайдер и привязан ли он.
type oauthProvider struct {
	Key    string
	Label  string
	Linked bool
}

// localeOption — вариант выбора языка интерфейса/писем пользователя.
type localeOption struct {
	Code  string
	Label string
}

// allOAuthProviders — поддерживаемые бэкендом провайдеры (yandex, vk, google).
var allOAuthProviders = []oauthProvider{
	{Key: "yandex", Label: "Яндекс ID"},
	{Key: "vk", Label: "VK ID"},
	{Key: "google", Label: "Google"},
}

// knownOAuthProvider — поддерживается ли провайдер (для ранней проверки пути).
func knownOAuthProvider(key string) bool {
	for _, p := range allOAuthProviders {
		if p.Key == key {
			return true
		}
	}
	return false
}

// buildOAuthProviders — список провайдеров с отметкой «привязан» по U.OAuthProviders.
// Неизвестные (на будущее) привязанные провайдеры добавляются в конец, чтобы
// админ всё равно мог их увидеть.
func buildOAuthProviders(linked []string) []oauthProvider {
	isLinked := make(map[string]bool, len(linked))
	for _, p := range linked {
		isLinked[strings.ToLower(strings.TrimSpace(p))] = true
	}
	out := make([]oauthProvider, 0, len(allOAuthProviders)+len(linked))
	seen := make(map[string]bool, len(allOAuthProviders))
	for _, p := range allOAuthProviders {
		p.Linked = isLinked[p.Key]
		seen[p.Key] = true
		out = append(out, p)
	}
	for _, p := range linked {
		key := strings.ToLower(strings.TrimSpace(p))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, oauthProvider{Key: key, Label: key, Linked: true})
	}
	return out
}

// userData — данные страницы карточки пользователя.
type userData struct {
	PageBase
	U       api.UserStat
	C       *api.Conditions
	R       api.Ratings
	F       *api.ForecastResp
	Hist    []histScore
	Spark   string
	HasCond bool

	// Loaded — пользователь успешно получен (иначе показываем только ошибку).
	Loaded bool
	// OAuth — провайдеры yandex/vk/google с отметкой «привязан».
	OAuth []oauthProvider
	// Locales — варианты select языка (ru/en).
	Locales []localeOption
	// UserNow/UserToday/UserYesterday — «сейчас» в часовом поясе пользователя;
	// нужны для подсказок формы оценок (rated_for/rated_at).
	UserNow       string
	UserToday     string
	UserYesterday string
	// BackfillMax — максимум дней для дозаполнения (из /admin/info; 92 по умолчанию).
	BackfillMax int
}

// ---------- helpers для шаблона (значения полей форм) ----------

// HasEmail — у пользователя указан email.
func (d userData) HasEmail() bool {
	return d.U.Email != nil && strings.TrimSpace(*d.U.Email) != ""
}

// EmailInput — значение поля email ("" если не задан).
func (d userData) EmailInput() string {
	if d.U.Email == nil {
		return ""
	}
	return *d.U.Email
}

// BirthInput — значение поля birth_date (YYYY-MM-DD или "").
func (d userData) BirthInput() string {
	if d.U.BirthDate == nil {
		return ""
	}
	return *d.U.BirthDate
}

// NotifyHourInput — значение поля notify_hour ("" = выключено).
func (d userData) NotifyHourInput() string {
	if d.U.NotifyHour == nil {
		return ""
	}
	return strconv.Itoa(*d.U.NotifyHour)
}

// WebhookInput — значение поля webhook_url ("" если не задан).
func (d userData) WebhookInput() string {
	if d.U.WebhookURL == nil {
		return ""
	}
	return *d.U.WebhookURL
}

// LatInput/LonInput — текущие координаты для полей формы; пусто, если
// локация не задана (нули не подставляем — это не «точка 0,0»).
func (d userData) LatInput() string {
	if !d.U.LocationSet {
		return ""
	}
	return strconv.FormatFloat(d.U.Latitude, 'f', -1, 64)
}

func (d userData) LonInput() string {
	if !d.U.LocationSet {
		return ""
	}
	return strconv.FormatFloat(d.U.Longitude, 'f', -1, 64)
}

// TZName — часовой пояс пользователя для подсказок (UTC, если пуст).
func (d userData) TZName() string {
	if strings.TrimSpace(d.U.Timezone) == "" {
		return "UTC"
	}
	return d.U.Timezone
}

// OAuthLinkedCount — сколько OAuth-провайдеров привязано.
func (d userData) OAuthLinkedCount() int { return len(d.U.OAuthProviders) }

// When — момент времени в часовом поясе пользователя (для таблиц карточки).
func (d userData) When(t time.Time) string {
	return t.In(userLoc(d.U.Timezone)).Format("02.01.2006 15:04")
}

// OAuthLastOnly — привязан ровно один способ входа и пароля нет: отвязать
// последний способ нельзя, пока не задан пароль.
func (d userData) OAuthLastOnly() bool {
	return len(d.U.OAuthProviders) == 1 && !d.U.HasPassword
}

// RatingsShownMore — показаны ли не все оценки (limit запроса 30).
func (d userData) RatingsShownMore() bool { return d.U.RatingsCount > d.R.Count }

// NotifyText — время дайджеста для сводки: «09:00» или пусто, если выключен.
func (d userData) NotifyText() string {
	if d.U.NotifyHour == nil {
		return ""
	}
	return fmt.Sprintf("%02d:00", *d.U.NotifyHour)
}

// ---------- подписи значений payload (RU, fallback — исходное значение) ----------

// Карты ниже — только отображение: значения из payload остаются стабильными
// id (контракт §6/бэкенд i18n). Неизвестный id показываем как есть, пустой — «—».
var (
	userFactorLabels = map[string]string{
		"pressure_deviation": "атмосферное давление далеко от нормы",
		"pressure_trend":     "резкий перепад давления за последние часы",
		"cold":               "сильный мороз",
		"heat":               "сильная жара",
		"dry_air":            "сухой воздух",
		"humid_air":          "влажный воздух",
		"wind":               "сильный ветер",
		"uv":                 "высокий УФ-индекс",
		"short_daylight":     "короткий световой день",
		"precipitation":      "осадки",
		"air_quality":        "плохое качество воздуха",
		"pm2_5":              "мелкодисперсные частицы (PM2.5)",
		"pollen":             "высокая концентрация пыльцы",
		"geomagnetic_kp":     "геомагнитная буря (индекс Kp)",
		"solar_xray":         "мощная рентгеновская вспышка на Солнце",
		"seismic":            "значительные землетрясения рядом",
		"smoke":              "дым от ближайших пожаров",
	}
	userConfidenceLabels = map[string]string{
		"none":     "нет (модель ещё не обучена)",
		"very_low": "очень низкая (мало личных данных)",
		"low":      "низкая (несколько личных оценок)",
		"medium":   "средняя (личная модель учится)",
		"high":     "высокая (личная модель обучена)",
	}
	userNormLabels = map[string]string{
		"personal": "личная",
		"blended":  "смешанная (личная + климат)",
		"climate":  "климатическая",
		"default":  "по умолчанию (1013 гПа)",
	}
	userMoonLabels = map[string]string{
		"new":             "новолуние",
		"waxing_crescent": "растущий серп",
		"first_quarter":   "первая четверть",
		"waxing_gibbous":  "растущая Луна",
		"full":            "полнолуние",
		"waning_gibbous":  "убывающая Луна",
		"last_quarter":    "последняя четверть",
		"waning_crescent": "убывающий серп",
	}
	userSignLabels = map[string]string{
		"aries": "Овен", "taurus": "Телец", "gemini": "Близнецы", "cancer": "Рак",
		"leo": "Лев", "virgo": "Дева", "libra": "Весы", "scorpio": "Скорпион",
		"sagittarius": "Стрелец", "capricorn": "Козерог", "aquarius": "Водолей", "pisces": "Рыбы",
	}
	userBodyLabels = map[string]string{
		"sun": "Солнце", "moon": "Луна",
		"mercury": "Меркурий", "venus": "Венера", "earth": "Земля", "mars": "Марс",
		"jupiter": "Юпитер", "saturn": "Сатурн", "uranus": "Уран", "neptune": "Нептун", "pluto": "Плутон",
	}
	userAspectLabels = map[string]string{
		"conjunction": "соединение", "sextile": "секстиль", "square": "квадрат",
		"trine": "трин", "opposition": "оппозиция",
	}
	userMethodLabels = map[string]string{
		"index_only":       "только индекс дня",
		"index_shift":      "сдвиг по личной средней",
		"ridge_regression": "гребневая регрессия (Ridge)",
	}
	userKpSourceLabels = map[string]string{
		"persisted": "сохранённое наблюдение",
		"forecast":  "прогноз",
	}
	userPollenLabels = map[string]string{
		"alder":   "ольха",
		"birch":   "берёза",
		"grass":   "злаки",
		"ragweed": "амброзия",
		"day_max": "максимум за день",
	}
	userAqParamLabels = map[string]string{
		"pm25": "PM2.5", "pm10": "PM10", "o3": "O₃",
		"no2": "NO₂", "so2": "SO₂", "co": "CO",
	}
)

// userLabel — подпись по стабильному id; регистр не важен; неизвестное — как есть.
func userLabel(m map[string]string, v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "—"
	}
	if s, ok := m[strings.ToLower(v)]; ok {
		return s
	}
	return v
}

func (d userData) FactorLabel(id string) string    { return userLabel(userFactorLabels, id) }
func (d userData) ConfidenceLabel(v string) string { return userLabel(userConfidenceLabels, v) }
func (d userData) NormLabel(mode string) string    { return userLabel(userNormLabels, mode) }
func (d userData) MoonLabel(phase string) string   { return userLabel(userMoonLabels, phase) }
func (d userData) SignLabel(sign string) string    { return userLabel(userSignLabels, sign) }
func (d userData) BodyLabel(body string) string    { return userLabel(userBodyLabels, body) }
func (d userData) AspectLabel(t string) string     { return userLabel(userAspectLabels, t) }
func (d userData) MethodLabel(m string) string     { return userLabel(userMethodLabels, m) }
func (d userData) KpSourceLabel(s string) string   { return userLabel(userKpSourceLabels, s) }
func (d userData) PollenLabel(k string) string     { return userLabel(userPollenLabels, k) }
func (d userData) AqParamLabel(k string) string    { return userLabel(userAqParamLabels, k) }

// ---------- страница ----------

func (s *Server) user(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	data := userData{
		PageBase: baseOf(r),
		Locales:  []localeOption{{Code: "ru", Label: "Русский"}, {Code: "en", Label: "English"}},
	}
	data.Title = fmt.Sprintf("Пользователь #%d", id)
	if q := r.URL.Query(); q.Get("t") != "" {
		data.NewToken = q.Get("t")
	}
	u, err := s.cli.User(r.Context(), id)
	if err != nil {
		data.FlashErr = "Пользователь недоступен: " + userFormErrText(err)
		data.U.ID = id
		s.render(w, "user", data)
		return
	}
	data.U = u
	data.Loaded = true
	data.OAuth = buildOAuthProviders(u.OAuthProviders)
	data.BackfillMax = 92
	if info, err := s.cli.Info(r.Context()); err == nil && info.BackfillMaxDays > 0 {
		data.BackfillMax = info.BackfillMaxDays
	}

	loc := userLoc(u.Timezone)
	now := time.Now().In(loc)
	data.UserNow = now.Format("02.01.2006 15:04")
	data.UserToday = now.Format("2006-01-02")
	data.UserYesterday = now.AddDate(0, 0, -1).Format("2006-01-02")

	// Условия и прогноз требуют локации: без неё бэкенд отвечает
	// location_required — не показываем это как ошибку, а объясняем в шаблоне.
	if u.LocationSet {
		if c, err := s.cli.Conditions(r.Context(), id); err == nil {
			data.C, data.HasCond = c, true
		} else {
			data.FlashErr += "Условия: " + err.Error() + " "
		}
		if f, err := s.cli.Forecast(r.Context(), id); err == nil {
			data.F = f
		} else {
			data.FlashErr += "Прогноз: " + err.Error() + " "
		}
	}
	if rr, err := s.cli.Ratings(r.Context(), id, 30); err == nil {
		data.R = rr
		values := make([]int, 0, len(rr.Items))
		for i := len(rr.Items) - 1; i >= 0; i-- { // старые слева
			values = append(values, rr.Items[i].Value)
		}
		data.Spark = sparkPoints(values, 240, 48)
	} else {
		data.FlashErr += "Оценки: " + err.Error() + " "
	}
	if h, err := s.cli.History(r.Context(), id, 30); err == nil {
		for _, it := range h.Items {
			hs := histScore{ObservedAt: it.ObservedAt}
			var so scoreOnly
			if json.Unmarshal(it.Conditions, &so) == nil && so.DayIndex != nil {
				sc := so.DayIndex.Score
				hs.Score = &sc
			}
			data.Hist = append(data.Hist, hs)
		}
	} else {
		data.FlashErr += "История: " + err.Error() + " "
	}
	s.render(w, "user", data)
}

// ---------- профиль (PATCH /admin/users/{id}) ----------

// userProfile — POST: частичное редактирование профиля.
//
// Форма профиля всегда отправляет все поля, поэтому пустое значение
// необязательного поля означает очистку (PATCH: null); «не трогать»
// соответствует отсутствию поля и используется для локации, когда оба
// поля пусты (либо для locale, если поле не пришло).
func (s *Server) userProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-profile")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	fail := func(msg string) { redirect(w, r, back, "", msg, nil) }

	// Имя — обязательное, непустое после trim.
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" {
		fail("Укажите имя пользователя — оно не может быть пустым.")
		return
	}
	in := api.PatchUserInput{Name: api.SomeStr(name)}

	// Email: пусто → очистить (null); иначе передаём как есть, проверит бэкенд
	// (email_invalid / email_taken).
	if v := strings.TrimSpace(r.PostFormValue("email")); v == "" {
		in.Email = api.NullStr()
	} else {
		in.Email = api.SomeStr(v)
	}

	// Язык: select ru/en. Пустое поле — не трогать (на случай неполной формы).
	if v := strings.TrimSpace(r.PostFormValue("locale")); v != "" {
		if v != "ru" && v != "en" {
			fail("Неподдерживаемый язык: доступны только ru и en.")
			return
		}
		in.Locale = api.SomeStr(v)
	}

	// Дата рождения: пусто → очистить (null); иначе YYYY-MM-DD, проверит бэкенд
	// (birth_date_invalid, пересчёт sun_sign).
	if v := strings.TrimSpace(r.PostFormValue("birth_date")); v == "" {
		in.BirthDate = api.NullStr()
	} else {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			fail("Некорректная дата рождения: ожидается формат ГГГГ-ММ-ДД.")
			return
		}
		in.BirthDate = api.SomeStr(v)
	}

	// Локация: чекбокс «очистить» → пара null; оба поля заполнены → пара чисел;
	// оба пусты → не трогаем; заполнено только одно → ошибка.
	latS := strings.TrimSpace(r.PostFormValue("latitude"))
	lonS := strings.TrimSpace(r.PostFormValue("longitude"))
	switch {
	case r.PostFormValue("clear_location") != "":
		in.Latitude, in.Longitude = api.NullFloat(), api.NullFloat()
	case latS == "" && lonS == "":
		// не трогаем локацию
	case latS == "" || lonS == "":
		fail("Укажите обе координаты (широту и долготу) или отметьте «Очистить локацию».")
		return
	default:
		lat, err1 := parseCoord(latS)
		lon, err2 := parseCoord(lonS)
		if err1 != nil || err2 != nil {
			fail("Некорректные координаты: широта и долгота должны быть числами.")
			return
		}
		if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			fail("Координаты вне диапазона: широта от −90 до 90, долгота от −180 до 180.")
			return
		}
		in.Latitude, in.Longitude = api.SomeFloat(lat), api.SomeFloat(lon)
	}

	// Час дайджеста: пусто → выключить (null); иначе целое 0..23.
	if v := strings.TrimSpace(r.PostFormValue("notify_hour")); v == "" {
		in.NotifyHour = api.NullInt()
	} else {
		h, err := strconv.Atoi(v)
		if err != nil || h < 0 || h > 23 {
			fail("Час дайджеста должен быть целым числом от 0 до 23 (пусто — выключить дайджест).")
			return
		}
		in.NotifyHour = api.SomeInt(h)
	}

	// Webhook: пусто → очистить (null); иначе проверит бэкенд (webhook_invalid и т.п.).
	if v := strings.TrimSpace(r.PostFormValue("webhook_url")); v == "" {
		in.WebhookURL = api.NullStr()
	} else {
		in.WebhookURL = api.SomeStr(v)
	}

	if _, err := s.cli.PatchUser(r.Context(), id, in); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "profile_saved", "", nil)
}

// parseCoord — число координаты; принимает и запятую как десятичный разделитель.
func parseCoord(v string) (float64, error) {
	v = strings.ReplaceAll(strings.TrimSpace(v), ",", ".")
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("not a finite number")
	}
	return f, nil
}

// ---------- пароль ----------

// userPassword — POST: установить/сменить пароль (без текущего — админ).
func (s *Server) userPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-access")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	fail := func(msg string) { redirect(w, r, back, "", msg, nil) }

	pw := r.PostFormValue("password")
	confirm := r.PostFormValue("password_confirm")
	if pw == "" {
		fail("Введите пароль.")
		return
	}
	if confirm != pw {
		fail("Пароли не совпадают: введите подтверждение ещё раз.")
		return
	}
	// Длина — в байтах UTF-8 (bcrypt: 8..72 байта; кириллица — 2 байта на символ).
	if len(pw) < 8 {
		fail("Пароль слишком короткий: минимум 8 байт (например, 8 латинских символов или 4 кириллических).")
		return
	}
	if len(pw) > 72 {
		fail("Пароль слишком длинный: максимум 72 байта (ограничение bcrypt).")
		return
	}
	if _, err := s.cli.SetPassword(r.Context(), id, pw); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "password_set", "", nil)
}

// ---------- OAuth ----------

// userOAuthUnlink — POST: отвязать OAuth-провайдера от пользователя.
func (s *Server) userOAuthUnlink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-access")
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if !knownOAuthProvider(provider) {
		redirect(w, r, back, "", "Неизвестный OAuth-провайдер: "+provider+".", nil)
		return
	}
	if _, err := s.cli.UnlinkOAuth(r.Context(), id, provider); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "oauth_unlinked", "", nil)
}

// ---------- оценки ----------

// userRatingCreate — POST: добавить/заменить оценку (одна на местный день
// подачи: upsert по rated_on).
func (s *Server) userRatingCreate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-ratings")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	fail := func(msg string) { redirect(w, r, back, "", msg, nil) }

	vs := strings.TrimSpace(r.PostFormValue("value"))
	if vs == "" {
		fail("Укажите оценку — целое число от 0 до 100.")
		return
	}
	val, err := strconv.Atoi(vs)
	if err != nil || val < 0 || val > 100 {
		fail("Оценка должна быть целым числом от 0 до 100.")
		return
	}
	in := api.RatingInput{
		Value: val,
		Note:  strings.TrimSpace(r.PostFormValue("note")),
	}

	// rated_for — необязательный день «за какой день» (YYYY-MM-DD). Пусто —
	// не передаём (бэкенд считает «за сегодня»). Допустимые значения
	// (сегодня/вчера по TZ пользователя) проверит бэкенд → rated_for_invalid.
	if v := strings.TrimSpace(r.PostFormValue("rated_for")); v != "" {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			fail("Дата «за какой день» должна быть в формате ГГГГ-ММ-ДД. Пусто — день из «Дата и время подачи» (по умолчанию сегодня).")
			return
		}
		in.RatedFor = v
	}

	// rated_at — необязательный момент подачи (datetime-local → RFC3339).
	// Пусто — не передаём (бэкенд возьмёт текущее время). Время трактуем
	// в часовом поясе пользователя (скрытое поле tz из формы).
	if v := strings.TrimSpace(r.PostFormValue("rated_at")); v != "" {
		ratedAt, err := parseDatetimeLocal(v, r.PostFormValue("tz"))
		if err != nil {
			fail("Некорректные дата и время оценки: ожидается формат ГГГГ-ММ-ДДTЧЧ:ММ.")
			return
		}
		in.RatedAt = ratedAt
	}

	if _, err := s.cli.CreateRating(r.Context(), id, in); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "rating_saved", "", nil)
}

// userRatingDelete — POST: удалить оценку по id.
func (s *Server) userRatingDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-ratings")
	rid, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil || rid <= 0 {
		http.Error(w, "invalid rating id", http.StatusBadRequest)
		return
	}
	if err := s.cli.DeleteRating(r.Context(), id, rid); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "rating_deleted", "", nil)
}

// parseDatetimeLocal — значение <input type="datetime-local"> (YYYY-MM-DDTHH:MM
// или с секундами) → RFC3339 в часовом поясе пользователя (tz; при
// неизвестном/пустом поясе — UTC, как считает бэкенд).
func parseDatetimeLocal(v, tz string) (string, error) {
	loc := userLoc(tz)
	for _, layout := range []string{
		"2006-01-02T15:04",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04:05.000",
		time.RFC3339,
	} {
		var (
			t   time.Time
			err error
		)
		if layout == time.RFC3339 {
			t, err = time.Parse(layout, v)
		} else {
			t, err = time.ParseInLocation(layout, v, loc)
		}
		if err == nil {
			return t.Format(time.RFC3339), nil
		}
	}
	return "", fmt.Errorf("invalid datetime %q", v)
}

// userLoc — часовой пояс пользователя; неизвестный/пустой → UTC (как на бэкенде).
func userLoc(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// ---------- существующие действия ----------

// userBackfill — POST: дозаполнение истории (days; 1..backfill_max_days,
// по умолчанию 92; лимит из /admin/info, если эндпоинт доступен).
func (s *Server) userBackfill(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-service")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	maxDays := 92
	if info, ierr := s.cli.Info(r.Context()); ierr == nil && info.BackfillMaxDays > 0 {
		maxDays = info.BackfillMaxDays
	}
	days, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("days")))
	if err != nil || days < 1 || days > maxDays {
		redirect(w, r, back, "", fmt.Sprintf("Число дней для дозаполнения должно быть от 1 до %d.", maxDays), nil)
		return
	}
	br, err := s.cli.Backfill(r.Context(), id, days)
	if err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	msg := fmt.Sprintf("Дозаполнено дней: %d из %d.", br.Written, br.Days)
	if br.AqPartial {
		msg += " Данные о воздухе (AQ) доступны частично."
	}
	redirect(w, r, back, "backfill", "", url.Values{"ft": {msg}})
}

// userSnapshot — POST: принудительный снапшот.
func (s *Server) userSnapshot(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-service")
	if _, err := s.cli.SnapshotUser(r.Context(), id); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "snapshot", "", nil)
}

// userNotify — POST: быстрая форма дайджеста (час и/или вебхук; пусто = выключить).
// Основная форма настроек дайджеста — в профиле (PATCH); эта сохраняет
// совместимость с прежним маршрутом и именами полей hour/webhook_url.
func (s *Server) userNotify(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	back := userPath(id, "panel-service")
	in := api.NotifyInput{}
	msg := "notify"
	if v := strings.TrimSpace(r.PostFormValue("hour")); v != "" {
		hour, err := strconv.Atoi(v)
		if err != nil || hour < 0 || hour > 23 {
			redirect(w, r, back, "", "Час дайджеста должен быть целым числом от 0 до 23 или пустым.", nil)
			return
		}
		in.Hour = &hour
	}
	if v := strings.TrimSpace(r.PostFormValue("webhook_url")); v != "" {
		pu, perr := url.Parse(v)
		if perr != nil || pu.Host == "" || (pu.Scheme != "http" && pu.Scheme != "https") {
			redirect(w, r, back, "", "Некорректный webhook URL: нужен адрес http:// или https:// с доменом.", nil)
			return
		}
		in.WebhookURL = &v
	}
	// Быстрая форма всегда отправляет оба поля: пустое поле webhook означает
	// очистку, поэтому включение часа без адреса оставило бы дайджест без
	// доставки (как webhook_required в PATCH профиля).
	if in.Hour != nil && in.WebhookURL == nil {
		redirect(w, r, back, "", "Для дайджеста нужен webhook URL: укажите его или очистите час дайджеста.", nil)
		return
	}
	if _, err := s.cli.SetNotify(r.Context(), id, in); err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	if in.Hour == nil && in.WebhookURL == nil {
		msg = "notify_off"
	}
	redirect(w, r, back, msg, "", nil)
}

// userResetToken — POST: перевыпуск токена; новый показываем один раз.
func (s *Server) userResetToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := userPath(id, "panel-service")
	tr, err := s.cli.ResetToken(r.Context(), id)
	if err != nil {
		redirect(w, r, back, "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, back, "token", "", url.Values{"t": {tr.APIToken}})
}

// userDelete — POST: удаление с каскадом.
func (s *Server) userDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.cli.DeleteUser(r.Context(), id); err != nil {
		redirect(w, r, userPath(id, "panel-service"), "", userFormErrText(err), nil)
		return
	}
	redirect(w, r, "/users", "deleted", "", nil)
}

// userPath — канонический URL карточки пользователя с необязательным якорем
// на вкладку (frag: "panel-profile", "panel-access", …).
func userPath(id int64, frag string) string {
	p := fmt.Sprintf("/users/%d", id)
	if frag != "" {
		return p + "#" + frag
	}
	return p
}

// userFormErrText — понятный русский текст ошибки бэкенда для flash-сообщения
// карточки пользователя. Неизвестные коды/транспортные ошибки показываются
// как есть (err.Error()), чтобы не терять диагностику.
func userFormErrText(err error) string {
	if err == nil {
		return ""
	}
	switch api.CodeOf(err) {
	case "name_required":
		return "Укажите имя пользователя — оно не может быть пустым."
	case "email_invalid":
		return "Некорректный email: проверьте адрес (пример: name@example.com)."
	case "email_taken":
		return "Этот email уже занят другим пользователем — укажите другой."
	case "email_required":
		return "Для входа по паролю нужен email: укажите его вместе с паролем."
	case "invalid_coords":
		return "Некорректные координаты: широта от −90 до 90, долгота от −180 до 180; укажите обе координаты или очистите локацию."
	case "locale_invalid":
		return "Неподдерживаемый язык: доступны только ru и en."
	case "birth_date_invalid":
		return "Некорректная дата рождения: ожидается формат ГГГГ-ММ-ДД (например, 1990-05-01)."
	case "hour_range", "notify_hour_invalid":
		return "Час дайджеста должен быть целым числом от 0 до 23 (пусто — выключить дайджест)."
	case "webhook_invalid", "webhook_url_invalid":
		return "Некорректный webhook URL: нужен адрес http:// или https:// с доменом."
	case "webhook_required":
		return "Для дайджеста нужен webhook URL: укажите его или очистите час дайджеста."
	case "password_required":
		return "Введите пароль."
	case "password_too_short":
		return "Пароль слишком короткий: минимум 8 байт (например, 8 латинских символов или 4 кириллических)."
	case "password_too_long":
		return "Пароль слишком длинный: максимум 72 байта (ограничение bcrypt)."
	case "oauth_not_linked":
		return "Этот способ входа не привязан к пользователю — отвязывать нечего."
	case "oauth_unlink_last_method":
		return "Нельзя отвязать последний способ входа: сначала установите пароль, затем отвязывайте провайдера."
	case "oauth_provider_unknown":
		return "Неизвестный OAuth-провайдер: доступны yandex, vk и google."
	case "value_range":
		return "Оценка должна быть целым числом от 0 до 100."
	case "rated_for_invalid":
		return "Дата «за какой день» некорректна: допустимы только сегодня или вчера по часовому поясу пользователя."
	case "rated_at_invalid":
		return "Некорректные дата и время оценки: ожидается формат ГГГГ-ММ-ДДTЧЧ:ММ."
	case "rating_not_found":
		return "Оценка не найдена — возможно, она уже удалена. Обновите страницу."
	case "location_required":
		return "У пользователя не задана локация — сначала укажите координаты в профиле."
	case "days_range":
		return "Число дней для дозаполнения вне допустимого диапазона (1–92)."
	case "user_not_found":
		return "Пользователь не найден — возможно, он уже удалён."
	case "invalid_id":
		return "Некорректный идентификатор."
	case "invalid_json":
		return "Некорректный запрос к API."
	case "rate_limited":
		return "Слишком много запросов к API — подождите пару секунд и повторите."
	case "internal":
		return "Внутренняя ошибка бэкенда. Попробуйте ещё раз."
	default:
		return err.Error()
	}

}
