// Package web — HTTP-слой админки: страницы и действия.
//
// Все запросы к бэкенду идут через internal/api c PSP_ADMIN_TOKEN
// на сервере; браузер общается только с админкой и токена не видит.
// Доступ к панели — за логином: сессия в подписной HttpOnly-cookie
// (внутренний Store), перебор пароля блокируется по IP.
// Действия (POST) заканчиваются редиректом с flash-сообщением
// в query-параметрах (?m=код, ?e=текст ошибки).
package web

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"psp_admin/internal/api"
	"psp_admin/internal/auth"
)

//go:embed templates/*.html static/style.css
var files embed.FS

const (
	sessionCookie = "psp_admin"
	sessionTTL    = 12 * time.Hour
)

// Server — админский веб-сервер.
type Server struct {
	cli      *api.Client
	password string
	sessions *auth.Store
	pages    map[string]*template.Template
}

// PageBase — общие поля данных страниц (flash, ошибки, токен).
type PageBase struct {
	Title    string
	Flash    string
	FlashErr string
	NewToken string
}

// New — парсинг шаблонов и сборка сервера; password — пароль входа.
func New(cli *api.Client, password string) (*Server, error) {
	funcs := template.FuncMap{
		"f1":     func(v float64) string { return fmt.Sprintf("%.1f", v) },
		"f2":     func(v float64) string { return fmt.Sprintf("%.2f", v) },
		"f0":     func(v float64) string { return fmt.Sprintf("%.0f", v) },
		"signed": func(v float64) string { return fmt.Sprintf("%+.1f", v) },
		"pint": func(p *int) string {
			if p == nil {
				return "—"
			}
			return fmt.Sprintf("%d:00", *p)
		},
		"phour": func(p *int) string {
			if p == nil {
				return ""
			}
			return fmt.Sprintf("%d", *p)
		},
		"pstr": func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		},
		"dt": func(t time.Time) string {
			return t.Local().Format("02.01.06 15:04")
		},
		"dtp": func(p *time.Time) string {
			if p == nil {
				return "—"
			}
			return p.Local().Format("02.01.06 15:04")
		},
		"dur": func(secs float64) string {
			d := time.Duration(secs) * time.Second
			return fmt.Sprintf("%d ч %02d м", int(d.Hours()), int(d.Minutes())%60)
		},
		"secs": api.FormatSeconds,
	}
	base, err := template.New("layout.html").Funcs(funcs).ParseFS(files, "templates/layout.html")
	if err != nil {
		return nil, err
	}
	s := &Server{cli: cli, password: password, sessions: auth.NewStore(sessionTTL), pages: map[string]*template.Template{}}
	for _, name := range []string{"dashboard", "users", "user", "system", "login"} {
		// Clone() обязателен: ParseFS мутирует получатель, без клона
		// все страницы перезаписали бы общее определение "content".
		clone, err := template.Must(base.Clone()).ParseFS(files, "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", name, err)
		}
		s.pages[name] = clone
	}
	return s, nil
}

// Routes — маршрутизатор админки. Всё, кроме /login и /static,
// требует активную сессию; POST-действия дополнительно проходят
// проверку Origin (дешёвый CSRF-щит поверх SameSite=Lax cookie).
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.dashboard)
	mux.HandleFunc("GET /users", s.users)
	mux.HandleFunc("GET /users/{id}", s.user)
	mux.HandleFunc("POST /users/{id}/backfill", s.userBackfill)
	mux.HandleFunc("POST /users/{id}/snapshot", s.userSnapshot)
	mux.HandleFunc("POST /users/{id}/notify", s.userNotify)
	mux.HandleFunc("POST /users/{id}/token", s.userResetToken)
	mux.HandleFunc("POST /users/{id}/delete", s.userDelete)
	mux.HandleFunc("GET /system", s.system)
	mux.HandleFunc("POST /system/snapshot", s.sysSnapshot)
	mux.HandleFunc("POST /system/prune", s.sysPrune)
	mux.HandleFunc("POST /logout", s.logout)
	mux.Handle("GET /static/", http.FileServer(http.FS(files)))
	protected := originMW(s.authMW(mux))

	login := http.NewServeMux()
	login.HandleFunc("GET /login", s.loginGET)
	login.HandleFunc("POST /login", s.loginPOST)

	root := http.NewServeMux()
	root.Handle("/login", login)
	root.Handle("/static/", http.FileServer(http.FS(files)))
	root.Handle("/", protected)
	return logMW(root)
}

// authMW — пропускает только запросы с живой сессией.
func (s *Server) authMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil && s.sessions.Valid(c.Value) {
			next.ServeHTTP(w, r)
			return
		}
		back := r.URL.Path
		if r.URL.RawQuery != "" {
			back += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, "/login?next="+url.QueryEscape(back), http.StatusSeeOther)
	})
}

// originMW — CSRF-щит: если браузер прислал Origin, его хост должен
// совпадать с хостом запроса (иначе POST подделан с чужой страницы).
func originMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					http.Error(w, "cross-origin POST rejected", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// loginData — страница входа.
type loginData struct {
	PageBase
	Next string
}

func (s *Server) loginGET(w http.ResponseWriter, r *http.Request) {
	data := loginData{PageBase: baseOf(r), Next: safeNext(r)}
	data.Title = "Вход"
	if c, err := r.Cookie(sessionCookie); err == nil && s.sessions.Valid(c.Value) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, "login", data)
}

func (s *Server) loginPOST(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	next := safeNext(r)
	if locked, wait := s.sessions.Locked(ip); locked {
		log.Printf("login: ip %s locked, retry in %s", ip, wait)
		http.Redirect(w, r, "/login?e="+url.QueryEscape(fmt.Sprintf("Слишком много попыток. Подождите %s.", wait)), http.StatusSeeOther)
		return
	}
	if !auth.EqualPassword(r.PostFormValue("password"), s.password) {
		s.sessions.Fail(ip)
		time.Sleep(600 * time.Millisecond) // одинаково медленно для всех промахов
		http.Redirect(w, r, "/login?e="+url.QueryEscape("Неверный пароль.")+"&next="+url.QueryEscape(next), http.StatusSeeOther)
		return
	}
	s.sessions.Reset(ip)
	s.setSessionCookie(w, r, s.sessions.Create())
	log.Printf("login: ok from %s", ip)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// logout — завершение сессии.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.Delete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// setSessionCookie — HttpOnly + SameSite=Lax; Secure за обратным прокси
// (X-Forwarded-Proto=https) или при прямом TLS.
func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, id string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   int(sessionTTL / time.Second),
	})
}

// safeNext — адрес для возврата после входа: только локальные пути,
// чтобы login нельзя было использовать как open redirect.
func safeNext(r *http.Request) string {
	n := r.FormValue("next")
	if n == "" || !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") {
		return "/"
	}
	if len(n) > 512 {
		return "/"
	}
	return n
}

// clientIP — IP для счётчика промахов (за прокси доверяем X-Forwarded-For
// только если он есть; иначе RemoteAddr).
func clientIP(r *http.Request) string {
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		if host, _, err := net.SplitHostPort(strings.TrimSpace(strings.Split(xf, ",")[0])); err == nil {
			return host
		}
		return strings.TrimSpace(strings.Split(xf, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

// ---------- Вспомогательные ----------

// flashText — коды flash-сообщений (?m=...).
var flashText = map[string]string{
	"backfill":     "История дозаполнена.",
	"snapshot":     "Снапшот условий записан.",
	"notify":       "Настройки дайджеста сохранены.",
	"notify_off":   "Дайджест выключен.",
	"deleted":      "Пользователь удалён.",
	"token":        "API-токен перевыпущен.",
	"snapshot_all": "Проход снапшотера выполнен.",
	"prune":        "Устаревшие снапшоты удалены.",
}

func baseOf(r *http.Request) PageBase {
	q := r.URL.Query()
	if ft := q.Get("ft"); ft != "" {
		return PageBase{Flash: ft}
	}
	pb := PageBase{Flash: flashText[q.Get("m")], FlashErr: q.Get("e")}
	if pb.Flash == "" && q.Get("m") != "" {
		pb.Flash = "Готово."
	}
	return pb
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	t, ok := s.pages[name]
	if !ok {
		http.Error(w, "no template "+name, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "layout.html", data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// redirect — 303 See Other с flash-параметрами.
func redirect(w http.ResponseWriter, r *http.Request, back, msg, errText string, extra url.Values) {
	v := url.Values{}
	if msg != "" {
		v.Set("m", msg)
	}
	if errText != "" {
		v.Set("e", errText)
	}
	for k, vals := range extra {
		for _, val := range vals {
			v.Add(k, val)
		}
	}
	sep := "?"
	if back != "" && strings.Contains(back, "?") {
		sep = "&"
	}
	http.Redirect(w, r, back+sep+v.Encode(), http.StatusSeeOther)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

// scoreOnly — для вытаскивания day_index.score из сырого снапшота истории.
type scoreOnly struct {
	DayIndex *struct {
		Score float64 `json:"score"`
	} `json:"day_index"`
}

// histScore — день истории + индекс, если он есть в снапшоте.
type histScore struct {
	ObservedAt time.Time
	Score      *float64
}

// sparkPoints — SVG-points для полигона оценок (слева старые).
func sparkPoints(values []int, w, h int) string {
	if len(values) < 2 {
		return ""
	}
	type pt struct{ x, y float64 }
	pts := make([]pt, 0, len(values))
	for i, v := range values {
		x := float64(w) * float64(i) / float64(len(values)-1)
		y := float64(h) - (float64(v)/100)*float64(h)
		pts = append(pts, pt{x, y})
	}
	parts := make([]string, 0, len(pts))
	for _, p := range pts {
		parts = append(parts, fmt.Sprintf("%.1f,%.1f", p.x, p.y))
	}
	return strings.Join(parts, " ")
}

// ---------- Дашборд ----------

type dashboardData struct {
	PageBase
	Stats      api.Stats
	StatsOK    bool
	M          *api.Metrics
	MetricsErr string
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	data := dashboardData{PageBase: PageBase{Title: "Дашборд"}}
	if st, err := s.cli.Stats(r.Context()); err == nil {
		data.Stats, data.StatsOK = st, true
	} else {
		data.FlashErr = "Бэкенд недоступен: " + err.Error()
	}
	if txt, err := s.cli.MetricsText(r.Context()); err == nil {
		data.M = api.ParseMetrics(txt)
	} else {
		data.MetricsErr = err.Error()
	}
	s.render(w, "dashboard", data)
}

// ---------- Пользователи ----------

type usersData struct {
	PageBase
	Items []api.UserStat
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	data := usersData{PageBase: baseOf(r)}
	data.Title = "Пользователи"
	ul, err := s.cli.Users(r.Context())
	if err != nil {
		data.FlashErr = "Не удалось получить список: " + err.Error()
	}
	data.Items = ul.Items
	s.render(w, "users", data)
}

// ---------- Карточка пользователя ----------

type userData struct {
	PageBase
	U       api.UserStat
	C       *api.Conditions
	R       api.Ratings
	F       *api.ForecastResp
	Hist    []histScore
	Spark   string
	HasCond bool
}

func (s *Server) user(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	data := userData{PageBase: baseOf(r)}
	data.Title = fmt.Sprintf("Пользователь #%d", id)
	if q := r.URL.Query(); q.Get("t") != "" {
		data.NewToken = q.Get("t")
	}
	u, err := s.cli.User(r.Context(), id)
	if err != nil {
		data.FlashErr = "Пользователь недоступен: " + err.Error()
		data.U.ID = id
		s.render(w, "user", data)
		return
	}
	data.U = u

	// Условия, оценки, прогноз, история — последовательно; снапшот
	// уже греет кэш бэкенда, всё живое уложится в секунды.
	if c, err := s.cli.Conditions(r.Context(), id); err == nil {
		data.C, data.HasCond = c, true
	} else {
		data.FlashErr += "Условия: " + err.Error() + " "
	}
	if rr, err := s.cli.Ratings(r.Context(), id, 30); err == nil {
		data.R = rr
		values := make([]int, 0, len(rr.Items))
		for i := len(rr.Items) - 1; i >= 0; i-- { // старые слева
			values = append(values, rr.Items[i].Value)
		}
		data.Spark = sparkPoints(values, 220, 44)
	}
	if f, err := s.cli.Forecast(r.Context(), id); err == nil {
		data.F = f
	} else {
		data.FlashErr += "Прогноз: " + err.Error() + " "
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
	}
	s.render(w, "user", data)
}

// userBackfill — POST: дозаполнение истории.
func (s *Server) userBackfill(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	days, err := strconv.Atoi(r.PostFormValue("days"))
	if err != nil || days < 1 {
		days = 30
	}
	back := fmt.Sprintf("/users/%d", id)
	br, err := s.cli.Backfill(r.Context(), id, days)
	if err != nil {
		redirect(w, r, back, "", err.Error(), nil)
		return
	}
	redirect(w, r, back, "backfill", "", url.Values{"ft": {fmt.Sprintf("Дозаполнено дней: %d из %d.", br.Written, br.Days)}})
}

// userSnapshot — POST: принудительный снапшот.
func (s *Server) userSnapshot(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	back := fmt.Sprintf("/users/%d", id)
	if _, err := s.cli.SnapshotUser(r.Context(), id); err != nil {
		redirect(w, r, back, "", err.Error(), nil)
		return
	}
	redirect(w, r, back, "snapshot", "", nil)
}

// userNotify — POST: час дайджеста и/или вебхук (пусто = выключить).
func (s *Server) userNotify(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	back := fmt.Sprintf("/users/%d", id)
	in := api.NotifyInput{}
	msg := "notify"
	if v := strings.TrimSpace(r.PostFormValue("hour")); v != "" {
		hour, err := strconv.Atoi(v)
		if err != nil || hour < 0 || hour > 23 {
			redirect(w, r, back, "", "hour должен быть 0–23 или пустым", nil)
			return
		}
		in.Hour = &hour
	}
	if v := strings.TrimSpace(r.PostFormValue("webhook_url")); v != "" {
		in.WebhookURL = &v
	}
	if _, err := s.cli.SetNotify(r.Context(), id, in); err != nil {
		redirect(w, r, back, "", err.Error(), nil)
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
	back := fmt.Sprintf("/users/%d", id)
	tr, err := s.cli.ResetToken(r.Context(), id)
	if err != nil {
		redirect(w, r, back, "", err.Error(), nil)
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
		redirect(w, r, fmt.Sprintf("/users/%d", id), "", err.Error(), nil)
		return
	}
	redirect(w, r, "/users", "deleted", "", nil)
}

// ---------- Система ----------

type systemData struct {
	PageBase
	M          *api.Metrics
	MetricsErr string
}

func (s *Server) system(w http.ResponseWriter, r *http.Request) {
	data := systemData{PageBase: baseOf(r)}
	data.Title = "Система"
	if txt, err := s.cli.MetricsText(r.Context()); err == nil {
		data.M = api.ParseMetrics(txt)
	} else {
		data.MetricsErr = err.Error()
	}
	s.render(w, "system", data)
}

func (s *Server) sysSnapshot(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	written, err := s.cli.SnapshotAll(ctx)
	if err != nil {
		redirect(w, r, "/system", "", err.Error(), nil)
		return
	}
	redirect(w, r, "/system", "snapshot_all", "", url.Values{"ft": {fmt.Sprintf("Записано снапшотов: %d.", written)}})
}

func (s *Server) sysPrune(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	days, err := strconv.Atoi(r.PostFormValue("days"))
	if err != nil || days < 1 || days > 3650 {
		redirect(w, r, "/system", "", "days должен быть 1–3650", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	pruned, err := s.cli.Prune(ctx, days)
	if err != nil {
		redirect(w, r, "/system", "", err.Error(), nil)
		return
	}
	redirect(w, r, "/system", "prune", "", url.Values{"ft": {fmt.Sprintf("Удалено снапшотов: %d (окно %d дн.).", pruned, days)}})
}
