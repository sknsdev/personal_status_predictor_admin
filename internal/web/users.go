package web

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"psp_admin/internal/api"
)

// registerUsers — маршруты секции «Пользователи»: список (GET /users)
// и создание (POST /users). Действия по конкретному пользователю
// (snapshot, backfill, reset token, delete) живут в user.go
// (POST /users/{id}/...), но кнопки быстрых действий есть и в списке.
func (s *Server) registerUsers(mux *http.ServeMux) {
	mux.HandleFunc("GET /users", s.users)
	mux.HandleFunc("POST /users", s.userCreate)
}

// ---------- Параметры списка ----------

const (
	usersFilterAll        = "all"
	usersFilterRated      = "rated"
	usersFilterNoLocation = "no_location"
	usersFilterNoPassword = "no_password"
	usersFilterOAuth      = "oauth"

	usersSortID           = "id"
	usersSortName         = "name"
	usersSortRatings      = "ratings"
	usersSortLastActivity = "last_activity"
)

// usersFilterOrder — доступные фильтры и их подписи (порядок чипов).
var usersFilterOrder = []struct{ Key, Label string }{
	{usersFilterAll, "Все"},
	{usersFilterRated, "С оценками"},
	{usersFilterNoLocation, "Без локации"},
	{usersFilterNoPassword, "Без пароля"},
	{usersFilterOAuth, "С OAuth"},
}

// usersSortOrder — доступные сортировки и их подписи.
var usersSortOrder = []struct{ Key, Label string }{
	{usersSortID, "По ID"},
	{usersSortName, "По имени"},
	{usersSortRatings, "По оценкам"},
	{usersSortLastActivity, "По активности"},
}

// usersLocales — локали, предлагаемые в форме создания; сервер принимает
// только ru/en (как PATCH профиля в user.go).
var usersLocales = []struct{ Key, Label string }{
	{"ru", "Русский (ru)"},
	{"en", "English (en)"},
}

// ---------- Модель представления ----------

// usersRow — строка списка: пользователь с агрегатами и вычисленной
// последней активностью (max из наблюдений и оценок).
type usersRow struct {
	api.UserStat
	LastActivity *time.Time
}

// usersOption — опция/ссылка фильтра или сортировки.
type usersOption struct {
	Key    string
	Label  string
	Count  int
	Active bool
	URL    string
}

// usersSortLink — ссылка в заголовке сортируемой колонки.
type usersSortLink struct {
	URL       string
	Active    bool
	Indicator string // ↑ / ↓ у активной сортировки (декоративный, aria-hidden)
	AriaSort  string // "ascending" | "descending" для th[aria-sort]
	Title     string
}

// createUserForm — значения формы создания (сохраняются при ошибке;
// пароль обратно не возвращаем — его нужно ввести заново).
type createUserForm struct {
	Name      string
	Email     string
	Password  string
	Latitude  string
	Longitude string
	Locale    string
	BirthDate string
}

type usersData struct {
	PageBase
	Items   []usersRow
	Total   int // всего пользователей на бэкенде
	Matched int // после поиска и фильтра
	ListErr string

	Q      string
	Filter string
	Sort   string
	Dir    string // "" = порядок по умолчанию для выбранной сортировки

	Filters     []usersOption
	SortOptions []usersOption
	DirOptions  []usersOption
	Locales     []usersOption
	SortLinks   map[string]usersSortLink

	HasQuery          bool
	ResetURL          string
	ActiveFilterLabel string
	ActiveSortLabel   string

	Form         createUserForm
	FormErr      string
	FormErrField string // "name" | "email" | "password" | "coords" | "birth_date" | "locale" | ""
}

func normalizeUsersFilter(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case usersFilterRated:
		return usersFilterRated
	case usersFilterNoLocation:
		return usersFilterNoLocation
	case usersFilterNoPassword:
		return usersFilterNoPassword
	case usersFilterOAuth:
		return usersFilterOAuth
	default:
		return usersFilterAll
	}
}

func normalizeUsersSort(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case usersSortName:
		return usersSortName
	case usersSortRatings:
		return usersSortRatings
	case usersSortLastActivity:
		return usersSortLastActivity
	default:
		return usersSortID
	}
}

// defaultUsersDir — разумный порядок по умолчанию: ID и имя по возрастанию,
// оценки и активность — по убыванию (сначала самые «свежие»/активные).
func defaultUsersDir(sortKey string) string {
	if sortKey == usersSortRatings || sortKey == usersSortLastActivity {
		return "desc"
	}
	return "asc"
}

// normalizeUsersDir — "" означает «по умолчанию»; явный порядок, совпадающий
// с умолчанием, тоже схлопываем в "", чтобы URL был каноническим.
func normalizeUsersDir(v, sortKey string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v != "asc" && v != "desc" {
		return ""
	}
	if v == defaultUsersDir(sortKey) {
		return ""
	}
	return v
}

func effectiveUsersDir(dir, sortKey string) string {
	if dir == "asc" || dir == "desc" {
		return dir
	}
	return defaultUsersDir(sortKey)
}

// ---------- Поиск, фильтр, сортировка (на сервере) ----------

// matchUsersQ — поиск по имени, email и ID без учёта регистра.
// Для ID допускается префикс «#» (как в интерфейсе: «#10»).
func matchUsersQ(u api.UserStat, q string) bool {
	if q == "" {
		return true
	}
	lq := strings.ToLower(q)
	if strings.Contains(strings.ToLower(u.Name), lq) {
		return true
	}
	if u.Email != nil && strings.Contains(strings.ToLower(*u.Email), lq) {
		return true
	}
	idq := strings.TrimPrefix(lq, "#")
	return idq != "" && strings.Contains(strconv.FormatInt(u.ID, 10), idq)
}

func matchUsersFilter(u api.UserStat, filter string) bool {
	switch filter {
	case usersFilterRated:
		return u.RatingsCount > 0
	case usersFilterNoLocation:
		return !u.LocationSet
	case usersFilterNoPassword:
		return !u.HasPassword
	case usersFilterOAuth:
		return len(u.OAuthProviders) > 0
	default:
		return true
	}
}

// lastActivity — последняя известная активность: самый свежий из
// last_observation_at и last_rating_at (nil, если активности нет).
func lastActivity(u api.UserStat) *time.Time {
	t := u.LastObsAt
	if u.LastRatingAt != nil && (t == nil || u.LastRatingAt.After(*t)) {
		t = u.LastRatingAt
	}
	return t
}

// sortUsersRows — сортировка строк; nil-активность всегда в конце,
// при равенстве — по ID по возрастанию (детерминированный порядок).
func sortUsersRows(rows []usersRow, sortKey, dir string) {
	asc := dir == "asc"
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch sortKey {
		case usersSortName:
			an := strings.ToLower(strings.TrimSpace(a.Name))
			bn := strings.ToLower(strings.TrimSpace(b.Name))
			if an != bn {
				if asc {
					return an < bn
				}
				return an > bn
			}
		case usersSortRatings:
			if a.RatingsCount != b.RatingsCount {
				if asc {
					return a.RatingsCount < b.RatingsCount
				}
				return a.RatingsCount > b.RatingsCount
			}
		case usersSortLastActivity:
			at, bt := a.LastActivity, b.LastActivity
			if at != nil || bt != nil {
				switch {
				case at == nil:
					return false // пустая активность — в конец
				case bt == nil:
					return true
				case !at.Equal(*bt):
					if asc {
						return at.Before(*bt)
					}
					return at.After(*bt)
				}
			}
		default: // usersSortID
			if a.ID != b.ID {
				if asc {
					return a.ID < b.ID
				}
				return a.ID > b.ID
			}
		}
		return a.ID < b.ID
	})
}

// buildUsersRows — поиск → фильтр → сортировка над полным списком.
// Возвращает q-отфильтрованные строки (для счётчиков фасетов) и итоговые.
func buildUsersRows(all []api.UserStat, q, filter, sortKey, dir string) (searched, rows []usersRow) {
	searched = make([]usersRow, 0, len(all))
	for _, u := range all {
		if matchUsersQ(u, q) {
			searched = append(searched, usersRow{UserStat: u, LastActivity: lastActivity(u)})
		}
	}
	rows = make([]usersRow, 0, len(searched))
	for _, r := range searched {
		if matchUsersFilter(r.UserStat, filter) {
			rows = append(rows, r)
		}
	}
	sortUsersRows(rows, sortKey, dir)
	return searched, rows
}

// ---------- Построение URL ----------

// ListURL собирает канонический адрес /users с переданными параметрами
// (дефолтные значения опускаются). Используется и в форме, и в ссылках.
func (d usersData) ListURL(q, filter, sortKey, dir string) string {
	if sortKey == "" {
		sortKey = usersSortID
	}
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if filter != "" && filter != usersFilterAll {
		v.Set("filter", filter)
	}
	eff := effectiveUsersDir(dir, sortKey)
	if sortKey != usersSortID || eff != "asc" {
		v.Set("sort", sortKey)
		if eff != defaultUsersDir(sortKey) {
			v.Set("dir", eff)
		}
	}
	if enc := v.Encode(); enc != "" {
		return "/users?" + enc
	}
	return "/users"
}

// ---------- GET /users ----------

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	form := createUserForm{Locale: "ru"}
	s.usersPage(w, r, form, "", "")
}

// usersPage — общий рендер списка: используется GET /users и повторным
// рендером формы создания при ошибке (с сохранением введённых значений).
func (s *Server) usersPage(w http.ResponseWriter, r *http.Request, form createUserForm, formErr, formErrField string) {
	q := r.URL.Query()
	data := usersData{
		PageBase:     baseOf(r),
		Q:            strings.TrimSpace(q.Get("q")),
		Filter:       normalizeUsersFilter(q.Get("filter")),
		Sort:         normalizeUsersSort(q.Get("sort")),
		Form:         form,
		FormErr:      formErr,
		FormErrField: formErrField,
	}
	data.Title = "Пользователи"
	if data.Form.Locale == "" {
		data.Form.Locale = "ru"
	}
	data.Dir = normalizeUsersDir(q.Get("dir"), data.Sort)

	// Список. Ошибка бэкенда не ломает страницу: показываем error state
	// и оставляем доступной форму создания.
	ul, err := s.cli.Users(r.Context())
	if err != nil {
		data.ListErr = "Не удалось получить список пользователей: " + err.Error()
	} else {
		all := ul.Items
		data.Total = len(all)
		searched, rows := buildUsersRows(all, data.Q, data.Filter, data.Sort, effectiveUsersDir(data.Dir, data.Sort))
		data.Items = rows
		data.Matched = len(rows)

		// Счётчики фасетов — по множеству после поиска (до фильтра),
		// чтобы было видно, сколько пользователей даст каждый фильтр.
		for _, f := range usersFilterOrder {
			n := 0
			for _, r := range searched {
				if matchUsersFilter(r.UserStat, f.Key) {
					n++
				}
			}
			data.Filters = append(data.Filters, usersOption{
				Key:    f.Key,
				Label:  f.Label,
				Count:  n,
				Active: f.Key == data.Filter,
				URL:    data.ListURL(data.Q, f.Key, data.Sort, data.Dir),
			})
		}
		for _, f := range usersFilterOrder {
			if f.Key == data.Filter {
				data.ActiveFilterLabel = f.Label
				break
			}
		}
	}
	if data.Filters == nil {
		// При ошибке списка чипы всё равно рисуем (без счётчиков),
		// чтобы фильтры оставались доступными для повтора.
		for _, f := range usersFilterOrder {
			data.Filters = append(data.Filters, usersOption{
				Key:    f.Key,
				Label:  f.Label,
				Active: f.Key == data.Filter,
				URL:    data.ListURL(data.Q, f.Key, data.Sort, data.Dir),
			})
		}
	}

	// Опции селектов формы фильтров.
	for _, so := range usersSortOrder {
		data.SortOptions = append(data.SortOptions, usersOption{
			Key:    so.Key,
			Label:  so.Label,
			Active: so.Key == data.Sort,
		})
		if so.Key == data.Sort {
			data.ActiveSortLabel = so.Label
		}
	}
	data.DirOptions = []usersOption{
		{Key: "", Label: "По умолчанию", Active: data.Dir == ""},
		{Key: "asc", Label: "По возрастанию", Active: data.Dir == "asc"},
		{Key: "desc", Label: "По убыванию", Active: data.Dir == "desc"},
	}
	for _, l := range usersLocales {
		data.Locales = append(data.Locales, usersOption{
			Key:    l.Key,
			Label:  l.Label,
			Active: l.Key == data.Form.Locale,
		})
	}

	// Ссылки сортировки в заголовках колонок: клик по активной колонке
	// переворачивает порядок, по другой — включает её с порядком по умолчанию.
	effDir := effectiveUsersDir(data.Dir, data.Sort)
	sortLink := func(key, title string) usersSortLink {
		next := defaultUsersDir(key)
		if data.Sort == key {
			if effDir == "asc" {
				next = "desc"
			} else {
				next = "asc"
			}
		}
		link := usersSortLink{
			URL:    data.ListURL(data.Q, data.Filter, key, next),
			Active: data.Sort == key,
			Title:  title,
		}
		if data.Sort == key {
			if effDir == "asc" {
				link.Indicator = "↑"
				link.AriaSort = "ascending"
			} else {
				link.Indicator = "↓"
				link.AriaSort = "descending"
			}
		}
		return link
	}
	data.SortLinks = map[string]usersSortLink{
		usersSortID:           sortLink(usersSortID, "Сортировать по ID"),
		usersSortName:         sortLink(usersSortName, "Сортировать по имени"),
		usersSortRatings:      sortLink(usersSortRatings, "Сортировать по числу оценок"),
		usersSortLastActivity: sortLink(usersSortLastActivity, "Сортировать по последней активности"),
	}

	data.ResetURL = data.ListURL("", usersFilterAll, usersSortID, "")
	data.HasQuery = data.Q != "" || data.Filter != usersFilterAll || data.Sort != usersSortID || data.Dir != ""

	s.render(w, "users", data)
}

// ---------- POST /users — создание пользователя ----------

func (s *Server) userCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	form := createUserForm{
		Name:      strings.TrimSpace(r.PostFormValue("name")),
		Email:     strings.TrimSpace(r.PostFormValue("email")),
		Password:  r.PostFormValue("password"),
		Latitude:  strings.TrimSpace(r.PostFormValue("latitude")),
		Longitude: strings.TrimSpace(r.PostFormValue("longitude")),
		Locale:    strings.TrimSpace(r.PostFormValue("locale")),
		BirthDate: strings.TrimSpace(r.PostFormValue("birth_date")),
	}
	if form.Locale == "" {
		form.Locale = "ru"
	}

	in, msg, field := buildCreateUserInput(form)
	if msg != "" {
		s.usersPage(w, r, form, msg, field)
		return
	}
	u, err := s.cli.CreateUser(r.Context(), in)
	if err != nil {
		s.usersPage(w, r, form, userErrText(err, "Не удалось создать пользователя"), userErrField(api.CodeOf(err)))
		return
	}

	// Успех: карточка пользователя; новый API-токен показываем один раз
	// (user.go читает ?t=, baseOf — flash-код ?m=user_created).
	back := "/users/" + strconv.FormatInt(u.ID, 10)
	if u.APIToken != "" {
		back += "?t=" + url.QueryEscape(u.APIToken)
	}
	redirect(w, r, back, "user_created", "", nil)
}

// buildCreateUserInput — серверная валидация до вызова API и сборка тела.
// Возвращает текст ошибки для пользователя ("") и поле/группу полей, к
// которым она относится (для aria-invalid и подсветки), либо готовый input.
// Правила — docs/admin-upgrade-contract.md §1.2:
//   - name обязателен;
//   - email и password — только парой (email без пароля → password_required,
//     пароль без email → email_required);
//   - пароль 8..72 байта UTF-8 (как bcrypt в бэкенде);
//   - координаты — только парой, lat ∈ [-90,90], lon ∈ [-180,180];
//   - birth_date — YYYY-MM-DD;
//   - locale — только ru или en (пусто → ru), как в PATCH профиля (user.go):
//     бэкенд неизвестную локаль не отклоняет, а нормализует, поэтому
//     проверяем здесь, чтобы create и profile вели себя одинаково.
func buildCreateUserInput(f createUserForm) (api.CreateUserInput, string, string) {
	in := api.CreateUserInput{
		Name:      strings.TrimSpace(f.Name),
		Email:     strings.TrimSpace(f.Email),
		Password:  f.Password,
		Locale:    strings.TrimSpace(f.Locale),
		BirthDate: strings.TrimSpace(f.BirthDate),
	}
	if in.Name == "" {
		return in, "Укажите имя пользователя — это обязательное поле.", "name"
	}
	hasEmail, hasPass := in.Email != "", in.Password != ""
	switch {
	case hasEmail && !hasPass:
		return in, "Указан email без пароля. Добавьте пароль (от 8 байт) или очистите email: вход по одному email без пароля невозможен.", "email"
	case hasPass && !hasEmail:
		return in, "Указан пароль без email. Добавьте email или очистите пароль: пароль задаётся только вместе с email.", "password"
	case hasPass:
		if len(in.Password) < 8 {
			return in, "Пароль слишком короткий: нужно минимум 8 байт (например, 8 латинских или 4 кириллических символа).", "password"
		}
		if len(in.Password) > 72 {
			return in, "Пароль слишком длинный: максимум 72 байта.", "password"
		}
	}

	latS, lonS := strings.TrimSpace(f.Latitude), strings.TrimSpace(f.Longitude)
	if (latS == "") != (lonS == "") {
		return in, "Укажите обе координаты — широту и долготу — или оставьте обе пустыми.", "coords"
	}
	if latS != "" {
		lat, errLat := strconv.ParseFloat(strings.ReplaceAll(latS, ",", "."), 64)
		lon, errLon := strconv.ParseFloat(strings.ReplaceAll(lonS, ",", "."), 64)
		if errLat != nil || errLon != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return in, "Некорректные координаты: широта должна быть от −90 до 90, долгота — от −180 до 180.", "coords"
		}
		in.Latitude, in.Longitude = &lat, &lon
	}

	if in.BirthDate != "" {
		if _, err := time.Parse("2006-01-02", in.BirthDate); err != nil {
			return in, "Дата рождения должна быть в формате ГГГГ-ММ-ДД (например, 1990-05-01).", "birth_date"
		}
	}
	if in.Locale == "" {
		in.Locale = "ru"
	}
	if in.Locale != "ru" && in.Locale != "en" {
		return in, "Неподдерживаемый язык: доступны только ru и en.", "locale"
	}
	return in, "", ""
}

// userErrField — к какому полю формы относится код ошибки admin-API
// (для aria-invalid; "" — общая ошибка формы).
func userErrField(code string) string {
	switch code {
	case "name_required":
		return "name"
	case "email_required", "email_invalid", "email_taken":
		return "email"
	case "password_required", "password_too_short", "password_too_long":
		return "password"
	case "invalid_coords":
		return "coords"
	case "birth_date_invalid":
		return "birth_date"
	case "locale_invalid":
		return "locale"
	}
	return ""
}

// userErrByCode — понятные пользователю тексты ошибок admin-API.
var userErrByCode = map[string]string{
	"name_required":      "Укажите имя пользователя — это обязательное поле.",
	"email_required":     "Укажите email вместе с паролем или очистите пароль.",
	"password_required":  "Укажите пароль вместе с email или очистите email: вход по одному email без пароля невозможен.",
	"email_invalid":      "Некорректный email — проверьте адрес (например, name@example.com).",
	"email_taken":        "Этот email уже зарегистрирован другим пользователем. Укажите другой email или оставьте поле пустым.",
	"password_too_short": "Пароль слишком короткий: нужно минимум 8 байт (например, 8 латинских или 4 кириллических символа).",
	"password_too_long":  "Пароль слишком длинный: максимум 72 байта.",
	"invalid_coords":     "Некорректные координаты: широта должна быть от −90 до 90, долгота — от −180 до 180, и только парой.",
	"birth_date_invalid": "Дата рождения должна быть в формате ГГГГ-ММ-ДД (например, 1990-05-01).",
	"locale_invalid":     "Неподдерживаемый язык: доступны только ru и en.",
	"internal":           "Внутренняя ошибка сервера. Попробуйте ещё раз чуть позже.",
}

// userErrText — текст ошибки для формы: известные коды переводим в понятные
// подсказки, неизвестные — показываем с префиксом и текстом бэкенда.
func userErrText(err error, fallbackPrefix string) string {
	if err == nil {
		return ""
	}
	if msg, ok := userErrByCode[api.CodeOf(err)]; ok {
		return msg
	}
	if fallbackPrefix == "" {
		fallbackPrefix = "Ошибка"
	}
	return fallbackPrefix + ": " + err.Error()
}
