// Package web — HTTP-слой админки: страницы и действия.
//
// Все запросы к бэкенду идут через internal/api c PSP_ADMIN_TOKEN
// на сервере; браузер общается только с админкой и токена не видит.
// Доступ к панели — за логином: сессия в подписной HttpOnly-cookie
// (внутренний Store), перебор пароля блокируется по IP.
// Действия (POST) заканчиваются редиректом с flash-сообщением
// в query-параметрах (?m=код, ?e=текст ошибки).
//
// Файлы пакета разделены по секциям: dashboard.go, users.go, user.go,
// system.go, login.go. Каждая секция регистрирует свои маршруты в
// Routes() через registerX(mux) и владеет своим шаблоном. Общие вещи
// (Server, middleware, render/redirect, шаблонные функции) — здесь.
package web

import (
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"psp_admin/internal/api"
	"psp_admin/internal/auth"
)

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

// PageBase — общие поля данных страниц (flash, ошибки, токен, активный пункт навигации).
type PageBase struct {
	Title    string
	Nav      string // "dashboard" | "users" | "system" — активный пункт меню (см. navOf)
	Flash    string
	FlashErr string
	NewToken string
}

// navOf — активный раздел меню по пути запроса.
func navOf(r *http.Request) string {
	switch p := r.URL.Path; {
	case p == "/":
		return "dashboard"
	case strings.HasPrefix(p, "/users"):
		return "users"
	case strings.HasPrefix(p, "/system"):
		return "system"
	default:
		return ""
	}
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
	s := &Server{
		cli:      cli,
		password: password,
		sessions: auth.NewStore(sessionTTL),
		pages:    map[string]*template.Template{},
	}
	if err := s.loadTemplates(funcs); err != nil {
		return nil, err
	}
	return s, nil
}

// Routes — маршрутизатор админки. Всё, кроме /login и /static,
// требует активную сессию; POST-действия дополнительно проходят
// проверку Origin (дешёвый CSRF-щит поверх SameSite=Lax cookie).
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	s.registerDashboard(mux)
	s.registerUsers(mux)
	s.registerUser(mux)
	s.registerSystem(mux)
	mux.HandleFunc("POST /logout", s.logout)
	protected := originMW(s.authMW(mux))

	login := http.NewServeMux()
	s.registerLogin(login)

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
	"backfill":       "История дозаполнена.",
	"snapshot":       "Снапшот условий записан.",
	"notify":         "Настройки дайджеста сохранены.",
	"notify_off":     "Дайджест выключен.",
	"deleted":        "Пользователь удалён.",
	"token":          "API-токен перевыпущен.",
	"snapshot_all":   "Проход снапшотера выполнен.",
	"prune":          "Устаревшие снапшоты удалены.",
	"user_created":   "Пользователь создан.",
	"profile_saved":  "Профиль сохранён.",
	"password_set":   "Пароль установлен.",
	"rating_saved":   "Оценка сохранена.",
	"rating_deleted": "Оценка удалена.",
	"oauth_unlinked": "OAuth-провайдер отвязан.",
	"user_updated":   "Пользователь обновлён.",
}

func baseOf(r *http.Request) PageBase {
	q := r.URL.Query()
	if ft := q.Get("ft"); ft != "" {
		return PageBase{Flash: ft, Nav: navOf(r)}
	}
	pb := PageBase{Flash: flashText[q.Get("m")], FlashErr: q.Get("e"), Nav: navOf(r)}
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
	// redirect — 303 на back с flash-параметрами (m/e/extra). Фрагмент в back
	// ("/users/1#panel-access") сохраняется в конце URL, query — до него.
	path, frag, _ := strings.Cut(back, "#")
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	target := path + sep + v.Encode()
	if frag != "" {
		target += "#" + frag
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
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
