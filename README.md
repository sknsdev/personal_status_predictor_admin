# PSP Admin — веб-панель для personal_status_predictor

Браузерная админка поверх [personal_status_predictor_backend](https://github.com/sknsdev/personal_status_predictor_backend):
просмотр пользователей, их природных условий, индекса качества дня, оценок и прогнозов,
управление дайджестами, дозаполнением истории и обслуживанием системы.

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

- **Дашборд** — пользователи/снапшоты/оценки, здоровье источников (ok/errors по метрикам),
  hit-rate кэшей, топ маршрутов, состояние снапшотера и дайджестов.
- **Пользователи** — таблица с агрегатами: точка, таймзона, язык, настройка дайджеста,
  число оценок, последний снапшот и последняя оценка.
- **Карточка пользователя** —
  - индекс качества дня с разбивкой по факторам-штрафам;
  - погода сейчас (давление + тренд за 3 ч, влажность, ветер, УФ, световой день);
  - воздух и пыльца (CAMS + живая станция OpenAQ, если есть);
  - космическая погода (Kp, ИПГ) и земля (пожары FIRMS, сейсмика USGS);
  - сезонная норма месяца, относительно которой считается индекс;
  - прогноз на завтра: предсказание самочувствия (метод/уверенность/диапазон),
    погода завтра, состояние модели (пары, R² hold-out, MAE);
  - оценки со sparkline и история снапшотов;
  - действия: дозаполнить историю (backfill, до 92 дней), снапшот сейчас,
    настроить/выключить утренний дайджест (час + webhook),
    перевыпустить API-токен (показывается один раз), удалить пользователя (каскад).
- **Система** — форс-проход снапшотера по всем, retention-очистка снапшотов
  без оценок, полные таблицы метрик.

Flash-сообщения после действий передаются query-параметрами (`?m=код`, `?ft=текст`,
`?e=ошибка`); тексты — на русском.

## Архитектура

```
cmd/admin/main.go          — запуск, graceful shutdown
internal/config/config.go  — PSP_ADMIN_ADDR / PSP_API_URL / PSP_ADMIN_TOKEN / PSP_ADMIN_PASSWORD
internal/api/client.go     — типизированный клиент admin-API (X-Admin-Token)
internal/api/metrics.go    — парсер экспозиции Prometheus (psp_*)
internal/auth/auth.go      — сессии (in-memory, sliding TTL), блокировка перебора по IP
internal/web/web.go        — маршруты, authMW/originMW, хендлеры, шаблоны (embed)
internal/web/templates/    — layout + 4 страницы + login
internal/web/static/       — style.css
```

Админка не ходит в БД напрямую — только в admin-API бэкенда
(`/api/v1/admin/*`, см. README бэкенда и `/docs` Swagger UI).
