package web

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"psp_admin/internal/auth"
)

// loginData — страница входа.
type loginData struct {
	PageBase
	Next string
}

// registerLogin — маршруты страницы входа (монтируются вне authMW).
func (s *Server) registerLogin(mux *http.ServeMux) {
	mux.HandleFunc("GET /login", s.loginGET)
	mux.HandleFunc("POST /login", s.loginPOST)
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
