# PSP Admin — веб-панель для personal_status_predictor

Браузерная админка поверх [personal_status_predictor_backend](https://github.com/sknsdev/personal_status_predictor_backend):
просмотр, создание и редактирование пользователей (профиль, локация, пароль, OAuth,
оценки), их природных условий, индекса качества дня и прогнозов, управление
дайджестами, дозаполнением истории и обслуживанием системы.

Стек: **Go + стандартная библиотека** (`html/template`, `embed`) — без npm, без фреймворков.

## Безопасность

- **Вход по паролю**: `PSP_ADMIN_PASSWORD` (если не задан — используется значение
  `PSP_ADMIN_TOKEN`). Сессия — HttpOnly-cookie на 12 часов (sliding), stateless-токен
  в URL больше не используется.
- Сравнение пароля — постоянное время (`subtle`); промахи замедлены (600 мс).
- **Anti-bruteforce**: после 5 неверных паролей IP блокируется (30 с, удвоение до 15 мин).
- **CSRF-щит**: POST с чужим `Origin` отклоняется (403) + `SameSite=Lax` cookie.
- Токен админ-API (`PSP_ADMIN_TOKEN`) живёт **только на сервере админки** и проксируется
  бэкенду в заголовке `X-Admin-Token` — в браузер не попадает.
- Все мутирующие действия — POST-формы; удаление с подтверждением.
- `/logout` в шапке завершает сессию.

## Адреса

| Что | Адрес |
|---|---|
| Админ-панель (боевая) | `https://adminpsp.fq3.ru` |
| Backend API (боевой) | `https://psp.fq3.ru` |
| Локальный запуск | `http://localhost:8081` → `http://localhost:8080` |

Публичные адреса работают только по HTTPS: реверс-прокси терминирует TLS и
передаёт `X-Forwarded-Proto: https`, поэтому cookie сессии получает `Secure`
автоматически. В docker-стеке админка ходит во внутренний backend по
`http://server:8080` (см. `personal_status_predictor/deploy/docker-compose.yml`).

## Запуск

Боевая панель: `https://adminpsp.fq3.ru` → вход по `PSP_ADMIN_PASSWORD`.

Локально (backend на `http://localhost:8080`):

```bash
# бэкенд уже работает на :8080 (personal_status_predictor, .env с PSP_ADMIN_TOKEN)
$env:PSP_ADMIN_TOKEN  = "e8e64060e46a2f90c4e5703fbb4f45c5"  # из .env бэкенда
$env:PSP_ADMIN_PASSWORD = "<пароль для входа в панель>"      # или не задавайте = PSP_ADMIN_TOKEN
$env:PSP_API_URL      = "http://localhost:8080"              # иначе боевой https://psp.fq3.ru
go run ./cmd/admin
# → http://localhost:8081 → редирект на /login
```

| Переменная          | По умолчанию            | Смысл                                     |
|---------------------|-------------------------|-------------------------------------------|
| `PSP_ADMIN_ADDR`    | `:8081`                 | адрес админки                             |
| `PSP_API_URL`       | `https://psp.fq3.ru`    | базовый URL бэкенда (локально — `http://localhost:8080`) |
| `PSP_ADMIN_TOKEN`   | — (обязателен)          | токен admin-API бэкенда                   |
| `PSP_ADMIN_PASSWORD`| = `PSP_ADMIN_TOKEN`     | пароль входа в панель                     |

## Страницы

Дизайн-система — «Ночной журнал обсерватории» (тёмная хвойная бумага, пергаментные
чернила, латунный акцент; без внешних шрифтов и запросов): см.
[`docs/design-system.md`](docs/design-system.md). Контракт обновления админки —
[`docs/admin-upgrade-contract.md`](docs/admin-upgrade-contract.md).

- **Дашборд** (`/`) — обзор одним экраном: KPI (пользователи, наблюдения, оценки,
  свежесть данных), health-бейджи (бэкенд, БД, свежесть, ошибки источников),
  последние пользователи и активность за 24 ч, фоновые процессы (снапшотер,
  дайджесты, расписание из `/admin/info`), внешние источники (ok/ошибки и доля
  ошибок), кэши агрегатора (hit rate), топ HTTP-маршрутов, окружение и процесс
  (Go runtime: горутины, heap/RSS, GC, CPU), алерты. При недоступном `/admin/info`
  деградирует до notice, не падая.
- **Пользователи** (`/users`) — серверный поиск (`q`: имя/email/id), фильтры
  (`filter`: все / с оценками / без локации / без пароля / с OAuth), сортировка
  (`sort`: id/name/ratings/last_activity, `dir`) с сохранением в URL; колонки:
  локаль, локация, способ входа (пароль/OAuth/только токен), оценки, активность.
  **Создание пользователя** (`POST /users`): имя, email+пароль (опционально),
  координаты, локаль, дата рождения; ошибки API показываются понятным текстом и
  сохраняют введённые значения; после успеха — карточка с одноразовым API-токеном.
- **Карточка пользователя** (`/users/{id}`) — вкладки:
  - **Профиль** — имя, email, локаль, дата рождения, координаты (включая очистку
    локации), час дайджеста и webhook (`PATCH /admin/users/{id}`);
  - **Доступ** — установка/смена пароля, привязка OAuth-провайдеров
    (yandex/vk/google) и отвязка, перевыпуск API-токена (показывается один раз),
    удаление пользователя (каскад);
  - **Оценки** — добавление/замена оценки за день (значение, заметка, дата,
    время), список со sparkline и удаление (`POST`/`DELETE /admin/users/{id}/ratings`);
  - **Наблюдения** — индекс качества дня с факторами, погода сейчас, воздух и
    пыльца, космическая погода и земля, сезонная норма, прогноз на завтра,
    история снапшотов; действия: дозаполнить историю (backfill, до 92 дней),
    снапшот сейчас, настроить/выключить дайджест;
  - **Сервис/история** — служебные сведения и оставшиеся действия.
- **Система** (`/system`) — диагностика: системная информация из `/admin/info`
  (URL, `db_ok`, OAuth-провайдеры, FIRMS/OpenAQ, лимиты retention/backfill/rate/
  climate, расписание снапшотера, радиусы), источники (ok/ошибки/доля ошибок),
  кэши и hit rate, снапшот и дайджест, HTTP-маршруты (ошибки/латентность),
  runtime бэкенда (goroutines, heap, GC, uptime, RSS/CPU), глобальные действия:
  форс-проход снапшотера по всем и retention-очистка снапшотов без оценок
  (лимит окна — retention из конфига), полные таблицы метрик.

Flash-сообщения после действий передаются query-параметрами (`?m=код`, `?ft=текст`,
`?e=ошибка`); тексты — на русском. Admin-клиент шлёт `Accept-Language: ru`, поэтому
ошибки бэкенда (включая `rate_limited`) приходят локализованными.

## Архитектура

```
cmd/admin/main.go             — запуск, graceful shutdown
internal/config/config.go     — PSP_ADMIN_ADDR / PSP_API_URL / PSP_ADMIN_TOKEN / PSP_ADMIN_PASSWORD
internal/api/client.go        — типизированный клиент admin-API (X-Admin-Token, Accept-Language: ru)
internal/api/admin_ext.go     — новые admin-методы (info, create/patch, password, oauth unlink, ratings)
internal/api/metrics.go       — парсер экспозиции Prometheus (psp_*)
internal/auth/auth.go         — сессии (in-memory, sliding TTL), блокировка перебора по IP
internal/web/web.go           — Server, маршруты, authMW/originMW/logMW, PageBase, flash/redirect
internal/web/templates.go     — embed шаблонов/статики, автообнаружение страниц и partials
internal/web/login.go         — /login, /logout, сессионная cookie
internal/web/dashboard.go     — страница «Дашборд» (данные + хендлер)
internal/web/users.go         — список/поиск/фильтры/сортировка + создание пользователя
internal/web/user.go          — карточка пользователя и все действия с ней
internal/web/system.go        — страница «Система» и глобальные действия
internal/web/templates/       — layout.html, partials _*.html, страницы + login.html
internal/web/static/          — style.css, app.js (progressive enhancement), favicon.svg
docs/                         — контракт обновления, дизайн-система, QA-отчёт
```

Каждая страница — отдельный файл `internal/web/templates/<name>.html` с
`{{define "content"}}`; новый файл автоматически становится доступен через
`s.render(w, "<name>", data)` (partials — `_*.html`). Шаблоны и статика зашиты в
бинарь через `go:embed` — фронтенд-сборка не нужна.

Админка не ходит в БД напрямую — только в admin-API бэкенда
(`/api/v1/admin/*`, см. README бэкенда и `/docs` Swagger UI).
