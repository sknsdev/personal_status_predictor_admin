# Admin upgrade contract (2026-12-17)

Цель: админка PSP (Go, stdlib-only) получает редизайн (Hallmark) и полное управление
данными пользователей: редактирование профиля/локации/уведомлений, пароль и OAuth-привязки,
создание/удаление пользователей, CRUD оценок, диагностика источников и продовых данных на
странице System. Бэкенд получает недостающие admin-эндпоинты.

База: `https://psp.fq3.ru` (API `https://psp.fq3.ru/api/v1`), заголовок `X-Admin-Token`.

## 1. Backend: новые admin-эндпоинты (все под `X-Admin-Token`)

Ошибки — как сейчас: `{"error":{"code":"...","message":"..."}}`, сообщения локализуются
через i18n (ru/en). Новые коды добавить в `internal/i18n` (ru и en):
`rating_not_found` («оценка не найдена» / "rating not found"), `email_required`
(«укажите email вместе с паролем» / "email is required with password"), при необходимости
`notify_hour_invalid`/`webhook_url_invalid` (или переиспользовать `hour_range`/`webhook_url_invalid`,
если они уже есть — свериться с `internal/api/notify.go`).

### 1.1 `GET /api/v1/admin/info`
```json
{
  "time": "2026-12-17T17:30:00Z",
  "public_url": "https://psp.fq3.ru",
  "oauth_enabled": ["yandex", "vk", "google"],
  "firms_enabled": true,
  "openaq_enabled": true,
  "retention_days": 120,
  "backfill_max_days": 92,
  "rate_rps": 5,
  "rate_burst": 20,
  "climate_years": 10,
  "snapshot_interval": "15m0s",
  "snapshot_poll": "5m0s",
  "snapshot_workers": 8,
  "seismic_radius_km": 1000,
  "fire_radius_km": 500,
  "fire_limit": 20,
  "openaq_radius_m": 25000,
  "db_ok": true
}
```
- `oauth_enabled` — только провайдеры, у которых заданы client id и secret (по `config`).
- `db_ok` — `store.Ping`/`SELECT 1`; при ошибке false (сам эндпоинт не падает, 200).
- Точные поля взять из `internal/config` и `cmd/server`; значения по умолчанию — как в проде.
- Дополнительно можно `"version"`/`"started_at"` (необязательно).

### 1.2 `POST /api/v1/admin/users` — создать пользователя
Тело:
```json
{"name":"Имя","latitude":55.75,"longitude":37.62,"locale":"ru","birth_date":"1990-05-01",
 "email":"a@b.c","password":"secret123"}
```
- `name` — обязателен, непустой после trim → иначе 400 `name_required` (как `POST /users`).
- `latitude`/`longitude` — опциональны, но только парой; иначе `invalid_coords`.
  Если не заданы — как `POST /users` (locality from IP/запрос? см. текущий createUser).
- `locale`, `birth_date` — опциональны; ошибки `birth_date_invalid`; sun_sign считается
  (как в `POST /users`).
- `email`+`password`: либо оба, либо ни одного. Только email → 400 `password_required`;
  только password → 400 `email_required`; email невалиден → `email_invalid`; пароль
  <8/ >72 байт → `password_too_short`/`password_too_long`; занят → 409 `email_taken`;
  пароль хранить bcrypt (тот же cost, что в auth). Тогда `HasPassword=true`.
- Занятый email без пароля запрещён (`email_taken`).
- Ответ: 201 — «голый» объект пользователя (как `POST /api/v1/users` / `/auth/register`:
  все поля User + `api_token` один раз). Без пароля email можно не задавать; если email
  задан без пароля — 409/400 `password_required` (рекомендуется 400).
- Если email не задан — `email` отсутствует (omitempty), `has_password=false`.

### 1.3 `PATCH /api/v1/admin/users/{id}` — частичное редактирование
RFC 7396-подобно: отсутствующее поле — не трогать; `null` (или `""` для строк) — очистить.
```json
{"name":"Новое имя","email":"x@y.z","latitude":55.1,"longitude":37.2,"locale":"en",
 "birth_date":"1990-05-01","notify_hour":9,"webhook_url":"https://example.com/hook"}
```
- `name`: если присутствует — непустой после trim, иначе 400 `name_required`.
- `email`: `null`/`""` → очистить; иначе валидировать (`email_invalid`), уникальность
  среди других (`email_taken`). Очистка email у пользователя с `password_hash` —
  считается ошибкой? Нет: разрешить (вход тогда только OAuth/без пароля — но
  has_password остаётся; предпочтительно разрешить, это admin).
- `latitude`,`longitude`: должны присутствовать парой; оба `null` → очистить локацию
  (`location_set=false`, tz/lat/lon обнуляются); оба числа → `validCoords`, пересчитать
  `timezone` по координатам (как в `PATCH /users/{id}`); один null или только одно поле →
  400 `invalid_coords`.
- `locale`: валидировать `i18n.Get(locale).Language` (неизвестное → 400 `locale_invalid`?
  см. `PATCH /users/{id}` — повторить его поведение).
- `birth_date`: `null`/`""` → очистить; иначе `birth_date_invalid`; пересчитать `sun_sign`.
- `notify_hour`: `null` → выключить дайджест (NotifyHour=nil); число 0..23 иначе 400
  `hour_range`; при установке часа без webhook_url — если webhook не задан, вернуть 400
  `webhook_required`? Нет: в `PATCH /users/{id}/notify` эти правила есть — повторить их
  точно (включение возможно только с webhook; проверить `notifyInput`/SetNotify).
- `webhook_url`: `null`/`""` → очистить (и, если нет часа, дайджест выкл); иначе url
  http(s) с хостом; ошибка — код из notify (`webhook_url_invalid`, свериться).
- Транзакционно/одним UPDATE (см. `store.UpdateUser` и соседние методы; можно добавить
  `UpdateUserAdmin(ctx,id, patch)`).
- Ответ 200 — «голый» объект пользователя (hideToken, как `POST .../notify`); 404 `user_not_found`.
- Комбинация `notify_hour`+`webhook_url` в одном PATCH валидируется как в `notifyInput`:
  включение часа без (нового или уже сохранённого) webhook — ошибка (`webhook_required`,
  как в user-эндпоинте — свериться с `notifyInput`), при `notify_hour=null` дайджест выкл.
- Частичный сбой валидации — 400 и никаких изменений.

### 1.4 `POST /api/v1/admin/users/{id}/password` — установить пароль
Тело `{"password":"secret123"}`. Требует авторизации админа, `current_password` НЕ нужен.
Валидация `passwordError`; bcrypt; `HasPassword=true`. Ответ 200 — «голый» объект
пользователя (hideToken).
(Можно переиспользовать helper `changePassword` с флагом skipCurrent.)

### 1.5 `POST /api/v1/admin/users/{id}/oauth/{provider}/unlink`
- Та же логика/коды, что `POST /api/v1/users/{id}/oauth/{provider}/unlink`:
  неизвестный провайдер → 400 `oauth_provider_unknown`; не привязан → 404 `oauth_not_linked`;
  последний способ входа → 400 `oauth_unlink_last_method`.
- Ответ 200 — «голый» объект пользователя (hideToken, как user-эндпоинт).

### 1.6 `POST /api/v1/admin/users/{id}/ratings` — создать/заменить оценку
Тело как `POST /api/v1/users/{id}/ratings`:
```json
{"value":75,"note":"…","rated_at":"2026-12-17T10:00:00Z","rated_for":"2026-12-17"}
```
- value 0..100 (`value_range`), note (лимит как в user-эндпоинте — повторить),
  rated_at optional RFC3339, rated_for optional YYYY-MM-DD (today/yesterday по TZ; иначе
  `rated_for_invalid`? свериться с `postRating` и повторить коды).
- store.UpsertRating; ответ 201 — «голой» объект Rating (как `POST /api/v1/users/{id}/ratings`),
  с `id`, `user_id`, `value`, `note`, `rated_at`, `rated_on`, `rated_for`. Одна оценка на
  местный день (upsert).

### 1.7 `DELETE /api/v1/admin/users/{id}/ratings/{ratingID}`
- Удалить оценку по id и user_id; нет такой → 404 `rating_not_found`.
- Ответ 200 `{"deleted": <ratingID>, "user_id": <id>}`.
- Нужен store-метод `DeleteRating(ctx, userID, ratingID)` (SQL `DELETE ... WHERE id=$1 AND user_id=$2`,
  проверка RowsAffected) + i18n `rating_not_found`.
- Влияние на rollup: `day_conditions` считается только из observations (оценки не входят) —
  пересчёт пар/дайджеста идёт live, отдельная денормализация не нужна. Убедиться тестом:
  создать оценку на день, удалить, проверить `GET /users/{id}/ratings` и `forecast`/`pairs`
  не падают.

### 1.8 Прочее
- Существующие эндпоинты не менять (обратная совместимость), кроме добавления полей
  `email`, `location_set`, `has_password`, `oauth_providers` в admin-представления
  пользователя (см. §3). Проверить, что `GET /admin/users/{id}` и `GET /admin/users`
  отдают `email` (не null → строка), `has_password`, `location_set`, `oauth_providers`.
- Тесты: httptest/фейковый store или интеграционные с `store` (как в `auth_handlers_test.go`).
- После зелёных тестов и `go vet ./...`: коммит в backend-репо (ветка current master),
  push, деплой на прод (как раньше: rsync/ssh → `cd ~/psp && docker compose up -d --build server`),
  smoke на https://psp.fq3.ru (info, create temp user → patch → password → rating create/delete →
  unlink/delete temp user; **не трогать users 1, 2, 10**). Отчитаться со списком
  коммитов, результатов и примеров ответов.

## 2. Admin repo: архитектура (после рефакторинга lead)

```
cmd/admin/main.go
internal/config/         config.go (PSP_ADMIN_ADDR, PSP_API_URL, PSP_ADMIN_TOKEN, PSP_ADMIN_PASSWORD, PSP_ADMIN_PASSWORD_HASH?, …)
internal/api/            client.go + admin_ext.go (типы/методы; shared — lead), metrics.go
internal/web/            web.go        — Server, New(), routes(), middleware, helpers, render, flash, userData
                         templates.go  — embed (`templates/*.html`, `static`), автообнаружение страниц, partials `_*.html`
                         dashboard.go  — страница Dashboard  (GET /)
                         users.go      — страница Users      (GET /users, POST /users, POST /users/{id}/delete)
                         user.go       — страница User       (GET /users/{id}, POST /users/{id}/…)
                         system.go     — страница System     (GET /system, POST /system/…)
                         login.go      — /login, /logout
internal/web/templates/  layout.html + partials/_*.html (shared: head, nav, flash, footer)
                         dashboard.html, users.html, user.html, system.html, login.html
internal/web/static/     style.css (плюс app.js при необходимости), любые файлы/подпапки — embed всей папки
docs/design-system.md    (design agent) + docs/admin-upgrade-contract.md
```
- `Server` хранит `client *api.Client`, `cfg`, `templates map[string]*template.Template`
  (`page → layout+partials+page`), `staticFS fs.FS` (sub `static/`), `funcs template.FuncMap`.
- `PageBase` (web.go, lead): `Title`, `Nav` ("dashboard"|"users"|"system" — уже заполняется
  в `baseOf` по пути), `Flash`, `FlashErr`, `NewToken`. В `flashText` уже есть коды:
  `backfill, snapshot, notify, notify_off, deleted, token, snapshot_all, prune, user_created,
  profile_saved, password_set, rating_saved, rating_deleted, oauth_unlinked, user_updated`
  (использовать в `redirect(..., "<код>", ...)`; произвольный текст — через `?ft=`).
- Каждая страница-файл регистрирует свои маршруты в `register<Section>(mux, s *Server)`,
  вызываемой из `routes()` в `web.go`. Редиректы/флеши (`s.redirect(w,r,url,msg)`,
  `s.flash`), `s.render(w, r, "user", data)` — общие, не менять сигнатуры без lead.
- Шаблоны: `{{template "layout" .}}` — layout вызывает `{{template "content" .}}`?
  Проще: layout.html — полный каркас, `{{template "content" .}}`; страницы определяют
  `{{define "content"}}…{{end}}`; `Clone()` + `ParseFS(layout, partials "_*.html", page)`.
- Владение файлами (не редактировать чужие файлы, кроме своего списка):
  - **lead**: `web.go`, `templates.go`, `internal/api/*`, `internal/config/*`, `cmd/admin/main.go`, `go.mod`, `docs/admin-upgrade-contract.md`, `docs/design-system.md` (после передачи), git.
  - **backend-admin-api**: только backend-репо `C:\git_projects\harness\personal_status_predictor` (+ деплой прода).
  - **design-shell**: `internal/web/templates/layout.html`, `internal/web/templates/_*.html`, `internal/web/templates/login.html`, `internal/web/static/*`, `docs/design-system.md`, `README.md` (раздел про дизайн/UI — по желанию).
  - **sec-dashboard**: `internal/web/dashboard.go`, `internal/web/templates/dashboard.html`.
  - **sec-users**: `internal/web/users.go`, `internal/web/templates/users.html`.
  - **sec-user**: `internal/web/user.go`, `internal/web/templates/user.html`.
  - **sec-system**: `internal/web/system.go`, `internal/web/templates/system.html`.
  - Общие `internal/web/web.go` — только lead; нужна новая общая функция — попросить lead.
- Библиотека API-клиента: `internal/api/admin_ext.go` (УЖЕ НАПИСАН lead; новые типы
  `AdminInfo`, `Rating` с `RatedFor`, `User` с Email/LocationSet/HasPassword/OAuthProviders/ApiToken,
  `OptString/OptInt/OptFloat` + `SomeStr/NullStr/SomeInt/NullInt/SomeFloat/NullFloat`,
  `CreateUserInput`, `PatchUserInput`, `RatingInput`, `Info/CreateUser/PatchUser/SetPassword/
  UnlinkOAuth/CreateRating/DeleteRating`, `CodeOf/IsCode`). Секционные агенты его только читают.
  Сигнатуры:
  ```go
  func (c *Client) Info(ctx context.Context) (*AdminInfo, error)
  func (c *Client) CreateUser(ctx context.Context, in CreateUserInput) (*User, error)
  func (c *Client) PatchUser(ctx context.Context, id int64, in PatchUserInput) (*User, error)
  func (c *Client) SetPassword(ctx context.Context, id int64, password string) (*User, error)
  func (c *Client) UnlinkOAuth(ctx context.Context, id int64, provider string) (*User, error)
  func (c *Client) CreateRating(ctx context.Context, id int64, in RatingInput) (*Rating, error)
  func (c *Client) DeleteRating(ctx context.Context, id, ratingID int64) error
  func IsCode(err error, code string) bool
  ```
  `PatchUserInput` — поля `OptString/OptInt/OptFloat` с тегом `omitzero`: не заданное поле
  не отправляется, `NullStr()/NullInt()/NullFloat()` → JSON `null`, `SomeStr(v)/SomeInt(v)/SomeFloat(v)` → значение.
- Коды возврата admin API: смотреть `internal/api/client.go` (`APIError{Code, Message, Status}`,
  `IsCode(err, code)` helper? добавить при необходимости).

## 3. Формат admin-пользователя (backend + клиент)
`GET /admin/users/{id}`, `GET /admin/users`, `POST/PATCH/DELETE admin/users…` → user object:
`id, name, email?, latitude, longitude, timezone, locale, location_set, birth_date?, sun_sign?,
notify_hour?, webhook_url?, has_password, oauth_providers[] (всегда массив; [] если нет),
api_token?, created_at, updated_at`. `api_token` — только в ответе `POST /admin/users` и
`POST /admin/users/{id}/token/reset` (и `POST /users`).

## 4. Дизайн (design-shell → docs/design-system.md)
- Hallmark pre-flight + ask-once + направление; затем `layout.html` (шапка/навигация/тёмная
  тема? — по направлению), `_partials`, `login.html`, `style.css`, опционально `app.js`
  (copy-to-clipboard, confirm-модалка, фильтры, табы).
- Обязательный контракт разметки для секционеров: CSS-переменные/классы, структура
  `{% block %}`-ов (навигация, flash, page-header, cards, tables, forms, buttons, badges,
  empty-state, code-block, stat, tabs), `data-*`-хуки для JS, как подключать partials.
- Не ломать имена полей форм, которые уже обрабатывают секционные хендлеры (см. раздел 5).
- После всего — визуальный QA всех страниц (снять скриншоты, прогнать sloplint/refcheck).

## 5. Секции: что уже есть (сохранить совместимость) и что добавить

### Dashboard (`/`, dashboard.go)
Сейчас: error (условия последнего пользователя), stats (users, observations, ratings,
last_obs, last_rating), metrics (Go runtime, rate buckets, cache hit, sources, snapshot,
digest), nav. Добавить: overview-карточки, состояние фоновых вещей (последний снапшот,
refresh-кнопки, ссылки), активность/последние действия (если бэкенд отдаёт —
можно из /admin/users: last_obs_at/last_rating_at), health (если info.db_ok), быстрый
поиск/переход к пользователю. Источники данных: клиентские методы + MetricsText/Info
(Info может быть недоступен до деплоя backend — деградировать).

### Users (`/users`, users.go)
Сейчас: список (список пользователей из /admin/users + форма пер-пользовательских
действий: backfill, snapshot, delete? см. текущий шаблон), ошибки, флеши, удаление.
Добавить: поиск/фильтр (name/email/id, только с оценками, без локации, без пароля),
сортировка, пагинация?, колонки Email, Ratings, Last obs/rating, Sign-in methods,
создание пользователя (форма POST /users: name, email, password, latitude, longitude,
locale, birth_date, при желании TZ), быстрые действия (открыть, snapshot, backfill,
reset token, delete с подтверждением). Для списка можно агрегировать из /admin/users
(count + items; детали по каждому — не обязательны). Создание — через `CreateUser`.

### User (`/users/{id}`, user.go)
Сейчас: профиль, токен/reset, условия+прогноз, история, оценки, снапшоты, backfill,
notify, OAuth. Добавить:
- Редактирование профиля (PATCH /users/{id}): name, email, locale, birth_date,
  location (lat/lon; есть кнопка «очистить локацию» — шлёт null-пару), notify_hour,
  webhook_url; кнопки Save/Reset; понятные ошибки.
- Пароль: установить/сменить (POST /users/{id}/password; `HasPassword` — подсказка).
- OAuth: список провайдеров с кнопками «Отвязать» (POST /users/{id}/oauth/{provider}/unlink)
  и объяснением кодов ошибок.
- Оценки: добавить/изменить (POST /users/{id}/ratings: value, note, rated_at/rated_for)
  и удалить (DELETE /users/{id}/ratings/{ratingID}) с подтверждением; список с
  rated_for/note; пагинация/limit.
- Условия/прогноз/история — оставить/улучшить (табы/группировка, пустые состояния).
- API token — copy-to-clipboard, скрытие по умолчанию, reset.
- Быстрые действия: snapshot, backfill (дни валидировать 1..92), notify, delete.
Использовать методы из `internal/api/admin_ext.go`. Форма «сохранить всё» не должна
требовать перезагрузки; ошибки — flash/инлайн.

### System (`/system`, system.go)
Сейчас: метрики (raw/сводка), глобальные действия (snapshot, prune).
Добавить: диагностика и управление — системная информация (GET /admin/info: окружение,
фичи (oauth/firms/openaq), лимиты, snapshot/timeouts, db_ok), источник-метрики
(`/metrics`: psp_source_fetches_total по источникам, psp_snapshot_*, psp_cache_*,
psp_http_* — сводка/таблица), действия с объяснением последствий: глобальный snapshot,
prune (дни 1..retention_days?), backfill для пользователя? (на странице System можно
только глобальные; per-user — в User), «обновить метрики» (авто-рефреш/кнопка),
последний снапшот/ошибки источников (из metrics), healthz-статус, и т.п. Источники:
`MetricsText` (парсинг prometheus-текста — см. metrics.go) + `Info` + `Stats`/`Users`.

## 6. Процесс и проверка
- Каждый агент работает в своём наборе файлов; перед началом — `go build ./...` должен
  быть зелёным (lead гарантирует после scaffold).
- Локальный запуск: `PSP_ADMIN_ADDR=:808N`, `PSP_API_URL=https://psp.fq3.ru`,
  `PSP_ADMIN_TOKEN`/`PSP_ADMIN_PASSWORD` из `C:\git_projects\harness\personal_status_predictor\deploy\.env`,
  `go run ./cmd/admin`; вход `POST /login` (form `password=…`, `next=…`), cookie `psp_admin`.
  Скриншоты — через Hallmark capture (Chrome) или curl-проверки HTML.
- Прод-данные: users 1, 2, 10 — НЕ трогать. Для проверок create/patch/password/rating/
  unlink/delete создавать временного пользователя через `POST /admin/users` и удалять
  его в конце; проверять отсутствие «хвостов».
- Не коммитить и не пушить admin-репо агентам — это делает lead после ревью
  (backend-admin-api коммитит/пушит только backend-репо).
- Не менять `go.mod` без необходимости (stdlib-only; новые зависимости запрещены).
- Отчёт агента: файлы, что сделано, как проверено (команды/результаты), риски,
  что осталось.
