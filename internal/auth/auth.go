// Package auth — сессии админки и защита от перебора пароля.
//
// Пароль задаётся PSP_ADMIN_PASSWORD (или, как fallback, совпадает
// с PSP_ADMIN_TOKEN бэкенда). Сессии — в памяти процесса: перезапуск
// админки = новый вход, для панели на одного админа этого достаточно.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// Store — хранилище сессий и счётчик неудачных попыток по IP.
type Store struct {
	mu       sync.Mutex
	sessions map[string]time.Time // id → момент истечения
	fails    map[string]*failState
	ttl      time.Duration
}

type failState struct {
	count       int
	lockedUntil time.Time
}

// Параметры блокировки: после 5 промахов IP блокируется на 30 с,
// каждый следующий промах удваивает время (потолок 15 минут).
const (
	failThreshold = 5
	baseLock      = 30 * time.Second
	maxLock       = 15 * time.Minute
)

// NewStore — SessionsTTL определяет время жизни и слайдинга сессии.
func NewStore(sessionTTL time.Duration) *Store {
	return &Store{
		sessions: map[string]time.Time{},
		fails:    map[string]*failState{},
		ttl:      sessionTTL,
	}
}

// Create — новая сессия, возвращает её id.
func (s *Store) Create() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic("auth: crypto/rand unavailable: " + err.Error())
	}
	id := hex.EncodeToString(buf)
	s.mu.Lock()
	s.pruneLocked()
	s.sessions[id] = time.Now().Add(s.ttl)
	s.mu.Unlock()
	return id
}

// Valid — сессия жива; заодно продлевает её (sliding expiration).
func (s *Store) Valid(id string) bool {
	if id == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.sessions[id]
	if !ok || time.Now().After(exp) {
		if ok {
			delete(s.sessions, id)
		}
		return false
	}
	s.sessions[id] = time.Now().Add(s.ttl)
	return true
}

// Delete — завершить сессию.
func (s *Store) Delete(id string) {
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
}

// Locked — IP заблокирован за перебор? Возвращает остаток ожидания.
func (s *Store) Locked(ip string) (bool, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fails[ip]
	if f == nil {
		return false, 0
	}
	if time.Now().Before(f.lockedUntil) {
		return true, time.Until(f.lockedUntil).Round(time.Second)
	}
	return false, 0
}

// Fail — зарегистрировать неудачную попытку входа с IP.
func (s *Store) Fail(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fails[ip]
	if f == nil {
		// заодно подчищаем просроченные, чтобы карта не росла бесконечно
		if len(s.fails) > 1024 {
			now := time.Now()
			for k, v := range s.fails {
				if v.lockedUntil.Before(now) && v.count >= failThreshold {
					delete(s.fails, k)
				}
			}
		}
		f = &failState{}
		s.fails[ip] = f
	}
	f.count++
	if f.count >= failThreshold {
		lock := baseLock << uint(f.count-failThreshold) // 30с, 60с, 2м, …
		if lock > maxLock || lock <= 0 {
			lock = maxLock
		}
		f.lockedUntil = time.Now().Add(lock)
	}
}

// Reset — успешный вход: снять счётчик промахов IP.
func (s *Store) Reset(ip string) {
	s.mu.Lock()
	delete(s.fails, ip)
	s.mu.Unlock()
}

// pruneLocked — выкидывание истёкших сессий (вызывается под мьютексом).
func (s *Store) pruneLocked() {
	if len(s.sessions) < 256 {
		return
	}
	now := time.Now()
	for id, exp := range s.sessions {
		if now.After(exp) {
			delete(s.sessions, id)
		}
	}
}

// EqualPassword — сравнение в постоянном времени, чтобы не светить
// длину/префикс пароля в тайминге.
func EqualPassword(given, actual string) bool {
	g, a := []byte(strings.TrimSpace(given)), []byte(actual)
	n := len(g)
	if len(a) > n {
		n = len(a)
	}
	// добиваем обе до одной длины, чтобы сравнение всегда шло одинаково
	gp := make([]byte, n)
	ap := make([]byte, n)
	copy(gp, g)
	copy(ap, a)
	return subtle.ConstantTimeCompare(gp, ap) == 1
}
