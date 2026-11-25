/* Asmita ui.js — unobtrusive progressive enhancement (032b §5.5).
 *
 * Loaded with `defer` from every shell; there is NO inline JS anywhere
 * (CSP script-src 'self' + hx-csp). Every behaviour is progressive: the page
 * works without JS except htmx swaps.
 *
 * TRUSTED-TYPES RULE (S6 CSP `require-trusted-types-for 'script'`, scanned by
 * U24): never assign to `.innerHTML`, never `eval`, never `new Function`,
 * never `document.write`, never pass a string to a timer. Text goes through
 * `textContent`; elements are built with `createElement`.
 */
(function () {
  'use strict';

  /* Shared polite announcer for actions that produce no visual change. */
  var announcer = null;
  function announce(message) {
    if (!announcer) {
      announcer = document.createElement('div');
      announcer.className = 'a-visually-hidden';
      announcer.setAttribute('role', 'status');
      announcer.setAttribute('aria-live', 'polite');
      document.body.appendChild(announcer);
    }
    announcer.textContent = message;
  }

  function focusables(root) {
    return Array.prototype.filter.call(
      root.querySelectorAll(
        'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
      ),
      function (el) {
        return el.offsetParent !== null || el === document.activeElement;
      }
    );
  }

  /* 1. Menu keyboard — arrow keys, Home/End, Esc closes + restores focus,
        click-outside closes. Contract: [data-a-menu] + [data-a-menu-trigger]. */
  function initMenus() {
    document.querySelectorAll('[data-a-menu-trigger]').forEach(function (trigger) {
      var id = trigger.getAttribute('aria-controls');
      var menu = id ? document.getElementById(id) : null;
      if (!menu) return;

      function open() {
        menu.hidden = false;
        trigger.setAttribute('aria-expanded', 'true');
        var first = focusables(menu)[0];
        if (first) first.focus();
      }
      function close(restore) {
        if (menu.hidden) return;
        menu.hidden = true;
        trigger.setAttribute('aria-expanded', 'false');
        if (restore) trigger.focus();
      }

      trigger.addEventListener('click', function () {
        if (menu.hidden) open();
        else close(true);
      });

      menu.addEventListener('keydown', function (event) {
        var items = focusables(menu);
        var index = items.indexOf(document.activeElement);
        switch (event.key) {
          case 'Escape':
            event.preventDefault();
            close(true);
            break;
          case 'ArrowDown':
            event.preventDefault();
            if (items.length) items[(index + 1) % items.length].focus();
            break;
          case 'ArrowUp':
            event.preventDefault();
            if (items.length) items[(index - 1 + items.length) % items.length].focus();
            break;
          case 'Home':
            event.preventDefault();
            if (items.length) items[0].focus();
            break;
          case 'End':
            event.preventDefault();
            if (items.length) items[items.length - 1].focus();
            break;
          case 'Tab':
            close(false);
            break;
        }
      });

      document.addEventListener('click', function (event) {
        if (menu.hidden) return;
        if (!menu.contains(event.target) && !trigger.contains(event.target)) {
          close(false);
        }
      });
    });
  }

  /* 2. Tabs — roving tabindex, aria-selected, panel show/hide. */
  function initTabs() {
    document.querySelectorAll('[data-a-tabs]').forEach(function (root) {
      var tabs = Array.prototype.slice.call(root.querySelectorAll('[role="tab"]'));
      if (!tabs.length) return;

      function select(tab) {
        tabs.forEach(function (other) {
          var selected = other === tab;
          other.setAttribute('aria-selected', selected ? 'true' : 'false');
          other.tabIndex = selected ? 0 : -1;
          var panel = document.getElementById(other.getAttribute('aria-controls'));
          if (panel) panel.hidden = !selected;
        });
        tab.focus();
      }

      tabs.forEach(function (tab) {
        tab.addEventListener('click', function () {
          select(tab);
        });
        tab.addEventListener('keydown', function (event) {
          var index = tabs.indexOf(tab);
          var next = null;
          if (event.key === 'ArrowRight') next = tabs[(index + 1) % tabs.length];
          else if (event.key === 'ArrowLeft') next = tabs[(index - 1 + tabs.length) % tabs.length];
          else if (event.key === 'Home') next = tabs[0];
          else if (event.key === 'End') next = tabs[tabs.length - 1];
          if (next) {
            event.preventDefault();
            select(next);
          }
        });
      });
    });
  }

  /* 3 + 4. Confirm dialog and modal — native <dialog> gives the focus trap,
        Esc and inert; we only open, and return focus to the invoker. */
  function initDialogs() {
    function wire(opener, dialog, preventSubmit) {
      if (!dialog || typeof dialog.showModal !== 'function') return;
      opener.addEventListener('click', function (e) {
        if (preventSubmit && opener.type === 'submit') e.preventDefault();
        dialog.showModal();
        var target = dialog.querySelector('[autofocus]') || focusables(dialog)[0];
        if (target) target.focus();
      });
      dialog.addEventListener('close', function () {
        opener.focus();
      });
    }

    document.querySelectorAll('[data-a-modal-open]').forEach(function (opener) {
      wire(opener, document.getElementById(opener.getAttribute('data-a-modal-open')));
    });
    document.querySelectorAll('[data-a-confirm]').forEach(function (opener) {
      // 033 §5.11: a submit opener must NOT also post — preventDefault before
      // showModal; the dialog's own Confirm (form=…) submits the real form.
      wire(opener, document.getElementById(opener.getAttribute('data-a-confirm')), true);
    });
  }

  /* 5. Copy chip — clipboard + announce. */
  function initCopy() {
    document.querySelectorAll('[data-a-copy]').forEach(function (button) {
      button.addEventListener('click', function () {
        var text = button.getAttribute('data-a-copy-text') || '';
        if (!navigator.clipboard || !navigator.clipboard.writeText) return;
        navigator.clipboard.writeText(text).then(
          function () {
            announce('Copied');
            var label = button.textContent;
            button.textContent = 'Copied';
            window.setTimeout(function () {
              button.textContent = label;
            }, 1500);
          },
          function () {
            announce('Copy failed');
          }
        );
      });
    });
  }

  /* 5b. Download — Blob + object URL, Trusted-Types-safe (032d §5.12 M5):
   * no innerHTML, no eval; a detached <a> carries the object URL and a
   * programmatic click. Progressive: the href/download attributes remain the
   * no-JS fallback when the server ever renders a real URL in them. */
  function initDownload() {
    document.querySelectorAll('[data-a-download]').forEach(function (link) {
      link.addEventListener('click', function (event) {
        var text = link.getAttribute('data-a-download-text') || '';
        var filename = link.getAttribute('data-a-download-filename') || 'download.txt';
        var blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
        var url = URL.createObjectURL(blob);
        var a = document.createElement('a');
        a.href = url;
        a.download = filename;
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        URL.revokeObjectURL(url);
        event.preventDefault();
        announce('Download started');
      });
    });
  }

  /* 6. Password / secret reveal — toggles type or mask, announces state. */
  function initReveal() {
    document.querySelectorAll('[data-a-reveal]').forEach(function (button) {
      var restingLabel = button.textContent;
      button.addEventListener('click', function () {
        var kind = button.getAttribute('data-a-reveal-kind');
        var next = button.getAttribute('aria-pressed') !== 'true';
        button.setAttribute('aria-pressed', next ? 'true' : 'false');

        if (kind === 'secret') {
          var scope = button.parentNode;
          var value = scope ? scope.querySelector('[data-a-secret]') : null;
          if (value) {
            value.textContent = next
              ? value.getAttribute('data-value')
              : '••••••••';
            value.setAttribute('data-masked', next ? 'false' : 'true');
          }
        } else {
          var target = button.getAttribute('aria-controls');
          var input = target ? document.getElementById(target) : null;
          if (input) input.type = next ? 'text' : 'password';
        }
        button.textContent = next ? 'Hide' : restingLabel;
        announce(next ? 'Shown' : 'Hidden');
      });
    });
  }

  /* 7. Checkbox indeterminate — a DOM-only state that HTML cannot express. */
  function initIndeterminate() {
    document.querySelectorAll('input[data-a-indeterminate]').forEach(function (input) {
      input.indeterminate = true;
    });
  }

  /* 8. Tooltip — shown on hover AND focus (1.4.13), Esc dismisses. */
  function initTooltips() {
    document.querySelectorAll('[data-a-tooltip]').forEach(function (target) {
      var tip = document.getElementById(target.getAttribute('data-a-tooltip'));
      if (!tip) return;
      function show() {
        tip.hidden = false;
      }
      function hide() {
        tip.hidden = true;
      }
      target.addEventListener('mouseenter', show);
      target.addEventListener('mouseleave', hide);
      target.addEventListener('focus', show);
      target.addEventListener('blur', hide);
      target.addEventListener('keydown', function (event) {
        if (event.key === 'Escape') hide();
      });
      tip.addEventListener('keydown', function (event) {
        if (event.key === 'Escape') {
          hide();
          target.focus();
        }
      });
    });
  }

  /* 9. Focus after swap — 020 §0c data-focus contract: an htmx swap moves the
        reading focus into the shell's main region so keyboard users are not
        stranded at the stale position. */
  function initSwapFocus() {
    document.addEventListener('htmx:afterSwap', function (event) {
      var target = event.target;
      if (!target || !target.closest) return;
      var main = target.closest('.a-shell__main');
      if (main) main.focus();
    });
  }

  /* 10. Nav collapse — hamburger disclosure (020c §6 / 019 §5.3, below 48rem).
        The toggle ships `hidden`, so a no-JS page keeps a plain stacked nav.
        Above 48rem the sidebar is permanent: the nav must never carry `hidden`
        there, because the attribute drops it from the a11y tree even when CSS
        forces it visible. */
  function initNavToggle() {
    document.querySelectorAll('[data-a-nav-toggle]').forEach(function (button) {
      var id = button.getAttribute('aria-controls');
      var nav = id ? document.getElementById(id) : null;
      if (!nav || !window.matchMedia) return;
      var narrow = window.matchMedia('(max-width: 47.999rem)');

      function sync() {
        button.hidden = !narrow.matches;
        if (!narrow.matches) {
          nav.hidden = false;
          button.setAttribute('aria-expanded', 'false');
        } else if (button.getAttribute('aria-expanded') !== 'true') {
          nav.hidden = true;
        }
      }

      button.addEventListener('click', function () {
        var isOpen = button.getAttribute('aria-expanded') === 'true';
        button.setAttribute('aria-expanded', isOpen ? 'false' : 'true');
        nav.hidden = isOpen;
        if (!isOpen) {
          var first = focusables(nav)[0];
          if (first) first.focus();
        } else {
          button.focus();
        }
      });

      nav.addEventListener('keydown', function (event) {
        if (event.key !== 'Escape') return;
        if (button.getAttribute('aria-expanded') !== 'true') return;
        button.setAttribute('aria-expanded', 'false');
        nav.hidden = true;
        button.focus();
      });

      if (typeof narrow.addEventListener === 'function') {
        narrow.addEventListener('change', sync);
      } else if (typeof narrow.addListener === 'function') {
        narrow.addListener(sync);
      }
      sync();
    });
  }

  /* 11. Passkey creation — A8 (032ea §8 Q9 A). Progressive: "Skip for now" is
        a plain submit, so a browser without WebAuthn still finishes
        registration; the create button is simply withdrawn. The ceremony runs
        against the EXISTING /webauthn/registration/{begin,finish} pair, whose
        base is derived from location.pathname so the subdomain mode
        (/register/passkey) and path mode (/t/{slug}/register/passkey) agree.
        Contract: [data-a-passkey-create] + data-a-next (the confirmation URL).
        Encoding (go-webauthn v0.18.2): challenge/user.id/excludeCredentials[].id
        arrive base64url no-pad, except user.id, which the library renders from
        []byte with the STANDARD alphabet — so the decoder is lenient to both.
        The finish body is the PublicKeyCredential JSON shape. */
  function decodeBase64(value) {
    var s = String(value).replace(/-/g, '+').replace(/_/g, '/');
    while (s.length % 4) s += '=';
    var bin = window.atob(s);
    var bytes = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return bytes.buffer;
  }

  function encodeBase64(buffer) {
    var bytes = new Uint8Array(buffer);
    var bin = '';
    for (var i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
    return window.btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }

  function postJSON(url, body) {
    return fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'same-origin',
      body: JSON.stringify(body)
    }).then(function (res) {
      if (!res.ok) throw new Error('passkey request failed');
      return res.json();
    });
  }

  function initPasskeyCreate() {
    var button = document.querySelector('[data-a-passkey-create]');
    if (!button) return;
    if (!window.PublicKeyCredential || !navigator.credentials) {
      button.hidden = true;
      return;
    }
    var base = button.getAttribute('data-a-passkey-base');
    if (base) {
      base = base.replace(/\/?$/, '/');
    } else {
      var cut = window.location.pathname.lastIndexOf('/register/passkey');
      if (cut < 0) {
        button.hidden = true;
        return;
      }
      base = window.location.pathname.slice(0, cut) + '/webauthn/registration/';
    }

    button.addEventListener('click', function () {
      button.disabled = true;
      postJSON(base + 'begin', {})
        .then(function (creation) {
          var opts = creation.publicKey;
          opts.challenge = decodeBase64(opts.challenge);
          opts.user.id = decodeBase64(opts.user.id);
          (opts.excludeCredentials || []).forEach(function (cred) {
            cred.id = decodeBase64(cred.id);
          });
          return navigator.credentials.create({ publicKey: opts });
        })
        .then(function (cred) {
          return postJSON(base + 'finish', {
            id: cred.id,
            rawId: encodeBase64(cred.rawId),
            type: cred.type,
            clientExtensionResults:
              typeof cred.getClientExtensionResults === 'function'
                ? cred.getClientExtensionResults()
                : {},
            response: {
              clientDataJSON: encodeBase64(cred.response.clientDataJSON),
              attestationObject: encodeBase64(cred.response.attestationObject),
              transports:
                typeof cred.response.getTransports === 'function'
                  ? cred.response.getTransports()
                  : []
            }
          });
        })
        .then(function () {
          window.location.assign(button.getAttribute('data-a-next'));
        })
        .catch(function () {
          button.disabled = false;
          announce("We couldn't create a passkey. Try again, or skip for now.");
        });
    });
  }

  function boot() {
    initMenus();
    initTabs();
    initDialogs();
    initCopy();
    initDownload();
    initReveal();
    initIndeterminate();
    initTooltips();
    initSwapFocus();
    initNavToggle();
    initPasskeyCreate();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
