package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Файл admin_ext.go — расширения admin-API для улучшенной админки:
// системная информация, создание/частичное редактирование пользователей,
// пароль, отвязка OAuth, CRUD оценок. Контракт — docs/admin-upgrade-contract.md.
//
// Ответы новых user-эндпоинтов — «голый» объект пользователя/оценки
// (как у существующих POST .../notify и oauth unlink), без обёртки.

// ---------- Необязательные поля PATCH (отсутствует / null / значение) ----------

// OptString — поле PATCH-запроса: не задано (Set=false), null (Set && Null)
// или строка. Используется с тегом omitzero.
type OptString struct {
	Set   bool
	Null  bool
	Value string
}

// IsZero — для json-тега omitzero: не заданное поле не сериализуется.
func (o OptString) IsZero() bool { return !o.Set }

// MarshalJSON — null или строка.
func (o OptString) MarshalJSON() ([]byte, error) {
	if o.Null {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}

// String — значение или "" (для null/не задано).
func (o OptString) String() string {
	if o.Null {
		return ""
	}
	return o.Value
}

// SomeStr — задать строковое поле.
func SomeStr(v string) OptString { return OptString{Set: true, Value: v} }

// NullStr — очистить поле (null).
func NullStr() OptString { return OptString{Set: true, Null: true} }

// OptInt — необязательное целое поле PATCH.
type OptInt struct {
	Set   bool
	Null  bool
	Value int
}

// IsZero — не задано.
func (o OptInt) IsZero() bool { return !o.Set }

// MarshalJSON — null или число.
func (o OptInt) MarshalJSON() ([]byte, error) {
	if o.Null {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}

// SomeInt — задать целое поле.
func SomeInt(v int) OptInt { return OptInt{Set: true, Value: v} }

// NullInt — очистить целое поле (null).
func NullInt() OptInt { return OptInt{Set: true, Null: true} }

// OptFloat — необязательное дробное поле PATCH.
type OptFloat struct {
	Set   bool
	Null  bool
	Value float64
}

// IsZero — не задано.
func (o OptFloat) IsZero() bool { return !o.Set }

// MarshalJSON — null или число.
func (o OptFloat) MarshalJSON() ([]byte, error) {
	if o.Null {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}

// SomeFloat — задать дробное поле.
func SomeFloat(v float64) OptFloat { return OptFloat{Set: true, Value: v} }

// NullFloat — очистить дробное поле (null).
func NullFloat() OptFloat { return OptFloat{Set: true, Null: true} }

// ---------- Типы запросов ----------

// AdminInfo — GET /api/v1/admin/info: окружение и лимиты бэкенда.
type AdminInfo struct {
	Time             string   `json:"time"`
	PublicURL        string   `json:"public_url"`
	OAuthEnabled     []string `json:"oauth_enabled"`
	FirmsEnabled     bool     `json:"firms_enabled"`
	OpenAQEnabled    bool     `json:"openaq_enabled"`
	RetentionDays    int      `json:"retention_days"`
	BackfillMaxDays  int      `json:"backfill_max_days"`
	RateRPS          float64  `json:"rate_rps"`
	RateBurst        int      `json:"rate_burst"`
	ClimateYears     int      `json:"climate_years"`
	SnapshotInterval string   `json:"snapshot_interval"`
	SnapshotPoll     string   `json:"snapshot_poll"`
	SnapshotWorkers  int      `json:"snapshot_workers"`
	SeismicRadiusKm  float64  `json:"seismic_radius_km"`
	FireRadiusKm     float64  `json:"fire_radius_km"`
	FireLimit        int      `json:"fire_limit"`
	OpenAqRadiusM    float64  `json:"openaq_radius_m"`
	DBOK             bool     `json:"db_ok"`
}

// CreateUserInput — тело POST /api/v1/admin/users.
type CreateUserInput struct {
	Name      string   `json:"name"`
	Email     string   `json:"email,omitempty"`
	Password  string   `json:"password,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	Locale    string   `json:"locale,omitempty"`
	BirthDate string   `json:"birth_date,omitempty"`
}

// PatchUserInput — тело PATCH /api/v1/admin/users/{id}.
// Отсутствующее поле не меняется; null/"" очищает; для локации оба поля
// задаются парой (оба null — очистить локацию).
type PatchUserInput struct {
	Name       OptString `json:"name,omitzero"`
	Email      OptString `json:"email,omitzero"`
	Latitude   OptFloat  `json:"latitude,omitzero"`
	Longitude  OptFloat  `json:"longitude,omitzero"`
	Locale     OptString `json:"locale,omitzero"`
	BirthDate  OptString `json:"birth_date,omitzero"`
	NotifyHour OptInt    `json:"notify_hour,omitzero"`
	WebhookURL OptString `json:"webhook_url,omitzero"`
}

// RatingInput — тело POST /api/v1/admin/users/{id}/ratings.
type RatingInput struct {
	Value    int    `json:"value"`
	Note     string `json:"note,omitempty"`
	RatedAt  string `json:"rated_at,omitempty"`
	RatedFor string `json:"rated_for,omitempty"`
}

// ---------- Обёртки ----------

// Info — окружение и лимиты бэкенда (GET /admin/info).
func (c *Client) Info(ctx context.Context) (*AdminInfo, error) {
	var in AdminInfo
	if err := c.do(ctx, http.MethodGet, "/api/v1/admin/info", nil, &in); err != nil {
		return nil, err
	}
	return &in, nil
}

// CreateUser — создать пользователя (201, объект с api_token).
func (c *Client) CreateUser(ctx context.Context, in CreateUserInput) (*User, error) {
	var u User
	if err := c.do(ctx, http.MethodPost, "/api/v1/admin/users", in, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// PatchUser — частично отредактировать профиль; возвращает обновлённого
// пользователя (без api_token).
func (c *Client) PatchUser(ctx context.Context, id int64, in PatchUserInput) (*User, error) {
	var u User
	if err := c.do(ctx, http.MethodPatch, fmt.Sprintf("/api/v1/admin/users/%d", id), in, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// SetPassword — установить/сменить пароль без текущего пароля (admin).
func (c *Client) SetPassword(ctx context.Context, id int64, password string) (*User, error) {
	var u User
	body := struct {
		Password string `json:"password"`
	}{Password: password}
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/password", id), body, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// UnlinkOAuth — отвязать OAuth-провайдера от пользователя (admin).
func (c *Client) UnlinkOAuth(ctx context.Context, id int64, provider string) (*User, error) {
	var u User
	p := url.PathEscape(provider)
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/oauth/%s/unlink", id, p), struct{}{}, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// CreateRating — создать/заменить оценку за день (201).
func (c *Client) CreateRating(ctx context.Context, id int64, in RatingInput) (*Rating, error) {
	var rt Rating
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/ratings", id), in, &rt); err != nil {
		return nil, err
	}
	return &rt, nil
}

// DeleteRating — удалить оценку пользователя по id.
func (c *Client) DeleteRating(ctx context.Context, id, ratingID int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d/ratings/%d", id, ratingID), nil, nil)
}

// ---------- Разбор ошибок ----------

// CodeOf — код ошибки бэкенда из строки "code: message" ("" если не похоже).
func CodeOf(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if i := strings.IndexByte(s, ':'); i > 0 {
		return s[:i]
	}
	return ""
}

// IsCode — ошибка бэкенда имеет указанный код (например, "email_taken").
func IsCode(err error, code string) bool {
	if err == nil || code == "" {
		return false
	}
	return CodeOf(err) == code
}
