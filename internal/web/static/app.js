/* PSP Admin: прогрессивное улучшение оболочки.
   Без этого файла страницы полностью работоспособны: формы отправляются,
   вкладки видны все, якоря работают, флеш-сообщения остаются на месте.
   Хуки: data-copy, data-confirm, data-tabs, data-filter, data-autosubmit,
   data-autohide, data-flash-close. Внешних запросов нет. */
(function () {
  'use strict';

  // Inline no-JS fallback в onsubmit проверяет этот флаг.
  window.__pspJs = true;

  var reduceMotion = function () {
    return !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  };

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  function announce(message) {
    var live = document.getElementById('psp-live');
    if (!live) return;
    live.textContent = '';
    window.setTimeout(function () { live.textContent = message; }, 40);
  }

  /* ---------- Flash: закрытие, авто-скрытие успеха ---------- */
  function hideFlash(flash) {
    if (!flash || flash.hidden || flash.classList.contains('is-leaving')) return;
    if (reduceMotion()) { flash.hidden = true; return; }
    flash.classList.add('is-leaving');
    window.setTimeout(function () { flash.hidden = true; }, 200);
  }

  function initFlash() {
    $$('[data-flash]').forEach(function (flash) {
      $$('[data-flash-close]', flash).forEach(function (btn) {
        btn.hidden = false;
        btn.addEventListener('click', function () { hideFlash(flash); });
      });

      var raw = flash.getAttribute('data-autohide');
      var delay = raw ? parseInt(raw, 10) : 0;
      if (!delay || delay < 1000 || flash.classList.contains('flash--err') || flash.classList.contains('flash--token')) return;

      var timer = null;
      var startedAt = 0;
      var remaining = delay;
      var paused = false;

      var stop = function () {
        if (timer) { window.clearTimeout(timer); timer = null; }
      };
      var schedule = function () {
        if (flash.hidden || timer) return;
        startedAt = Date.now();
        timer = window.setTimeout(function () { timer = null; hideFlash(flash); }, remaining);
      };
      var pause = function () {
        if (paused || !timer) return;
        paused = true;
        stop();
        remaining = Math.max(800, remaining - (Date.now() - startedAt));
      };
      var resume = function () {
        if (!paused) return;
        paused = false;
        schedule();
      };

      flash.addEventListener('pointerenter', pause);
      flash.addEventListener('pointerleave', resume);
      flash.addEventListener('focusin', pause);
      flash.addEventListener('focusout', resume);
      schedule();
    });
  }

  /* ---------- Copy-to-clipboard: [data-copy] / [data-copy-target] ---------- */
  function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(text).then(function () { return true; }, function () { return legacyCopy(text); });
    }
    return Promise.resolve(legacyCopy(text));
  }

  function legacyCopy(text) {
    var area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.setAttribute('aria-hidden', 'true');
    area.style.position = 'fixed';
    area.style.top = '0';
    area.style.left = '0';
    area.style.opacity = '0';
    document.body.appendChild(area);
    var ok = false;
    try {
      area.select();
      area.setSelectionRange(0, area.value.length);
      ok = document.execCommand('copy');
    } catch (err) { ok = false; }
    document.body.removeChild(area);
    return ok;
  }

  function selectElementText(el) {
    try {
      var range = document.createRange();
      range.selectNodeContents(el);
      var sel = window.getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
    } catch (err) { /* без выделения */ }
  }

  function initCopy() {
    $$('[data-copy], [data-copy-target]').forEach(function (btn) {
      btn.hidden = false;
      var original = btn.textContent;
      var resetTimer = null;

      btn.addEventListener('click', function () {
        var targetSel = btn.getAttribute('data-copy-target');
        var literal = btn.getAttribute('data-copy');
        var text = '';
        var targetEl = null;

        if (targetSel) {
          try { targetEl = $(targetSel); } catch (err) { targetEl = null; }
          if (targetEl) text = ('value' in targetEl && targetEl.tagName !== 'CODE') ? targetEl.value : targetEl.textContent;
        } else if (literal !== null) {
          text = literal;
        }
        text = (text || '').trim();
        if (!text) return;

        copyText(text).then(function (ok) {
          if (resetTimer) window.clearTimeout(resetTimer);
          if (ok) {
            btn.textContent = 'Скопировано';
            btn.classList.add('is-copied');
            announce('Скопировано в буфер обмена');
          } else {
            if (targetEl) selectElementText(targetEl);
            btn.textContent = targetEl ? 'Выделено, нажмите Ctrl+C' : 'Скопируйте вручную';
            announce('Не удалось скопировать автоматически');
          }
          resetTimer = window.setTimeout(function () {
            btn.textContent = original;
            btn.classList.remove('is-copied');
          }, ok ? 1800 : 3200);
        });
      });
    });
  }

  /* ---------- Confirm-модалка: [data-confirm] на form / a ---------- */
  var confirmDialog = null;
  var confirmPending = null;

  function setupConfirm() {
    confirmDialog = document.getElementById('psp-confirm');
    if (!confirmDialog || typeof confirmDialog.showModal !== 'function') {
      confirmDialog = null;
      return;
    }
    confirmDialog.addEventListener('close', function () {
      var action = confirmDialog.returnValue === 'ok' ? confirmPending : null;
      confirmPending = null;
      confirmDialog.returnValue = '';
      if (action) action();
    });
    confirmDialog.addEventListener('click', function (e) {
      if (e.target === confirmDialog) confirmDialog.close('cancel');
    });
  }

  function askConfirm(trigger, action) {
    var text = (trigger.getAttribute('data-confirm') || '').trim() || 'Подтвердите действие.';
    if (!confirmDialog) {
      if (window.confirm(text)) action();
      return;
    }
    if (confirmDialog.open) return;

    var title = (trigger.getAttribute('data-confirm-title') || '').trim() || 'Подтвердите действие';
    var okLabel = (trigger.getAttribute('data-confirm-ok') || '').trim() || 'Подтвердить';
    var tone = trigger.getAttribute('data-confirm-tone') === 'primary' ? 'primary' : 'danger';

    var titleEl = $('#psp-confirm-title', confirmDialog);
    var textEl = $('#psp-confirm-text', confirmDialog);
    var okBtn = $('[data-modal-ok]', confirmDialog);
    var cancelBtn = $('[data-modal-cancel]', confirmDialog);

    if (titleEl) titleEl.textContent = title;
    if (textEl) textEl.textContent = text;
    if (okBtn) {
      okBtn.textContent = okLabel;
      okBtn.className = 'btn ' + (tone === 'primary' ? 'btn--primary' : 'btn--danger');
    }
    confirmPending = action;
    confirmDialog.returnValue = '';
    confirmDialog.showModal();
    if (cancelBtn) cancelBtn.focus();
  }

  function initConfirm() {
    setupConfirm();

    // POST-формы: подтверждение перед отправкой.
    document.addEventListener('submit', function (e) {
      var form = e.target;
      if (!form || form.tagName !== 'FORM' || !form.hasAttribute('data-confirm')) return;
      if (e.defaultPrevented) return;
      e.preventDefault();
      askConfirm(form, function () {
        // form.submit() не запускает повторную обработку submit и не дублирует confirm.
        HTMLFormElement.prototype.submit.call(form);
      });
    });

    // Ссылки с data-confirm — подтверждение перехода.
    document.addEventListener('click', function (e) {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      var link = e.target && e.target.closest ? e.target.closest('a[data-confirm]') : null;
      if (!link) return;
      e.preventDefault();
      askConfirm(link, function () { window.location.assign(link.href); });
    });
  }

  /* ---------- Табы: [data-tabs] + hash (включая редиректы после POST) ---------- */
  var tabRoots = [];

  function initTabs(root) {
    var tabs = $$('[role="tab"][data-tab]', root);
    var panels = $$('[data-tab-panel]', root);
    if (!tabs.length || !panels.length) return;

    var map = new Map();
    tabs.forEach(function (tab) {
      var key = tab.getAttribute('data-tab');
      var panel = panels.filter(function (p) { return p.getAttribute('data-tab-panel') === key; })[0] || null;
      map.set(key, { tab: tab, panel: panel });
    });
    if (!map.size) return;

    function keyFromHash(hash) {
      if (!hash || hash === '#') return null;
      var raw = hash.replace(/^#/, '');
      try { raw = decodeURIComponent(raw); } catch (err) { /* как есть */ }
      if (map.has(raw)) return raw;
      var el = document.getElementById(raw);
      if (el) {
        var byPanel = el.getAttribute('data-tab-panel');
        if (byPanel && map.has(byPanel)) return byPanel;
        var byTab = el.getAttribute('data-tab');
        if (byTab && map.has(byTab)) return byTab;
      }
      var m = /^(?:panel|tab)-(.+)$/.exec(raw);
      if (m && map.has(m[1])) return m[1];
      return null;
    }

    function currentKey() {
      var active = tabs.filter(function (t) { return t.getAttribute('aria-selected') === 'true'; })[0];
      return active ? active.getAttribute('data-tab') : tabs[0].getAttribute('data-tab');
    }

    function activate(key, opts) {
      opts = opts || {};
      var entry = map.get(key);
      if (!entry || !entry.panel) return;

      tabs.forEach(function (t) {
        var on = t.getAttribute('data-tab') === key;
        t.setAttribute('aria-selected', on ? 'true' : 'false');
        t.setAttribute('tabindex', on ? '0' : '-1');
      });
      panels.forEach(function (p) {
        p.hidden = p.getAttribute('data-tab-panel') !== key;
      });
      root.setAttribute('data-tabs-ready', '');
      root.__pspActiveTab = key;

      if (opts.updateHash && entry.panel.id) {
        try {
          window.history.replaceState(null, '', window.location.pathname + window.location.search + '#' + entry.panel.id);
        } catch (err) { /* file:// и т.п. */ }
      }
      if (opts.focusTab) {
        try { entry.tab.focus({ preventScroll: true }); } catch (err) { entry.tab.focus(); }
      }
      if (opts.scroll && entry.panel) {
        window.requestAnimationFrame(function () {
          try { entry.panel.scrollIntoView({ block: 'start' }); } catch (err) { entry.panel.scrollIntoView(); }
        });
      }
      window.requestAnimationFrame(enhanceScrollables);
    }

    tabs.forEach(function (tab) {
      tab.addEventListener('click', function (e) {
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        activate(tab.getAttribute('data-tab'), { updateHash: true });
      });
      tab.addEventListener('keydown', function (e) {
        var idx = tabs.indexOf(tab);
        var next = null;
        if (e.key === 'ArrowRight') next = tabs[(idx + 1) % tabs.length];
        else if (e.key === 'ArrowLeft') next = tabs[(idx - 1 + tabs.length) % tabs.length];
        else if (e.key === 'Home') next = tabs[0];
        else if (e.key === 'End') next = tabs[tabs.length - 1];
        else if (e.key === ' ' || e.key === 'Spacebar') {
          e.preventDefault();
          activate(tab.getAttribute('data-tab'), { updateHash: true });
          return;
        }
        if (!next) return;
        e.preventDefault();
        activate(next.getAttribute('data-tab'), { updateHash: true, focusTab: true });
      });
    });

    var hashKey = keyFromHash(window.location.hash);
    activate(hashKey || currentKey(), { updateHash: false, scroll: Boolean(hashKey) });

    var entry = { keyFromHash: keyFromHash, activate: activate };
    tabRoots.push(entry);
    return entry;
  }

  function initAllTabs() {
    $$('[data-tabs]').forEach(initTabs);
    window.addEventListener('hashchange', function () {
      tabRoots.forEach(function (entry) {
        var key = entry.keyFromHash(window.location.hash);
        if (key) entry.activate(key, { updateHash: false, scroll: true });
      });
    });
  }

  /* ---------- Клиентский фильтр: <input data-filter="#list"> ---------- */
  function initFilter(input) {
    var sel = input.getAttribute('data-filter');
    if (!sel) return;
    var list = null;
    try { list = $(sel); } catch (err) { list = null; }
    if (!list) return;

    var items = $$('[data-filter-item]', list);
    var empty = $('[data-filter-empty]', list);
    var countSel = input.getAttribute('data-filter-count');
    var countEl = null;
    if (countSel) { try { countEl = $(countSel); } catch (err) { countEl = null; } }

    function apply() {
      var q = input.value.trim().toLowerCase();
      var terms = q ? q.split(/\s+/) : [];
      var visible = 0;
      items.forEach(function (item) {
        var hay = ((item.getAttribute('data-filter-text') || '') + ' ' + item.textContent).toLowerCase();
        var match = terms.every(function (t) { return hay.indexOf(t) !== -1; });
        item.hidden = !match;
        if (match) visible += 1;
      });
      if (empty) empty.hidden = visible > 0;
      if (countEl) countEl.textContent = String(visible);
      window.requestAnimationFrame(enhanceScrollables);
    }

    input.addEventListener('input', apply);
    input.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && input.value) {
        input.value = '';
        apply();
      }
    });
    // Синхронизация с серверным состоянием при возврате «Назад».
    window.addEventListener('pageshow', apply);
    apply();
  }

  /* ---------- Автоотправка: [data-autosubmit] ---------- */
  function submitForm(form) {
    if (!form || form.tagName !== 'FORM') return;
    if (typeof form.requestSubmit === 'function') form.requestSubmit();
    else form.submit();
  }

  function initAutoSubmit() {
    $$('[data-autosubmit]').forEach(function (el) {
      if (el.tagName === 'FORM') {
        el.addEventListener('change', function (e) {
          var t = e.target;
          if (t && t.matches && t.matches('select, input[type="checkbox"], input[type="radio"]')) submitForm(el);
        });
        return;
      }
      var form = el.form || (el.closest ? el.closest('form') : null);
      if (!form) return;
      var tag = el.tagName;
      var type = (el.getAttribute('type') || '').toLowerCase();
      var textual = tag === 'INPUT' && ['text', 'search', 'url', 'email', 'number', 'tel'].indexOf(type) !== -1;
      if (textual) {
        var timer = null;
        el.addEventListener('input', function () {
          if (timer) window.clearTimeout(timer);
          timer = window.setTimeout(function () { timer = null; submitForm(form); }, 600);
        });
      } else {
        el.addEventListener('change', function () { submitForm(form); });
      }
    });
  }

  /* ---------- Доступность горизонтально прокручиваемых областей ---------- */
  var scrollRaf = null;
  function enhanceScrollables() {
    if (scrollRaf) return;
    scrollRaf = window.requestAnimationFrame(function () {
      scrollRaf = null;
      $$('.table-wrap, .code-block').forEach(function (el) {
        var over = el.scrollWidth > el.clientWidth + 1;
        var marked = el.getAttribute('data-psp-scroll') === '1';
        if (over) {
          if (!el.hasAttribute('tabindex')) { el.setAttribute('tabindex', '0'); el.setAttribute('data-psp-scroll-tab', '1'); }
          if (!el.hasAttribute('role')) { el.setAttribute('role', 'region'); el.setAttribute('data-psp-scroll-role', '1'); }
          if (!el.hasAttribute('aria-label') && !el.hasAttribute('aria-labelledby')) {
            el.setAttribute('aria-label', el.classList.contains('code-block') ? 'Прокручиваемый блок кода' : 'Прокручиваемая таблица');
            el.setAttribute('data-psp-scroll-label', '1');
          }
          if (!marked) el.setAttribute('data-psp-scroll', '1');
        } else if (marked) {
          if (el.getAttribute('data-psp-scroll-tab') === '1') { el.removeAttribute('tabindex'); el.removeAttribute('data-psp-scroll-tab'); }
          if (el.getAttribute('data-psp-scroll-role') === '1') { el.removeAttribute('role'); el.removeAttribute('data-psp-scroll-role'); }
          if (el.getAttribute('data-psp-scroll-label') === '1') { el.removeAttribute('aria-label'); el.removeAttribute('data-psp-scroll-label'); }
          el.removeAttribute('data-psp-scroll');
        }
      });
    });
  }

  function initScrollables() {
    enhanceScrollables();
    var resizeTimer = null;
    window.addEventListener('resize', function () {
      if (resizeTimer) window.clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(function () { resizeTimer = null; enhanceScrollables(); }, 150);
    });
    window.addEventListener('load', enhanceScrollables);
    window.addEventListener('pageshow', enhanceScrollables);
  }

  /* ---------- Старт ---------- */
  function init() {
    initFlash();
    initCopy();
    initConfirm();
    initAllTabs();
    $$('[data-filter]').forEach(initFilter);
    initAutoSubmit();
    initScrollables();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
