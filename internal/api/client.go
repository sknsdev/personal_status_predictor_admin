// Package api — типизированный клиент к админ-API бэкенда
// personal_status_predictor (/api/v1/admin/*) и парсер /metrics.
//
// Токен админа хранится только на сервере админки и проксируется
// в заголовке X-Admin-Token — в браузер он не попадает.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client — HTTP-клиент к бэкенду.
type Client struct {
	Base  string // базовый URL, без хвостового '/'
	Token string // PSP_ADMIN_TOKEN
	HC    *http.Client
}

// NewClient — конструктор с общим таймаутом.
func NewClient(base, token string, timeout time.Duration) *Client {
	return &Client{Base: base, Token: token, HC: &http.Client{Timeout: timeout}}
}

// do — общий запрос: JSON-тело, заголовок X-Admin-Token, разбор ответа
// или ошибки {"error":{code,message}}.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Admin-Token", c.Token)
	// Интерфейс админки русскоязычный — просим бэкенд локализовать тексты ошибок
	// (в т.ч. rate_limited) на русский.
	req.Header.Set("Accept-Language", "ru")
	resp, err := c.HC.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error.Message != "" {
			return fmt.Errorf("%s: %s", e.Error.Code, e.Error.Message)
		}
		return fmt.Errorf("backend: HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// ---------- Типы ответов (зеркало JSON бэкенда) ----------

// Stats — GET /api/v1/admin/stats.
type Stats struct {
	Users        int64      `json:"users"`
	Observations int64      `json:"observations"`
	Ratings      int64      `json:"ratings"`
	LastObsAt    *time.Time `json:"last_observation_at"`
}

// User — пользователь (api_token бэкенд скрывает везде, кроме
// создания/перевыпуска токена).
type User struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	Email          *string   `json:"email,omitempty"`
	Latitude       float64   `json:"latitude"`
	Longitude      float64   `json:"longitude"`
	Timezone       string    `json:"timezone"`
	Locale         string    `json:"locale"`
	LocationSet    bool      `json:"location_set"`
	BirthDate      *string   `json:"birth_date,omitempty"`
	SunSign        string    `json:"sun_sign,omitempty"`
	NotifyHour     *int      `json:"notify_hour,omitempty"`
	WebhookURL     *string   `json:"webhook_url,omitempty"`
	HasPassword    bool      `json:"has_password"`
	OAuthProviders []string  `json:"oauth_providers"`
	APIToken       string    `json:"api_token,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// UserStat — User + агрегаты активности.
type UserStat struct {
	User
	RatingsCount int64      `json:"ratings_count"`
	LastObsAt    *time.Time `json:"last_observation_at"`
	LastRatingAt *time.Time `json:"last_rating_at"`
}

// UserList — GET /api/v1/admin/users.
type UserList struct {
	Count int64      `json:"count"`
	Items []UserStat `json:"items"`
}

// IndexFactor — один штраф индекса дня.
type IndexFactor struct {
	Name  string  `json:"name"`
	Delta float64 `json:"delta"`
}

// DayIndex — индекс качества дня с факторами.
type DayIndex struct {
	Score   float64       `json:"score"`
	Factors []IndexFactor `json:"factors"`
}

// Weather — текущая погода (поля, нужные UI).
type Weather struct {
	Temperature   float64 `json:"temperature_c"`
	ApparentTemp  float64 `json:"apparent_temperature_c"`
	Humidity      float64 `json:"humidity_pct"`
	SurfacePress  float64 `json:"surface_pressure_hpa"`
	PressureMSL   float64 `json:"pressure_msl_hpa"`
	PressureTrend float64 `json:"pressure_trend_3h_hpa"`
	WindSpeed     float64 `json:"wind_speed_kmh"`
	WindGusts     float64 `json:"wind_gusts_kmh"`
	WindDirection float64 `json:"wind_direction_deg"`
	CloudCover    float64 `json:"cloud_cover_pct"`
	Precipitation float64 `json:"precipitation_mm"`
	WeatherCode   int     `json:"weather_code"`
	UVIndex       float64 `json:"uv_index"`
	Sunrise       string  `json:"sunrise"`
	Sunset        string  `json:"sunset"`
	DaylightSecs  float64 `json:"daylight_seconds"`
	TempMin       float64 `json:"temp_min_c"`
	TempMax       float64 `json:"temp_max_c"`
}

// AirQuality — модельный воздух (CAMS).
type AirQuality struct {
	Time        string             `json:"time"`
	PM25        float64            `json:"pm2_5"`
	PM10        float64            `json:"pm10"`
	EuropeanAQI float64            `json:"european_aqi"`
	Pollen      map[string]float64 `json:"pollen,omitempty"`
}

// StationAQ — ближайшая живая станция (OpenAQ).
type StationAQ struct {
	StationID  int64              `json:"station_id"`
	Name       string             `json:"name"`
	DistanceKm float64            `json:"distance_km"`
	UpdatedAt  time.Time          `json:"updated_at"`
	Values     map[string]float64 `json:"values"`
}

// IPGField — балл ИПГ (рентген/магнитика/протоника).
type IPGField struct {
	Time        string `json:"time"`
	Ball        int    `json:"ball,omitempty"`
	Kp          int    `json:"kp,omitempty"`
	Description string `json:"description"`
}

// IPGStatus — сводка ИПГ Росгидромет.
type IPGStatus struct {
	Xray      IPGField `json:"xray"`
	Magnetic  IPGField `json:"magnetic"`
	Particles IPGField `json:"particles"`
}

// KpIndex — текущий планетарный Kp.
type KpIndex struct {
	Time string  `json:"time"`
	Kp   float64 `json:"kp"`
}

// SpaceWeather — космическая погода.
type SpaceWeather struct {
	IPG      *IPGStatus `json:"ipg,omitempty"`
	KpLatest *KpIndex   `json:"kp_latest,omitempty"`
}

// Quake — землетрясение.
type Quake struct {
	Magnitude  float64 `json:"magnitude"`
	Place      string  `json:"place"`
	Time       string  `json:"time"`
	DistanceKm float64 `json:"distance_km"`
	DepthKm    float64 `json:"depth_km"`
}

// Seismic — сейсмичность вокруг точки.
type Seismic struct {
	FetchedAt time.Time `json:"fetched_at"`
	Events    []Quake   `json:"events"`
}

// Fires — очаги пожаров (FIRMS).
type Fires struct {
	FetchedAt time.Time `json:"fetched_at"`
	RadiusKm  float64   `json:"radius_km"`
	Count     int       `json:"count"`
	NearestKm float64   `json:"nearest_km,omitempty"`
	MaxFRP    float64   `json:"max_frp_mw,omitempty"`
}

// ClimateNormals — сезонная норма месяца.
type ClimateNormals struct {
	Month          int     `json:"month"`
	Years          int     `json:"years"`
	NormalTempC    float64 `json:"normal_temp_c"`
	NormalPressure float64 `json:"normal_pressure_hpa"`
}

// Location — точка наблюдения.
type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone,omitempty"`
}

// AstroBody — планета в карте (долгота, знак, ретроградность).
type AstroBody struct {
	Name      string  `json:"name"`
	Longitude float64 `json:"longitude"`
	Sign      string  `json:"sign"`
	Retro     bool    `json:"retro,omitempty"`
}

// AstroAspect — мажорный аспект между телами.
type AstroAspect struct {
	Type string  `json:"type"`
	A    string  `json:"a"`
	B    string  `json:"b"`
	Orb  float64 `json:"orb"`
}

// Astro — локальный астроблок (VSOP87B + Меёс).
type Astro struct {
	Time             string        `json:"time"`
	SunLongitude     float64       `json:"sun_longitude"`
	SunSign          string        `json:"sun_sign"`
	MoonLongitude    float64       `json:"moon_longitude"`
	MoonSign         string        `json:"moon_sign"`
	MoonIllumination float64       `json:"moon_illumination"`
	MoonAgeDays      float64       `json:"moon_age_days"`
	MoonPhase        string        `json:"moon_phase"`
	Bodies           []AstroBody   `json:"bodies,omitempty"`
	RetroCount       int           `json:"retro_count"`
	Aspects          []AstroAspect `json:"aspects,omitempty"`
	AspectCount      int           `json:"aspect_count"`
	StressAspects    int           `json:"stress_aspects"`
}

// Personal — персональный блок индекса дня (натальное Солнце, транзиты,
// личная ML-поправка к нормам).
type Personal struct {
	SunSign          string        `json:"sun_sign"`
	SunLongitude     float64       `json:"sun_longitude"`
	Aspects          []AstroAspect `json:"aspects,omitempty"`
	MoonHarmony      string        `json:"moon_harmony"`
	Delta            float64       `json:"delta"`
	PersonalDayIndex float64       `json:"personal_day_index"`
	MlDelta          float64       `json:"ml_delta"`
	MlSamples        int           `json:"ml_samples"`
	MlConfidence     string        `json:"ml_confidence"`
	NormMode         string        `json:"norm_mode,omitempty"`
}

// Conditions — все условия в точке пользователя.
type Conditions struct {
	Location     *Location         `json:"location"`
	FetchedAt    time.Time         `json:"fetched_at"`
	Weather      *Weather          `json:"weather,omitempty"`
	AirQuality   *AirQuality       `json:"air_quality,omitempty"`
	StationAQ    *StationAQ        `json:"station_aq,omitempty"`
	SpaceWeather *SpaceWeather     `json:"space_weather,omitempty"`
	Seismic      *Seismic          `json:"seismic,omitempty"`
	Fires        *Fires            `json:"fires,omitempty"`
	Climate      *ClimateNormals   `json:"climate,omitempty"`
	Astro        *Astro            `json:"astro,omitempty"`
	DayIndex     *DayIndex         `json:"day_index,omitempty"`
	Personal     *Personal         `json:"personal,omitempty"`
	Errors       map[string]string `json:"errors,omitempty"`
}

// Rating — самооценка 0–100 за местный день.
type Rating struct {
	ID       int64     `json:"id"`
	UserID   int64     `json:"user_id"`
	Value    int       `json:"value"`
	Note     string    `json:"note,omitempty"`
	RatedAt  time.Time `json:"rated_at"`
	RatedOn  string    `json:"rated_on"`
	RatedFor string    `json:"rated_for,omitempty"`
}

// Ratings — GET /api/v1/admin/users/{id}/ratings.
type Ratings struct {
	Count int64    `json:"count"`
	Items []Rating `json:"items"`
}

// HistoryItem — снапшот условий (conditions — сырой JSON).
type HistoryItem struct {
	ID         int64           `json:"id"`
	ObservedAt time.Time       `json:"observed_at"`
	Latitude   float64         `json:"latitude"`
	Longitude  float64         `json:"longitude"`
	Conditions json.RawMessage `json:"conditions"`
}

// History — GET /api/v1/admin/users/{id}/history.
type History struct {
	Count int64         `json:"count"`
	Items []HistoryItem `json:"items"`
}

// Prediction — предсказание самочувствия на завтра.
type Prediction struct {
	Value      float64 `json:"value"`
	Confidence string  `json:"confidence"`
	Method     string  `json:"method"`
	RangeLow   float64 `json:"range_low"`
	RangeHigh  float64 `json:"range_high"`
}

// ModelInfo — состояние модели пользователя.
type ModelInfo struct {
	Samples    int                `json:"samples"`
	R2         float64            `json:"r2"`
	MAE        float64            `json:"mae,omitempty"`
	Holdout    float64            `json:"holdout,omitempty"`
	MeanRating float64            `json:"mean_rating"`
	Weights    map[string]float64 `json:"weights"`
}

// Tomorrow — сводка «завтра» (плоский JSON ForecastDay бэкенда).
type Tomorrow struct {
	Date            string    `json:"date"`
	TempMaxC        float64   `json:"temp_max_c"`
	TempMinC        float64   `json:"temp_min_c"`
	PressureMaxMSL  float64   `json:"pressure_msl_max_hpa"`
	PressureMinMSL  float64   `json:"pressure_msl_min_hpa"`
	PrecipSumMM     float64   `json:"precipitation_sum_mm"`
	WindMaxKMH      float64   `json:"wind_max_kmh"`
	UVIndexMax      float64   `json:"uv_index_max"`
	Sunrise         string    `json:"sunrise"`
	Sunset          string    `json:"sunset"`
	DaylightSeconds float64   `json:"daylight_seconds"`
	EAQI            float64   `json:"european_aqi"`
	PM25            float64   `json:"pm2_5"`
	PollenSum       float64   `json:"pollen_sum"`
	KpAssumed       float64   `json:"kp_assumed"`
	KpSource        string    `json:"kp_source,omitempty"`
	DayIndex        *DayIndex `json:"day_index"`
	Astro           *Astro    `json:"astro,omitempty"`
}

// ForecastResp — GET /api/v1/admin/users/{id}/forecast.
type ForecastResp struct {
	UserID      int64      `json:"user_id"`
	GeneratedAt time.Time  `json:"generated_at"`
	Prediction  Prediction `json:"prediction"`
	Model       ModelInfo  `json:"model"`
	Tomorrow    Tomorrow   `json:"tomorrow"`
}

// SnapshotResp — POST /api/v1/admin/users/{id}/snapshot.
type SnapshotResp struct {
	UserID      int64     `json:"user_id"`
	Snapshotted bool      `json:"snapshotted"`
	DayIndex    *DayIndex `json:"day_index"`
}

// BackfillResp — POST /api/v1/admin/users/{id}/backfill.
type BackfillResp struct {
	UserID    int64    `json:"user_id"`
	Days      int      `json:"days"`
	Written   int      `json:"written"`
	Dates     []string `json:"dates"`
	AqPartial bool     `json:"aq_partial"`
}

// TokenResetResp — POST /api/v1/admin/users/{id}/token/reset
// (бэкенд отдаёт user_id строкой).
type TokenResetResp struct {
	UserID   string `json:"user_id"`
	APIToken string `json:"api_token"`
}

// NotifyInput — тело POST /api/v1/admin/users/{id}/notify.
type NotifyInput struct {
	Hour       *int    `json:"hour,omitempty"`
	WebhookURL *string `json:"webhook_url,omitempty"`
}

// ---------- Обёртки ----------

// Stats — общая статистика.
func (c *Client) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := c.do(ctx, http.MethodGet, "/api/v1/admin/stats", nil, &st)
	return st, err
}

// Users — все пользователи с агрегатами.
func (c *Client) Users(ctx context.Context) (UserList, error) {
	var ul UserList
	err := c.do(ctx, http.MethodGet, "/api/v1/admin/users", nil, &ul)
	return ul, err
}

// User — один пользователь.
func (c *Client) User(ctx context.Context, id int64) (UserStat, error) {
	var us UserStat
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d", id), nil, &us)
	return us, err
}

// Conditions — текущие условия пользователя (без записи снапшота).
func (c *Client) Conditions(ctx context.Context, id int64) (*Conditions, error) {
	var conds Conditions
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/conditions", id), nil, &conds); err != nil {
		return nil, err
	}
	return &conds, nil
}

// Ratings — оценки пользователя.
func (c *Client) Ratings(ctx context.Context, id int64, limit int) (Ratings, error) {
	var rr Ratings
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/ratings?limit=%d", id, limit), nil, &rr)
	return rr, err
}

// History — снапшоты условий пользователя.
func (c *Client) History(ctx context.Context, id int64, limit int) (History, error) {
	var h History
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/history?limit=%d", id, limit), nil, &h)
	return h, err
}

// Forecast — предсказание на завтра для пользователя.
func (c *Client) Forecast(ctx context.Context, id int64) (*ForecastResp, error) {
	var f ForecastResp
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%d/forecast", id), nil, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// SnapshotUser — принудительный снапшот условий пользователя.
func (c *Client) SnapshotUser(ctx context.Context, id int64) (SnapshotResp, error) {
	var sr SnapshotResp
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/snapshot", id), struct{}{}, &sr)
	return sr, err
}

// Backfill — дозаполнение истории за days дней.
func (c *Client) Backfill(ctx context.Context, id int64, days int) (BackfillResp, error) {
	var br BackfillResp
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/backfill?days=%d", id, days), struct{}{}, &br)
	return br, err
}

// ResetToken — перевыпуск API-токена пользователя.
func (c *Client) ResetToken(ctx context.Context, id int64) (TokenResetResp, error) {
	var tr TokenResetResp
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/token/reset", id), struct{}{}, &tr)
	return tr, err
}

// SetNotify — настройка утреннего дайджеста.
func (c *Client) SetNotify(ctx context.Context, id int64, in NotifyInput) (User, error) {
	var u User
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/notify", id), in, &u)
	return u, err
}

// DeleteUser — удаление пользователя (каскад).
func (c *Client) DeleteUser(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%d", id), nil, nil)
}

// SnapshotAll — принудительный проход снапшотера по всем пользователям.
func (c *Client) SnapshotAll(ctx context.Context) (int64, error) {
	var resp struct {
		Written int64 `json:"written"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/admin/snapshot", struct{}{}, &resp)
	return resp.Written, err
}

// Prune — удаление старых снапшотов без оценок.
func (c *Client) Prune(ctx context.Context, days int) (int64, error) {
	var resp struct {
		Pruned int64 `json:"pruned"`
		Days   int   `json:"days"`
	}
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/prune?days=%d", days), struct{}{}, &resp)
	return resp.Pruned, err
}

// MetricsText — сырой текст /metrics бэкенда (публичный маршрут).
func (c *Client) MetricsText(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/metrics", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.HC.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("metrics: HTTP %d", resp.StatusCode)
	}
	return string(data), nil
}
