# Дизайн-система админ-панели PSP — «Ночной журнал обсерватории»

Контракт для секционеров (`dashboard.html`, `users.html`, `user.html`, `system.html`). Владелец: design-shell. Файлы оболочки: `internal/web/templates/layout.html`, `_head.html`, `_nav.html`, `_flash.html`, `_footer.html`, `_confirm.html`, `login.html`; стили `internal/web/static/style.css`; поведение `internal/web/static/app.js`; иконка `static/favicon.svg`.

## 1. Направление

**Идея:** пульт наблюдений как ночной бортовой журнал маленькой обсерватории. Тёмная хвойная бумага, пергаментные чернила, латунный сигнал, серифные заголовки (Georgia) и моно-показания (Cascadia Mono / Consolas). Плотность — главный приём: таблицы, панели с волосяными линиями, цифры в табличном наборе, спокойные бейджи. Никаких внешних запросов: только системные/локальные шрифты, без CDN, картинок и веб-шрифтов.

- **Тема:** только тёмная (`color-scheme: dark`), переключателя темы и `data-theme` нет. Светлой темы в объёме нет.
- **Палитра (hex, все — через токены `--color-*`):**
  - фон `#0F1917`, поверхность панели `#15221F`, приподнятая/поле `#1B2B27`, hover `#223530`, колодец `#0B1412`;
  - линии: волос `#2A3B37`, сильная `#3C514C`, край поля `#7E948C`;
  - текст: `#EFE9DB` (ink), `#C6D0C8` (ink-2), `#9AAEA6` (muted);
  - латунь-акцент `#E7B45D` (hover `#F2C373`, ink на акценте `#1E1607`, soft `#2B2416`, line `#5C4A2A`), ссылка `#EFC77D`;
  - статусы: ok `#83CDA0` / bg `#132A20` / line `#2E5B44`; bad `#F08A78` / bg `#2E1815` / line `#6A3A32` / ink `#1D0C09`; info `#8FC7D2` / bg `#13262A` / line `#2D5860`; warn = латунь;
  - фокус `#F6CB7C`, выделение `#3A5049`, оверлей `rgba(5, 10, 9, 0.72)`.
- **Типографика:** display — Georgia / Times New Roman / serif (только заголовки страниц, логин, бренд; вес 700); body/UI — Segoe UI / system-ui / sans-serif (400, 600); mono — Cascadia Mono / Consolas / monospace (цифры-показания, код, токены, ID в таблицах). Веса: 400, 600, 700. ЗАГЛАВНЫЕ буквы, tracked-caps, «eyebrow» над заголовком — запрещены. Заголовки и подписи — в предложении.
- **Формы:** радиусы `--radius-sm` 6px (контролы), `--radius-md` 10px (панели/карточки), `--radius-lg` 14px (диалог), `--radius-pill` 999px (только бейджи/полосы). Тени не используются: панели и диалог отделяются волосяной линией и оверлеем (диалог — без drop-shadow). Кнопки/поля — 36px высотой (`.btn--sm` 30px), на touch — 44px.
- **Ритм:** `--space-1..10` = 4, 8, 12, 16, 20, 24, 32, 40, 48, 64px (плюс `--space-0-5` 2px, `--space-1-5` 6px, `--space-2-5` 10px). Между верхнеуровневыми блоками страницы отступы задаёт `.container` (flex gap 24px), не добавляйте свои внешние margin.

## 2. Каркас страницы и partials

`layout.html` — полный документ. Он вызывает partials: `{{template "head" .}}`, `{{template "nav" .}}`, `{{template "flash" .}}`, `{{template "footer" .}}`, `{{template "confirm" .}}`. Каждая страница — только `{{define "content"}}…{{end}}` (без `<html>`, `<head>`, `<body>`, без собственных `<script>`/`<style>`/`<link>`).

```html
{{define "content"}}
<header class="page-header">…</header>
<div class="stats">…</div>
<section class="panel">…</section>
{{end}}
```

Правила:
- Верхнеуровневые элементы `content` — прямые дети `.container` (flex-колонка с gap 24px): `.page-header`, `.stats`, `.grid2`, `.grid3`, `.panel`, `.tabs`, `.empty-state`, `.notice`. **Не оборачивайте всё в один `<div>`** — иначе пропадут отступы между блоками.
- Внутри `.panel`/`.tab-panel`/`.stack` интервалы — только через классы (`.stack`, `.form`, `.grid2`, `.panel__head`, `dl.kv`, `.meta-row`) или `--space-*`; не используйте инлайновые `style="…"` (кроме `style="--value: 62%"` у `.meter__fill`).
- В `content` страницы ровно один `<h1>` с классом `.page-title` (на `/login` — свой). Уровни заголовков не перепрыгивать: h1 → h2 (`.panel__title`) → h3.
- Ссылки на другие страницы — обычные `<a href="…">`; POST-действия — `<form method="post" action="…">` с `<button class="btn …">`. Не используйте `<a>` для POST.
- Flash-сообщения и `NewToken` выводятся самим layout над `content` — страницам их выводить не нужно.
- `PageBase.Nav` заполняется сервером; активный пункт меню подсвечивается в `_nav.html` (`aria-current="page"`). Страницам ничего передавать не нужно.

## 3. Компоненты (канонические классы)

### 3.1 Page header
```html
<header class="page-header">
  <div class="page-header__main">
    <div class="page-heading">
      <h1 class="page-title">Пользователи</h1>
      <span class="badge badge--info">12</span>
    </div>
    <p class="page-sub">Кто получает прогноз и как с ним связаться.</p>
    <div class="meta-row"><span>Обновлено 17:42</span><span>Источник: psp.fq3.ru</span></div>
  </div>
  <div class="page-actions">
    <a class="btn" href="/users?sort=activity">Активные</a>
    <a class="btn btn--primary" href="#create-user">Новый пользователь</a>
  </div>
</header>
```
`.page-header` (flex, wrap), `.page-header__main` (колонка, gap 8px, max 72ch), `.page-heading` (flex wrap для h1 + бейджи), `.page-title` (Georgia 30px/1.15, 26px на мобильном), `.page-sub` (16px muted, до 68ch), `.page-actions` (flex wrap gap 8px), `.meta-row` (flex wrap, gap 2px 16px, 13px muted; **без `·`-разделителей** — их роль играет gap).

### 3.2 Панели и сетки
```html
<section class="panel" aria-labelledby="p-title">
  <div class="panel__head">
    <div>
      <h2 class="panel__title" id="p-title">Сводка</h2>
      <p class="panel__sub">За последние 24 часа</p>
    </div>
    <span class="panel__meta">UTC</span>
  </div>
  …тело…
  <div class="panel__foot">…</div>
</section>
```
- `.panel` — поверхность `--color-surface`, линия, радиус 10px, padding 20px (16px на мобильном). Прямой `<h2>` внутри панели тоже стилизован (18px, 600, отступ 12px), но `.panel__title` предпочтителен.
- `.panel--danger` — опасная зона (рамка `--color-bad-line`, заголовок `--color-bad`).
- `.panel__head` (flex space-between, gap 12px, margin-bottom 16px), `.panel__title` (h2 18px/1.3, 600, margin 0), `.panel__sub` (13px muted, margin 4px 0 0), `.panel__meta` (12px muted, mono, nowrap), `.panel__foot` (сверху волос, padding-top 12px, margin-top 16px, 12.5px muted).
- `.grid2` (2 колонки `minmax(0,1fr)`, gap 20px, схлопывается в 1 колонку ≤900px), `.grid3` (3 колонки, gap 16px, ≤1100px → 2, ≤760px → 1). Алиасы: `.grid-2`, `.grid-3`. Не оставляйте «сироту» в последнем ряду.
- `.stack` (flex-колонка, gap 16px), `.stack--sm` (gap 8px), `.row` (flex wrap, align center, gap 8px), `.row--between` (space-between), `.actions` (flex wrap, gap 8px), `.toolbar` (flex wrap, space-between, align center, gap 12px), `hr`/`.divider` — волос.

### 3.3 Показатели (KPI)
```html
<div class="stats">
  <div class="stat"><span class="stat__label">Пользователи</span><span class="stat__value">12</span><span class="stat__meta">2 с паролем</span></div>
  <div class="stat stat--accent"><span class="stat__label">Оценок за сутки</span><span class="stat__value">34</span><span class="stat__meta">средняя 6,8</span></div>
  <div class="stat stat--bad"><span class="stat__label">Ошибок источников</span><span class="stat__value">1</span><span class="stat__meta">USGS</span></div>
</div>
```
`.stats` — grid `repeat(auto-fit, minmax(170px, 1fr))`, gap 12px. `.stat` — панель-плитка (surface, линия, радиус 10, padding 16px, flex-колонка gap 4px). `.stat__value` — mono 30px/1.1, tabular-nums, ink; `.stat__label` — 12.5px muted; `.stat__meta` — 12px muted. Тона: `.stat--accent` (значение латунь; не больше одного на экран), `.stat--ok`, `.stat--bad` (значение цветом статуса). Если плитка — ссылка: `<a class="stat" href="…">` (hover-состояние предусмотрено). Алиасы: `.kpi-grid` = `.stats`, `.kpi` = `.stat`.

### 3.4 Таблицы
```html
<div class="table-wrap" role="region" aria-label="Пользователи" tabindex="0">
  <table class="table">
    <thead><tr><th scope="col">Пользователь</th><th scope="col">Статус</th><th scope="col" class="num">Оценок</th></tr></thead>
    <tbody>
      <tr>
        <td><a href="/users/1">Иван</a><br><span class="muted">id 1</span></td>
        <td><span class="badge badge--ok">Пароль задан</span></td>
        <td class="num">12</td>
      </tr>
    </tbody>
  </table>
</div>
```
- `.table-wrap` — горизонтальная прокрутка на узких экранах (`overflow-x:auto`); дайте `role="region"` + `aria-label` + `tabindex="0"` (app.js продублирует автоматически, если атрибутов нет и таблица переполняется). Страница целиком по горизонтали не скроллится.
- `.table` — 100% ширины, `border-collapse: collapse`, 13px; `th` — 12px, muted, 600, **в предложении**, `white-space: nowrap`, снизу линия `--color-line-strong`; `td` — 13px, ink/ink-2, padding 9px 12px, снизу волос; первая/последняя колонки без бокового padding (выключка по краям панели). Заголовочные ячейки с числами — `th.num`.
- `.num` — mono, tabular-nums, right, nowrap (числа, ID, даты). `.tnum` — sans tabular-nums. `.nowrap`.
- Для кликабельных строк — `.table--hover` (hover-фон строки). Если таблица пустая — не рисуйте пустую таблицу, покажите `.empty-state` вместо неё. Если ошибка загрузки — `.notice notice--bad` вместо/над таблицей.
- `.table--compact` — padding 6px 10px, 12.5px.

### 3.5 Бейджи
```html
<span class="badge">Нет данных</span>
<span class="badge badge--ok">Подключён</span>
<span class="badge badge--warn">Пароль не задан</span>
<span class="badge badge--bad">Ошибка</span>
<span class="badge badge--info">Telegram</span>
<span class="badge badge--accent">Админ</span>
```
Pill, 12px/600, padding 1px 8px, рамка 1px, nowrap. Тона: `--ok`, `--warn` (латунь), `--bad`, `--info` (прохладный), `--accent` (латунь, как warn). Без точек-индикаторов перед текстом. Алиасы: `.badge-ok`, `.badge-warn`, `.badge-bad`, `.badge-info`, `.badge-accent` работают так же.

### 3.5a Фильтры-чипы (не табы)
Для серверных ссылок-фильтров (`/users?filter=…`): ряд пилюль-ссылок с счётчиком. Активная — `aria-current="true"` (НЕ `"page"`: `"page"` зарезервирован за активным пунктом основной навигации в `_nav.html`; на странице ровно один `aria-current="page"`), мягкая латунная подложка. Не путать с `.tabs`: чипы — независимые ссылки-фильтры, переносятся по строкам; табы — один переключаемый набор панелей.
```html
<nav class="chips" aria-label="Фильтр пользователей">
  <a class="chip" href="/users" aria-current="true">Все <span class="chip__count">12</span></a>
  <a class="chip" href="/users?filter=rated">С оценками <span class="chip__count">8</span></a>
  <a class="chip" href="/users?filter=no-password">Без пароля <span class="chip__count">3</span></a>
</nav>
```
`.chips` (flex wrap, gap 8px), `.chip` (30px, pill, 12px/600, surface, muted → hover ink/surface-2), `.chip[aria-current]` (accent-soft/accent-line/accent; селектор по наличию атрибута, значение не важно), `.chip__count` (mono tabular, muted; у активного — accent). Без JS. Если фильтр сделан кнопкой (`<button type="button">`), а не ссылкой, допустим `aria-pressed="true"`; для `<a href>` корректен только `aria-current="true"` (`aria-pressed`/`aria-selected` на ссылке невалидны).

### 3.5b Сортируемые заголовки таблицы
```html
<th scope="col" aria-sort="ascending"><a class="sort-link" href="/users?sort=id&amp;dir=desc">ID<span class="sort-ind" aria-hidden="true">↑</span></a></th>
```
`.sort-link` — ссылка без подчёркивания, цвет наследует muted; активный столбец (`th[aria-sort="ascending"|"descending"]`) — ink; `.sort-ind` — латунная стрелка `↑`/`↓` (отдельный `span aria-hidden="true"`, не в тексте ссылки) и не более одной стрелки на ячейку. `aria-sort` ставьте только на активный `th` (или `aria-sort="none"` на остальных сортируемых).

### 3.6 Кнопки и ссылки
```html
<button class="btn btn--primary" type="submit">Сохранить</button>
<a class="btn" href="/users">К списку</a>
<button class="btn btn--ghost" type="button">Отмена</button>
<button class="btn btn--danger" type="submit">Удалить</button>
<button class="btn btn--primary btn--block" type="submit">Войти</button>
```
- `.btn` — вторичная (surface-2, рамка line-strong, ink), высота 36px; `.btn--primary` — латунная заливка, ink `--color-accent-ink` (один основной CTA на экран/панель); `.btn--danger` — заливка bad, тёмный ink (только для разрушительных действий, обычно в подтверждении); `.btn--danger-ghost` — прозрачная с красным текстом (для «Удалить» в плотной строке таблицы, чтобы не плодить красные заливки); `.btn--ghost` — прозрачная, muted → ink; `.btn--sm` — 30px, 12px; `.btn--block` — width 100%.
- На `<a>` кнопочные классы работают (underline снимается). Обычные текстовые ссылки — обычный `<a>` (латунь, подчёркивание); `.link` — то же явно, если ссылка внутри текста.
- **Никогда** не ставьте `→`/`←`/`×` символом к тексту ссылки/кнопки; для «назад» — `.btn.btn--ghost` с текстом («К списку»). Стрелки-иконки — только inline SVG с `aria-hidden="true"` и без текстовой склейки.
- Состояния (hover/active/disabled/focus-visible) уже в CSS. Для занятости используйте `aria-busy="true"` на форме, не отключайте кнопку вручную.
- Алиасы: `.btn-primary`, `.btn-danger`, `.btn-ghost`, `.btn-sm`.

### 3.7 Формы
```html
<form class="form" method="post" action="/users/1/notify">
  <div class="form-grid">
    <div class="field">
      <label class="field__label" for="hour">Час уведомления <span class="field__opt">UTC, 0–23</span></label>
      <input class="input input--num" id="hour" name="hour" type="number" min="0" max="23" value="9" required aria-describedby="hour-hint">
      <p class="field__hint" id="hour-hint">Когда присылать прогноз.</p>
    </div>
    <div class="field">
      <label class="field__label" for="webhook_url">Webhook</label>
      <input class="input" id="webhook_url" name="webhook_url" type="url" value="" placeholder="https://…" aria-describedby="webhook-hint">
      <p class="field__hint" id="webhook-hint">Оставьте пустым, чтобы отключить.</p>
    </div>
    <div class="field field--full">…textarea / полный ряд…</div>
  </div>
  <div class="form-actions">
    <button class="btn btn--primary" type="submit">Сохранить</button>
    <a class="btn btn--ghost" href="/users/1">Сбросить</a>
  </div>
</form>
```
- `.form` — flex-колонка gap 16px; `.form--narrow` — max-width 420px; `.form-grid` — 2 колонки (gap 16px 20px), ≤720px одна; `.field--full` — на всю ширину; `.form-row` — горизонтальный ряд для коротких форм-фильтров: flex wrap, `align-items: flex-end`, gap 12px; поля внутри `flex: 1 1 160px`, кнопка `flex: 0 0 auto`. В `.form-row` не используйте подсказки (иначе кнопка съедет вниз).
- `.field` — flex-колонка gap 6px, `min-width: 0`. `.field__label` — 13px, 600, `--color-ink-2`; `.field__opt` — muted, 400; `.field__hint` — 12px muted, **резервирует одну строку** (`min-height: 1.5em`); `.field__error` — 12px bad. Ошибка поля: `aria-invalid="true"` на контроле + `<p class="field__error" id="…-err">…</p>`; подсказка и ошибка — в одном слоте (не дублируйте).
- Контролы `.input`, `.select`, `.textarea` (и голые `input`/`select`/`textarea` тоже стилизованы): высота 36px, фон `--color-surface-2`, рамка 1px `--color-field-line`, радиус 6px, 14px, ink; focus — outline 2px `--color-focus`; invalid — рамка bad. `.textarea` — min-height 96px, resize vertical. `.input--num` — 8ch, mono, tabular. `.input--short` — 14ch. `.select` — нативный вид (color-scheme: dark). `.input-group` — flex gap 8px, поле растягивается (для webhook + кнопка).
- `.form-actions` — flex wrap, gap 8px, margin-top 4px.
- Чекбоксы: `<label class="check"><input type="checkbox" name="…" value="1"><span>Текст</span></label>`; радиокнопки — так же. `accent-color` латунный.
- Не используйте placeholder как подпись: подпись — всегда `<label class="field__label">`.
- Поиск/фильтр (GET): `<form class="form-row" method="get" action="/users" role="search">` + `.field` с `<input class="input" type="search" name="q">`, `<select class="select" name="sort">`, `<button class="btn" type="submit">Найти</button>`; состояние в URL (GET), без JS-зависимости. Сброс — `<a class="btn btn--ghost" href="/users">Сбросить</a>`.

### 3.8 Табы (секции пользователя)
```html
<div class="tabs" data-tabs>
  <div class="tabs__list" role="tablist" aria-label="Разделы пользователя">
    <a class="tab" id="tab-profile" href="#panel-profile" role="tab" data-tab="profile" aria-controls="panel-profile" aria-selected="true">Профиль</a>
    <a class="tab" id="tab-ratings" href="#panel-ratings" role="tab" data-tab="ratings" aria-controls="panel-ratings" aria-selected="false">Оценки</a>
  </div>
  <section class="tab-panel" id="panel-profile" role="tabpanel" data-tab-panel="profile" aria-labelledby="tab-profile">
    <div class="grid2">…панели…</div>
  </section>
  <section class="tab-panel" id="panel-ratings" role="tabpanel" data-tab-panel="ratings" aria-labelledby="tab-ratings">
    <section class="panel">…</section>
  </section>
</div>
```
- Без JS видны все панели, ссылки работают как якоря. С JS (`app.js`): активна одна панель (по `aria-selected="true"` / hash / первая), остальные получают `hidden`; `aria-selected` и `tabindex` обновляются, стрелки ←/→/Home/End переключают, hash в URL обновляется (`history.replaceState`, query сохраняется).
- **Hash после POST-редиректов:** `redirect()` в Go сохраняет фрагмент (`/users/1?m=rating_saved#panel-access`). `app.js` при загрузке открывает вкладку по `location.hash`, если hash совпадает с `id` панели (`#panel-access`), `id` вкладки (`#tab-access`) или `data-tab`-ключом; при переключении пишет `#panel-…` в URL. Поэтому id панелей/вкладок должны быть стабильными: `panel-profile`, `panel-access`, `panel-ratings`, `panel-observations`, `panel-service` (и т.п.), `data-tab` = `profile`, `access`, … . Слушайте `hashchange`?
- Внутри `.tab-panel` панели идут с gap 20px; `.tab` — кнопка-вкладка: 13px, 600, muted, нижняя линия 2px прозрачная → латунь у активной; активная — ink. `.tabs__list` скроллится по горизонтали на узких экранах (`overflow-x: auto`, теперь это фокус-регион с `role="tablist"`).
- Альтернатива без JS: серверные вкладки `?tab=…` — те же `.tabs__list`/`.tab` с `aria-current="true"` у активной и без `role="tab"`/`data-tabs` (не `"page"` — он только у навигации).
- Не делайте вкладками то, что должно быть видно сразу (здоровье/ошибки); вкладки — для длинных разделов карточки пользователя.

### 3.9 dl / kv, meta
```html
<dl class="kv kv--ruled">
  <dt>ID</dt><dd>42</dd>
  <dt>Часовой пояс</dt><dd>Europe/Moscow</dd>
  <dt>Токен</dt><dd><code>psp_…</code></dd>
</dl>
```
`.kv` — grid `minmax(7rem, max-content) minmax(0,1fr)`, row-gap 6px, column-gap 16px; `dt` 13px muted; `dd` 14px ink, `overflow-wrap: anywhere`, margin 0. `.kv--ruled` — строки с нижней волосяной линией (`dt, dd` padding-block 7px), последняя строка без линии. Алиас: `dl.facts`. `.meta-row` — см. 3.1.

### 3.10 Код, токен, копирование
```html
<pre class="code-block"><code>{"status":"ok", …}</code></pre>

<div class="copy-field">
  <code class="copy-value" id="api-token">psp_…</code>
  <button type="button" class="btn btn--sm" data-copy-target="#api-token" hidden>Скопировать</button>
</div>
```
- Инлайновый `<code>` — mono, фон surface-2, радиус 4px, 12.5px; в `.code-block` — без фона/рамки, наследует.
- `.code-block` — тёмный колодец `--color-well`, рамка, радиус 10px, padding 14px 16px, mono 12.5px/1.55, `overflow-x: auto`, `margin: 0`. Не кладите в `<pre>` длинные строки без пробелов (URL/JSON — переносите или скролльте). Добавьте `tabindex="0" role="region" aria-label="…"` (app.js добавит при переполнении).
- `.copy-field` — flex, gap 8px, фон well, рамка, радиус 6px, padding 6px 8px 6px 10px; `.copy-value` — mono 13px, `overflow-wrap: anywhere`, flex 1.
- `data-copy`: кнопка с `data-copy-target="#id"` или `data-copy="литерал"`; **обязательно `hidden`** — app.js показывает кнопку, копирует в буфер, меняет подпись на «Скопировано» на 1.8 с и объявляет через live-region. Без JS кнопки нет (токен всё равно виден и выделяется). Не используйте `data-copy` на не-кнопках.

### 3.11 Empty state
```html
<div class="empty-state">
  <p class="empty-state__title">Оценок пока нет</p>
  <p class="empty-state__text">Оценки нужны, чтобы сверять прогноз с фактическим самочувствием.</p>
  <button class="btn btn--sm" type="submit" form="rating-form">Добавить оценку</button>
</div>
```
`.empty-state` — блок с пунктирной рамкой, радиус 10px, padding 20px, flex-колонка gap 6px, выключка влево (не по центру). `.empty-state__title` 14px 600 ink; `.empty-state__text` 13px muted, max 60ch; действие — кнопка/ссылка `.btn.btn--sm` (не обязательна). Три части: что пусто, почему это важно, что сделать. Для ошибок загрузки — `.notice notice--bad` + кнопка «Повторить» (`<a class="btn btn--sm" href="…">`).

### 3.12 Уведомления (постоянные)
```html
<p class="notice notice--warn">Источник OpenAQ не отвечает: показаны последние сохранённые данные.</p>
<p class="notice notice--bad">Не удалось получить /admin/info: …</p>
<p class="notice notice--info">Снимок создаётся в фоне, страница обновится позже.</p>
```
`.notice` — 13px, padding 10px 14px, радиус 6px, рамка 1px, фон tinted; `--ok`, `--warn`, `--bad`, `--info`. Для разовых результатов действий — flash (сам layout), `.notice` — для устойчивых состояний внутри панелей.

### 3.13 Sparkline и полосы
```html
<!-- SVG 240×48, без внешних картинок; цвет задаёт класс/токен -->
<svg class="spark" viewBox="0 0 240 48" preserveAspectRatio="none" role="img" aria-label="Самочувствие за 14 дней">
  <polyline points="0,30 20,22 …" />
</svg>

<div class="bar-item">
  <div class="bar-item__head"><span>Покрытие оценками</span><span class="num">62%</span></div>
  <div class="meter"><span class="meter__fill" style="--value: 62%"></span></div>
</div>
```
- `.spark` — block, width 100%, height 48px, цвет `--color-accent` (`currentColor`); CSS сам задаёт `fill:none; stroke: currentColor; stroke-width: 1.75; vector-effect: non-scaling-stroke; stroke-linecap/linejoin: round` для `polyline/path/line`. Оттенок: класс `.text-info`/`.text-ok`/`.text-bad`/`.text-warn` на svg или `--color-muted` класс `.spark--muted`. **Не** пишите hex/`var(--accent)` в атрибутах — только класс. `aria-hidden="true"` если рядом есть текстовая расшифровка, иначе `role="img"` + `aria-label`.
- `.meter` — дорожка 8px, фон surface-2, pill, overflow hidden; `.meter__fill` — block, height 100%, фон accent, width `var(--value, 0%)`, min-width 2px; модификаторы `.meter--ok`, `.meter--bad`, `.meter--info` меняют цвет заливки. `.bar-item` — flex/grid-колонка gap 6px; `.bar-item__head` — flex space-between, 12.5px muted, значение `.num`. Без анимации width/height.

### 3.14 Подтверждение действий (`data-confirm`)
`_confirm.html` в layout — один нативный `<dialog id="psp-confirm" class="modal">`. app.js перехватывает:
- `<form method="post" … data-confirm="Удалить пользователя Иван? Это действие необратимо." data-confirm-title="Удалить пользователя" data-confirm-ok="Удалить" data-confirm-tone="danger">` — при submit открывается диалог; после «Подтвердить» форма отправляется (`form.submit()`), «Отмена»/Esc/клик по фону — ничего.
- `<a href="…" data-confirm="…">` — подтверждение перехода (для опасных GET-действий; лучше избегать).
- Атрибуты: `data-confirm` (обязательный текст вопроса), `data-confirm-title` (по умолчанию «Подтвердите действие»), `data-confirm-ok` (по умолчанию «Подтвердить»), `data-confirm-tone="danger"` (по умолчанию, красная кнопка) или `"primary"` (латунная).
- **No-JS fallback** (рекомендуется для разрушительных форм): `onsubmit="if(!window.__pspJs)return confirm('Удалить пользователя?')"` — app.js выставляет `window.__pspJs = true` первым делом, поэтому с JS двойного подтверждения нет. Строка в `onsubmit` — единственный допустимый инлайн-обработчик (короткий, без логики).
- `data-confirm` вешайте на `<form>` (не на кнопку) для POST-действий; внутри модалки уже есть двухшаговость.
- Для `data-confirm` на кнопке `<button type="button">` без формы не используется.

### 3.15 JS-хуки (прогрессивное улучшение, `app.js`, defer)
| Хук | Где | Что делает |
|---|---|---|
| `data-copy="…"` / `data-copy-target="#id"` | `<button hidden>` | показывает кнопку; копирует текст; «Скопировано» на 1.8 с |
| `data-confirm`, `data-confirm-title`, `data-confirm-ok`, `data-confirm-tone` | `<form>` / `<a>` | модальное подтверждение; no-JS fallback через `onsubmit` |
| `data-tabs` | контейнер `.tabs` | вкладки: одна панель, стрелки, hash |
| `data-filter="#list"` | `<input type="search">` | клиентская фильтрация `[data-filter-item]` внутри `#list` по тексту; `[data-filter-empty]` показывается при 0; `[data-filter-count="#c"]` обновляет число; без JS фильтр не работает — для важного поиска используйте GET-форму |
| `data-autosubmit` | `<select>` / чекбокс в `<form>` | отправляет форму по `change`; без JS нужна обычная submit-кнопка (можно `.btn--sm`) |
| `data-autohide="9000"` | `.flash--ok` | авто-скрытие успеха (пауза при hover/фокусе); ошибки не скрываются |
| `data-flash-close` | кнопка в `.flash` | закрыть; без JS кнопка скрыта (`hidden`), сообщение остаётся |
| `.table-wrap`, `.code-block` | — | app.js добавляет `tabindex="0"`, `role="region"`, `aria-label` при горизонтальном переполнении |

## 4. Доступность и адаптивность (обязательно)
- Семантика: `<header>`, `<nav aria-label>`, `<main id="main" tabindex="-1">`, `<section aria-labelledby>`, `<table>` с `<th scope>`, `<label for>`, `<button type="submit">`.
- `aria-current="page"` — ровно один на страницу: активный пункт основной навигации (`_nav.html`). Фильтры-ссылки, вкладки-ссылки, сортировки и прочие переключатели — `aria-current="true"`; табы с `role="tab"` — `aria-selected`; кнопки-переключатели — `aria-pressed`. Не ставьте `aria-current="page"` на чипы и вкладки.
- Фокус: все интерактивные элементы имеют видимый `:focus-visible` (outline 2px brass, offset 2px; у полей — внутрь). Не убирайте outline.
- Контраст: текст ≥4.5:1 (ink/muted проверены), kрупные ≥3:1; не используйте `--color-bad` как фон под светлым текстом (только `bad-ink` на заливке).
- Иконки-эмодзи не использовать. Декоративные SVG — `aria-hidden="true"`; смысловые — `role="img"` + `<title>`/`aria-label`.
- Адаптив: 320px → 1920px, без горизонтальной прокрутки страницы (скроллятся только `.table-wrap`/`.code-block`/`.tabs__list`/`.code-block`). Таблицы — через `.table-wrap`. Сетки `.grid2`/`.grid3` схлопываются. Кнопки в `.page-actions` переносятся.
- `prefers-reduced-motion: reduce` — анимации отключены (уже в CSS; новые не добавляйте).
- Никаких внешних ресурсов, шрифтов, картинок, фетчей. Только локальные `/static/*` и данные с сервера.

## 5. Что не делать
- Не редактировать `layout.html`, `_*.html`, `login.html`, `style.css`, `app.js`, `web.go` — только свои шаблоны (и при необходимости попросить design-shell/lead).
- Не добавлять `<style>`, `<script>`, `style="color:…"`, inline-обработчики кроме no-JS fallback `onsubmit`.
- Не выводить flash/токен вручную (дубль с layout). Не менять имена полей форм из контракта (§ контракта).
- Видимый текст — человеческий: не выводить в подписях, подсказках и уведомлениях имена полей/параметров API (`backfill`, `notify_hour`, `webhook_url`, `retention_days`, `prune`, `snapshot` и т.п.). Пишите «дозаполнить историю», «час дайджеста», «вебхук», «срок хранения», «очистка». Технические имена допустимы только в атрибутах `name`/`action`/`id`, в блоках кода API (`PATCH /api/v1/admin/users/{id}`) и в технических таблицах метрик.
- Тире в видимом тексте шаблонов (`—`, `–`) не используйте: Hallmark F19 (его запускает `sloplint --scope app` по `.html`) требует переписывать фразу через двоеточие, запятую, точку или скобки. Правило действует для видимого копирайта шаблонов/partials (`dashboard.html`, `users.html`, `user.html`, `system.html`, `login.html`, `_*.html`): там переписываем фразы без `—`/`–` и без `&minus;` в прозе (это математический минус, скринридер читает «минус»). Go-строки (flash/ошибки, рендерящиеся из Go) — вне правила: F19 их не сканирует, обычное русское тире `—` в них допустимо и массово не переписывается (чтобы не ломать функциональные ассерты); если строку и так правите — можно заодно переписать по-человечески. Как маркер «нет данных» в числовых показателях допустимы `&minus;` в шаблоне или `—` в Go-строке. В `<title>` разделитель — `|` (`Дашборд | PSP Admin`).
- Не использовать: emoji, ЗАГЛАВНЫЕ/`text-transform: uppercase`/`letter-spacing` на подписях, «eyebrow»-надзаголовки, `A · B`-строки, декоративные цветные точки, фиолетово-синие градиенты, свечения/авроры, вложенные карточки, «пустые» декоративные иконки.
- Не выдумывать метрики/цитаты/логотипы; всё содержимое — из реальных данных API или честные подписи.
- После вёрстки: `node C:\Users\skns\.dsh\skills\hallmark\scripts\sloplint.mjs internal/web/templates/<page>.html --scope app` и визуальная проверка.

## 6. Примеры типовых блоков
**Форма с подтверждением:**
```html
<form class="form form--narrow" method="post" action="/users/1/delete"
      data-confirm="Удалить пользователя Иван (id 1)? Оценки и токен будут удалены безвозвратно."
      data-confirm-title="Удалить пользователя" data-confirm-ok="Удалить"
      onsubmit="if(!window.__pspJs)return confirm('Удалить пользователя?')">
  <div class="field">
    <label class="field__label" for="del-ack">Подтверждение</label>
    <input class="input" id="del-ack" name="ack" placeholder="Введите имя пользователя" required>
  </div>
  <div class="form-actions"><button class="btn btn--danger" type="submit">Удалить</button></div>
</form>
```
(если серверное действие не требует `ack` — не добавляйте лишних полей: имена полей строго по контракту).

**Секция «Опасная зона»:** `<section class="panel panel--danger">` с `.panel__head` (`.panel__title` — «Удаление пользователя»), текстом-предупреждением 14px и формой/кнопкой `.btn--danger` с `data-confirm`.

**Статус-таблица без панели:** `.table-wrap` прямо в `content` (родитель `.container` даст отступы).

Вопросы — design-shell (send_message). Эталонные страницы: `login.html`, `layout.html`; после сборки проверю все четыре страницы и пришлю конкретные замечания.
