/*
 * Signing.co.za answers box: "Get the answers now".
 * One self-contained script. Add it to a page with:
 *   <script src="/ask.js" defer></script>
 * Optional inline version inside page content:
 *   <div data-signing-answers="inline"></div>
 * It never shows on client signing pages (/s/...), template preview pages (/p/...),
 * inside embedded frames, or on other websites.
 */
(function () {
  "use strict";

  if (window.__signingAnswersLoaded) return;
  window.__signingAnswersLoaded = true;

  var script = document.currentScript;
  var ASSET_BASE = "/ask/";
  if (script && script.src) {
    try {
      var u = new URL(script.src);
      var host = u.hostname;
      var local = host === "localhost" || host === "127.0.0.1";
      if (!local && host !== "signing.co.za" && host !== "www.signing.co.za") return;
      ASSET_BASE = u.pathname.replace(/[^/]*$/, "") + "ask/";
    } catch (e) {}
  }

  // Client signing pages (/s/...) and shared template preview pages (/p/...).
  function isSigningPage() {
    return /^\/(s|p)(\/|$)/.test(location.pathname);
  }
  if (isSigningPage()) return;
  if (window.top !== window.self) return; // never inside the embed.js frame

  var API = "/api/v1";
  var CONTACT = "sterling@thoughtful.co.za";
  var HEADING = "Get the answers now";

  var STARTERS = [
    "What is 2FA?",
    "How do I turn on 2FA?",
    "How do I create an account?",
    "How do I send a document to sign?",
    "I got a signing link. How do I sign?",
    "Is Signing.co.za free?"
  ];

  // Written answers shown when the AI cannot answer (daily limit or a problem).
  var COMMON = [
    { q: "What is 2FA?", a: "2FA means two-factor authentication. Signing in takes two proofs: your password, plus a 6-digit code from an authenticator app on your phone.", link: ["/help/enable-2fa", "How to turn on 2FA"] },
    { q: "How do I create an account?", a: "Open the sign-up page and enter the invitation code. Then enter your name, email and mobile number, and verify the codes sent by email and WhatsApp.", link: ["/signup", "Create an account"] },
    { q: "How do I send a document to sign?", a: "Sign in, open your business, create a package from a template and send it. Copy the short signing link and share it with the person who must sign.", link: ["/app", "Open your dashboard"] },
    { q: "I got a signing link. How do I sign?", a: "Open the link, read the document, agree to sign electronically, then apply your initials and signature and choose Submit. You do not need an account.", link: ["/features", "See features"] },
    { q: "Can I take payments with Signing.co.za?", a: "Not yet. Paying, including invoices and EFT or PayShap payments, is not released yet.", link: ["/features", "See features"] }
  ];

  var css = [
    ".sga[hidden],.sga [hidden]{display:none!important}",
    ".sga-launch{position:fixed;right:16px;bottom:16px;z-index:900;display:flex;align-items:center;gap:8px;padding:6px 16px 6px 6px;border-radius:999px;border:1px solid #33507A;background:#112034;color:#F8FAFC;font:600 15px/1.2 'Plus Jakarta Sans',system-ui,sans-serif;box-shadow:0 8px 24px rgba(0,0,0,.35);cursor:pointer}",
    ".sga-launch img{width:40px;height:40px;border-radius:50%;background:#192B44;object-fit:cover;object-position:50% 20%}",
    ".sga-launch:hover{background:#1C324E}",
    ".sga-panel{position:fixed;right:16px;bottom:16px;z-index:901;width:min(400px,calc(100vw - 32px));max-height:min(640px,calc(100dvh - 32px));display:flex;flex-direction:column;background:#112034;color:#F8FAFC;border:1px solid #33507A;border-radius:16px;box-shadow:0 20px 50px rgba(0,0,0,.45);font:400 15px/1.5 'Plus Jakarta Sans',system-ui,sans-serif;overflow:hidden}",
    ".sga-inline{display:block;background:#112034;color:#F8FAFC;border:1px solid #233A59;border-radius:16px;padding:20px;font:400 15px/1.5 'Plus Jakarta Sans',system-ui,sans-serif;margin:24px 0}",
    ".sga-head{display:flex;align-items:center;gap:12px;padding:14px 16px 6px}",
    ".sga-inline .sga-head{padding:0 0 6px}",
    ".sga-dog{width:64px;height:72px;flex:0 0 auto;object-fit:contain;object-position:bottom center}",
    ".sga-title{margin:0;font-size:20px;line-height:1.25;font-weight:800;color:#F8FAFC;flex:1}",
    ".sga-close{flex:0 0 auto;width:40px;height:40px;border-radius:10px;border:1px solid #33507A;background:#192B44;color:#F8FAFC;font-size:22px;line-height:1;cursor:pointer}",
    ".sga-body{padding:6px 16px 14px;overflow:auto}",
    ".sga-inline .sga-body{padding:6px 0 0;overflow:visible}",
    ".sga-label{display:block;font-weight:600;margin:4px 0 6px;color:#F8FAFC}",
    ".sga-row{display:flex;gap:12px;align-items:stretch}",
    ".sga-input{flex:1;min-width:0;padding:11px 12px;border-radius:10px;border:1px solid #33507A;background:#0B1523;color:#F8FAFC;font:inherit;font-size:16px}",
    ".sga-input::placeholder{color:#94A3B8}",
    ".sga-btn{flex:0 0 auto;padding:0 16px;min-height:44px;border-radius:10px;border:0;background:#017D47;color:#fff;font:700 15px 'Plus Jakarta Sans',system-ui,sans-serif;cursor:pointer}",
    ".sga-btn:hover{background:#01663A}",
    ".sga-btn[aria-disabled=true]{opacity:.7;cursor:progress}",
    ".sga-note{margin:6px 0 0;font-size:12px;line-height:1.4;color:#94A3B8}",
    ".sga-starters{display:flex;flex-wrap:wrap;gap:8px;margin:12px 0 0;padding:0;list-style:none}",
    ".sga-chip{padding:8px 12px;min-height:40px;border-radius:999px;border:1px solid #33507A;background:#192B44;color:#F8FAFC;font:500 14px 'Plus Jakarta Sans',system-ui,sans-serif;cursor:pointer;text-align:left}",
    ".sga-chip:hover{border-color:#10B981}",
    ".sga-out{margin-top:14px}",
    ".sga-msg{margin:0 0 10px;padding:10px 12px;border-radius:12px}",
    ".sga-q{background:#192B44;color:#F8FAFC}",
    ".sga-a{background:#0B2E22;border:1px solid #17603F;color:#F8FAFC}",
    ".sga-a p,.sga-msg p{margin:0 0 8px}",
    ".sga-a ol,.sga-a ul{margin:0 0 8px;padding-left:22px}",
    "html body .sga.sga a:not(.sh-btn),html body .sga.sga a:not(.sh-btn):visited{color:#34D399;text-decoration:underline;text-decoration-thickness:1px;text-underline-offset:3px}",
    "html body .sga.sga a:not(.sh-btn):hover{color:#6EE7B7}",
    ".sga-who{display:block;font-size:12px;font-weight:700;color:#94A3B8;margin-bottom:4px}",
    ".sga-state{margin:8px 0 0;color:#CBD5E1}",
    ".sga-help{display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin:4px 0 0;font-size:13px;color:#CBD5E1}",
    ".sga-help button{min-height:36px;min-width:52px;padding:4px 14px;border-radius:999px;border:1px solid #3F8F6A;background:#0B2E22;color:#F8FAFC;font:600 13px 'Plus Jakarta Sans',system-ui,sans-serif;cursor:pointer}",
    ".sga-help button:hover{border-color:#10B981}",
    ".sga-help button[aria-disabled=true]{opacity:.6;cursor:default}",
    ".sga-common{margin:8px 0 0;padding:0;list-style:none}",
    ".sga-common li{padding:10px 0;border-top:1px solid #233A59}",
    ".sga-common strong{display:block;margin-bottom:4px}",
    ".sga :focus-visible{outline:3px solid #10B981;outline-offset:2px}",
    ".sga-vh{position:absolute!important;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}",
    "@media (max-width:960px){.sga-launch{left:0;right:0;bottom:0;top:auto!important;width:100%;box-sizing:border-box;justify-content:flex-start;gap:12px;min-height:52px;padding:6px 16px;padding-left:max(16px,env(safe-area-inset-left,0px));padding-right:max(16px,env(safe-area-inset-right,0px));padding-bottom:calc(6px + env(safe-area-inset-bottom,0px));border-radius:0;border:0;border-top:1px solid #33507A;background:#112034;box-shadow:0 -6px 18px rgba(0,0,0,.28);font-size:15px}.sga-launch img{width:38px;height:38px}.sga-launch.sga-kbd{display:none!important}.sga-spacer{display:none!important}}",
    "@media (max-width:480px){.sga-panel{right:8px;left:8px;bottom:8px;width:auto;max-height:calc(100dvh - 16px)}.sga-dog{width:52px;height:60px}.sga-title{font-size:18px}.sga-row{flex-wrap:wrap}.sga-btn{width:100%}}",
    "@media (prefers-reduced-motion:no-preference){.sga-panel{animation:sga-in .16s ease-out}@keyframes sga-in{from{opacity:0;transform:translateY(8px)}to{opacity:1;transform:none}}}"
  ].join("\n");

  function el(tag, attrs, children) {
    var n = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      if (k === "text") n.textContent = attrs[k];
      else n.setAttribute(k, attrs[k]);
    });
    (children || []).forEach(function (c) { if (c) n.appendChild(c); });
    return n;
  }

  // Safe rendering: the answer is treated as text. Only paragraphs, line breaks,
  // numbered or dashed lists, **bold** and links to signing.co.za or the contact
  // email become elements. Everything is created with DOM methods, never innerHTML.
  function safeHref(href) {
    if (/^https:\/\/(www\.)?signing\.co\.za(\/[^\s]*)?$/.test(href)) return href;
    if (/^\/[A-Za-z0-9/_.#-]*$/.test(href)) return href;
    if (href === "mailto:" + CONTACT) return href;
    return null;
  }

  function appendInline(parent, text) {
    var re = /(\*\*([^*]+)\*\*)|(\[([^\]]+)\]\(([^)\s]+)\))|(https:\/\/(?:www\.)?signing\.co\.za\/[^\s)]*)|([A-Za-z0-9._%+-]+@[A-Za-z0-9-]+\.[A-Za-z.]+)/g;
    var last = 0, m;
    while ((m = re.exec(text))) {
      if (m.index > last) parent.appendChild(document.createTextNode(text.slice(last, m.index)));
      if (m[1]) {
        parent.appendChild(el("strong", { text: m[2] }));
      } else if (m[3]) {
        var href = safeHref(m[5]);
        if (href) parent.appendChild(el("a", { href: href, text: m[4] }));
        else parent.appendChild(document.createTextNode(m[4]));
      } else if (m[6]) {
        var url = m[6].replace(/[.,;:]$/, "");
        parent.appendChild(el("a", { href: url, text: url }));
        if (url.length < m[6].length) parent.appendChild(document.createTextNode(m[6].slice(url.length)));
      } else if (m[7]) {
        if (m[7].toLowerCase() === CONTACT) parent.appendChild(el("a", { href: "mailto:" + CONTACT, text: CONTACT }));
        else parent.appendChild(document.createTextNode(m[7]));
      }
      last = re.lastIndex;
    }
    if (last < text.length) parent.appendChild(document.createTextNode(text.slice(last)));
  }

  function renderAnswer(container, text) {
    var lines = String(text).replace(/\r/g, "").split("\n");
    var list = null, para = null;
    lines.forEach(function (line) {
      var t = line.trim();
      if (!t) { list = null; para = null; return; }
      var num = t.match(/^\d+[.)]\s+(.*)$/);
      var bul = t.match(/^[-*]\s+(.*)$/);
      if (num || bul) {
        var kind = num ? "ol" : "ul";
        if (!list || list.tagName.toLowerCase() !== kind) {
          list = el(kind);
          container.appendChild(list);
        }
        var li = el("li");
        appendInline(li, (num || bul)[1]);
        list.appendChild(li);
        para = null;
        return;
      }
      list = null;
      var clean = t.replace(/^#+\s*/, "");
      if (!para) {
        para = el("p");
        container.appendChild(para);
      } else {
        para.appendChild(el("br"));
      }
      appendInline(para, clean);
    });
  }

  var csrf = "";
  function getCSRF() {
    if (csrf) return Promise.resolve(csrf);
    return fetch(API + "/auth/csrf", { credentials: "same-origin" })
      .then(function (r) { return r.json(); })
      .then(function (b) { csrf = b.csrf || ""; return csrf; });
  }

  var uid = 0;
  function Box(kind) {
    this.kind = kind; // "panel" or "inline"
    this.id = "sga-" + (++uid);
    this.history = [];
    this.busy = false;
    this.build();
  }

  Box.prototype.build = function () {
    var self = this;
    var root = el(this.kind === "panel" ? "div" : "section", {
      "class": "sga " + (this.kind === "panel" ? "sga-panel" : "sga-inline"),
      role: this.kind === "panel" ? "dialog" : "region",
      "aria-labelledby": this.id + "-title"
    });
    this.root = root;
    this.dog = el("img", { "class": "sga-dog", src: ASSET_BASE + "guide-ready.png", alt: "", "aria-hidden": "true", width: "64", height: "72", decoding: "async" });
    this.title = el("h2", { "class": "sga-title", id: this.id + "-title", text: HEADING });
    var head = el("div", { "class": "sga-head" }, [this.dog, this.title]);
    if (this.kind === "panel") {
      this.closeBtn = el("button", { "class": "sga-close", type: "button", "aria-label": "Close", text: "×" });
      this.closeBtn.addEventListener("click", function () { self.close(); });
      head.appendChild(this.closeBtn);
    }
    this.body = el("div", { "class": "sga-body" });
    root.appendChild(head);
    root.appendChild(this.body);
    this.buildForm();
    root.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && self.kind === "panel") {
        e.stopPropagation();
        self.close();
      }
    });
  };

  Box.prototype.buildForm = function () {
    var self = this;
    this.body.textContent = "";
    this.form = el("form", { novalidate: "", "aria-labelledby": this.id + "-title" });
    this.label = el("label", { "class": "sga-label", "for": this.id + "-q", text: "Your question" });
    this.input = el("input", { "class": "sga-input", id: this.id + "-q", name: "question", type: "text", maxlength: "500", autocomplete: "off", enterkeyhint: "send", placeholder: "How do I turn on 2FA?" });
    this.button = el("button", { "class": "sga-btn", type: "submit", text: "Get answer" });
    this.form.appendChild(this.label);
    this.form.appendChild(el("div", { "class": "sga-row" }, [this.input, this.button]));
    this.note = el("p", { "class": "sga-note", id: this.id + "-note", text: "An AI answers. Your question goes to an outside AI provider, and we keep a copy to improve Signing.co.za. Please leave out passwords, codes and private details." });
    this.input.setAttribute("aria-describedby", this.id + "-note");
    this.form.appendChild(this.note);
    this.starters = el("ul", { "class": "sga-starters", "aria-label": "Common questions" });
    STARTERS.forEach(function (q) {
      var b = el("button", { "class": "sga-chip", type: "button", text: q });
      b.addEventListener("click", function () { self.input.value = q; self.submit(); });
      self.starters.appendChild(el("li", null, [b]));
    });
    this.form.addEventListener("submit", function (e) {
      e.preventDefault();
      if (e.isComposing) return;
      self.submit();
    });
    this.input.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && e.isComposing) e.preventDefault();
    });
    this.body.appendChild(this.form);
    this.state = el("p", { "class": "sga-state", role: "status", "aria-live": "polite" });
    this.body.appendChild(this.state);
    this.out = el("div", { "class": "sga-out" });
    this.body.appendChild(this.out);
    this.body.appendChild(this.starters);
  };

  Box.prototype.setDog = function (state) {
    var file = state === "working" ? "guide-working.png" : state === "answered" ? "guide-answer.png" : "guide-ready.png";
    this.dog.src = ASSET_BASE + file;
  };

  Box.prototype.submit = function () {
    var self = this;
    if (this.busy) return;
    var q = this.input.value.trim();
    if (!q) {
      this.state.textContent = "Type your question first, then choose Get answer.";
      this.input.focus();
      return;
    }
    this.busy = true;
    this.button.setAttribute("aria-disabled", "true");
    this.setDog("working");
    this.state.textContent = "Working on your answer.";
    var payload = { question: q, page: location.pathname, history: this.history.slice(-3) };
    getCSRF().then(function (tok) {
      return fetch(API + "/ask", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": tok },
        body: JSON.stringify(payload)
      });
    }).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (b) { return { ok: r.ok, status: r.status, body: b }; });
    }).then(function (res) {
      self.busy = false;
      self.button.removeAttribute("aria-disabled");
      if (res.body && res.body.status === "daily_limit") {
        self.showFallback("Answers from the assistant are paused for today. Here are the most common answers.");
        return;
      }
      if (res.body && res.body.status === "not_configured") {
        hideAll();
        return;
      }
      if (res.status === 429) {
        self.setDog("ready");
        self.state.textContent = "That is a lot of questions in a short time. Please wait a few minutes and try again.";
        return;
      }
      if (!res.ok || !res.body || !res.body.answer) {
        if (res.status === 400 && res.body && res.body.error) {
          self.setDog("ready");
          self.state.textContent = "Please type a shorter question, up to 500 characters.";
          return;
        }
        self.showFallback("The assistant cannot answer right now. Here are the most common answers.");
        return;
      }
      self.addTurn(q, res.body.answer, res.body.id);
      self.history.push({ question: q, answer: res.body.answer });
      if (self.history.length > 3) self.history.shift();
      self.input.value = "";
      self.setDog("answered");
      self.state.textContent = "Your answer is ready, below your question.";
      self.input.focus();
    }).catch(function () {
      self.busy = false;
      self.button.removeAttribute("aria-disabled");
      self.showFallback("The assistant cannot answer right now. Here are the most common answers.");
    });
  };

  Box.prototype.addTurn = function (q, a, id) {
    var qm = el("div", { "class": "sga-msg sga-q" }, [el("span", { "class": "sga-who", text: "Your question" }), el("p", { text: q })]);
    var am = el("div", { "class": "sga-msg sga-a" }, [el("span", { "class": "sga-who", text: "Answer" })]);
    renderAnswer(am, a);
    if (id && /^[0-9]{8}T[0-9]{6}-[0-9a-f]{16}$/.test(id)) am.appendChild(helpRow(id));
    this.out.appendChild(qm);
    this.out.appendChild(am);
    if (this.starters) this.starters.hidden = this.out.children.length > 0;
    try {
      if (this.kind === "panel") {
        this.body.scrollTop = qm.offsetTop - this.body.offsetTop - 4;
      } else {
        qm.scrollIntoView({ block: "center" });
      }
    } catch (e) {}
  };

  // "Did this help?" with Yes and No. Only yes or no is sent, with the record id.
  function helpRow(id) {
    var row = el("div", { "class": "sga-help", role: "group", "aria-label": "Did this help?" });
    var label = el("span", { text: "Did this help?" });
    row.appendChild(label);
    var sent = false;
    ["yes", "no"].forEach(function (vote) {
      var b = el("button", { type: "button", text: vote === "yes" ? "Yes" : "No" });
      b.addEventListener("click", function () {
        if (sent) return;
        sent = true;
        var buttons = row.querySelectorAll("button");
        for (var i = 0; i < buttons.length; i++) buttons[i].setAttribute("aria-disabled", "true");
        getCSRF().then(function (tok) {
          return fetch(API + "/ask/feedback", {
            method: "POST",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json", "X-CSRF-Token": tok },
            body: JSON.stringify({ id: id, help: vote })
          });
        }).then(function (r) {
          row.textContent = "";
          row.appendChild(el("span", { role: "status", text: r.ok ? "Thank you for telling us." : "Thank you. Your answer could not be saved." }));
        }).catch(function () {
          row.textContent = "";
          row.appendChild(el("span", { role: "status", text: "Thank you. Your answer could not be saved." }));
        });
      });
      row.appendChild(b);
    });
    return row;
  }

  Box.prototype.showFallback = function (message) {
    this.setDog("ready");
    this.title.textContent = "Common answers";
    this.state.textContent = message;
    this.form.hidden = true;
    this.out.textContent = "";
    var list = el("ul", { "class": "sga-common" });
    COMMON.forEach(function (c) {
      var li = el("li", null, [el("strong", { text: c.q }), el("p", { text: c.a }), el("a", { href: c.link[0], text: c.link[1] })]);
      list.appendChild(li);
    });
    this.out.appendChild(list);
    var p = el("p", { "class": "sga-note" });
    p.appendChild(document.createTextNode("Need more help? Email "));
    p.appendChild(el("a", { href: "mailto:" + CONTACT, text: CONTACT }));
    p.appendChild(document.createTextNode("."));
    this.out.appendChild(p);
  };

  var launcher = null, panel = null, inlines = [], lastFocus = null, mode = "hidden";

  function hideAll() {
    mode = "hidden";
    if (launcher) launcher.hidden = true;
    if (panel) panel.root.hidden = true;
    inlines.forEach(function (b) { b.root.hidden = true; });
    syncDock();
  }

  function openPanel() {
    if (!panel) {
      panel = new Box("panel");
      document.body.appendChild(panel.root);
      if (mode === "fallback") panel.showFallback(fallbackMessage);
    }
    lastFocus = document.activeElement;
    panel.root.hidden = false;
    launcher.hidden = true;
    launcher.setAttribute("aria-expanded", "true");
    syncDock();
    if (panel.input && !panel.form.hidden) panel.input.focus();
    else if (panel.closeBtn) panel.closeBtn.focus();
  }

  Box.prototype.close = function () {
    this.root.hidden = true;
    launcher.hidden = inlines.length > 0;
    launcher.setAttribute("aria-expanded", "false");
    syncDock();
    if (lastFocus && lastFocus.focus && document.contains(lastFocus) && lastFocus !== document.body) lastFocus.focus();
    else launcher.focus();
  };

  var fallbackMessage = "";

  function mountLauncher() {
    launcher = el("button", { "class": "sga sga-launch", type: "button", "aria-haspopup": "dialog", "aria-expanded": "false" });
    launcher.appendChild(el("img", { src: ASSET_BASE + "guide-head.png", alt: "", "aria-hidden": "true", width: "40", height: "40", decoding: "async" }));
    launcher.appendChild(el("span", { text: HEADING }));
    launcher.addEventListener("click", openPanel);
    document.body.appendChild(launcher);
  }

  function mountInlines() {
    var spots = document.querySelectorAll('[data-signing-answers="inline"]');
    for (var i = 0; i < spots.length; i++) {
      var b = new Box("inline");
      spots[i].appendChild(b.root);
      if (mode === "fallback") b.showFallback(fallbackMessage);
      inlines.push(b);
    }
    // A page with the inline box does not also need the floating launcher.
    if (inlines.length && launcher) launcher.hidden = true;
    syncDock();
  }

  // Phones and small tablets (same 960px breakpoint as the site header's mobile
  // layout) get a slim bar docked to the bottom of the screen instead of the
  // floating pill. The page gets matching bottom padding so the footer and the
  // end of the page are never hidden behind the bar, and scroll-padding-bottom
  // so a keyboard-focused link is scrolled clear of it.
  var phoneQuery = window.matchMedia ? window.matchMedia("(max-width: 960px)") : null;
  function isPhone() {
    return phoneQuery ? phoneQuery.matches : window.innerWidth <= 960;
  }

  function syncDock() {
    if (!launcher) return;
    var on = isPhone() && !launcher.hidden && !launcher.classList.contains("sga-kbd") && mode !== "hidden";
    var root = document.documentElement;
    var body = document.body;
    if (on) {
      var h = Math.ceil(launcher.getBoundingClientRect().height) || 52;
      root.style.setProperty("--sga-dock", h + "px");
      if (!body.classList.contains("sga-docked")) {
        body.classList.add("sga-docked");
        body.style.paddingBottom = "var(--sga-dock)";
      }
      root.style.scrollPaddingBottom = "calc(var(--sga-dock) + 8px)";
      // Some pages scroll the body instead of the html element.
      body.style.scrollPaddingBottom = "calc(var(--sga-dock) + 8px)";
    } else if (body.classList.contains("sga-docked") || root.style.scrollPaddingBottom) {
      body.classList.remove("sga-docked");
      body.style.paddingBottom = "";
      root.style.scrollPaddingBottom = "";
      body.style.scrollPaddingBottom = "";
    }
  }

  // On-screen keyboard for another field on the page: hide the bar so it does
  // not sit on top of the keyboard. Simple check: a text field outside the
  // answers box has focus and the visible area has shrunk a lot.
  var tallest = 0;
  function isTextField(n) {
    if (!n || !n.tagName) return false;
    if (n.isContentEditable) return true;
    var tag = n.tagName.toLowerCase();
    if (tag === "textarea") return true;
    if (tag !== "input") return false;
    var t = (n.getAttribute("type") || "text").toLowerCase();
    return ["button", "submit", "reset", "checkbox", "radio", "range", "file", "color", "image", "hidden"].indexOf(t) < 0;
  }
  function checkKeyboard() {
    if (!launcher) return;
    var vv = window.visualViewport;
    var h = vv ? vv.height : window.innerHeight;
    if (h > tallest) tallest = h;
    var ae = document.activeElement;
    var other = isPhone() && isTextField(ae) && !(ae.closest && ae.closest(".sga"));
    var shrunk = tallest - h > 150;
    launcher.classList.toggle("sga-kbd", !!(other && shrunk));
    syncDock();
  }
  function watchKeyboard() {
    tallest = window.visualViewport ? window.visualViewport.height : window.innerHeight;
    document.addEventListener("focusin", function () { setTimeout(checkKeyboard, 50); setTimeout(checkKeyboard, 400); });
    document.addEventListener("focusout", function () { setTimeout(checkKeyboard, 50); setTimeout(checkKeyboard, 400); });
    if (window.visualViewport) window.visualViewport.addEventListener("resize", checkKeyboard);
    window.addEventListener("resize", function () {
      if (!isTextField(document.activeElement)) tallest = window.visualViewport ? window.visualViewport.height : window.innerHeight;
      checkKeyboard();
    });
    window.addEventListener("orientationchange", function () { tallest = 0; setTimeout(checkKeyboard, 500); });
    if (phoneQuery) {
      if (phoneQuery.addEventListener) phoneQuery.addEventListener("change", function () { avoidFooter(); syncDock(); });
      else if (phoneQuery.addListener) phoneQuery.addListener(function () { avoidFooter(); syncDock(); });
    }
  }

  // Desktop only: leave room under the footer so the floating pill never covers it at the end of the page.
  var spacerDone = false;
  function reserveSpace() {
    if (spacerDone || !launcher || isPhone()) return;
    var footer = document.querySelector("footer");
    if (!footer) return;
    spacerDone = true;
    var need = launcher.offsetHeight + 28;
    var sp = document.createElement("div");
    sp.setAttribute("aria-hidden", "true");
    sp.className = "sga-spacer";
    sp.style.height = need + "px";
    footer.parentNode.insertBefore(sp, footer.nextSibling);
  }

  function avoidFooter() {
    if (!launcher) return;
    launcher.style.top = "";
    if (isPhone()) {
      // Docked bar: no floating position to adjust.
      launcher.style.bottom = "";
      syncDock();
      return;
    }
    reserveSpace();
    var base = 16;
    var footer = document.querySelector("footer");
    launcher.style.bottom = base + "px";
    if (!footer) return;
    var f = footer.getBoundingClientRect();
    var h = launcher.offsetHeight;
    var vh = window.innerHeight;
    var top = vh - base - h;
    var bottom = vh - base;
    var overlaps = f.top < bottom && f.bottom > top;
    if (!overlaps) return;
    // Room below the footer inside the viewport: stay at the bottom.
    if (vh - f.bottom >= h + base + 8) return;
    // Room above the footer: lift the launcher just above it.
    if (f.top - 8 >= h + base) {
      launcher.style.bottom = (vh - f.top + 8) + "px";
      return;
    }
    // The footer fills the screen: sit just under the sticky site header instead.
    var head = document.querySelector("header.sh-header") || document.querySelector("body > header");
    var hb = head ? Math.max(0, head.getBoundingClientRect().bottom) : 0;
    launcher.style.bottom = "auto";
    launcher.style.top = (hb + 10) + "px";
  }

  // Client-side navigation in the app: hide on /s/ and /p/ pages.
  function watchRoute() {
    var check = function () {
      var hide = isSigningPage();
      if (launcher) launcher.hidden = hide || (panel && !panel.root.hidden) || mode === "hidden" || inlines.length > 0;
      if (panel && hide) panel.root.hidden = true;
      inlines.forEach(function (b) { if (hide) b.root.hidden = true; });
      syncDock();
    };
    ["pushState", "replaceState"].forEach(function (fn) {
      var orig = history[fn];
      history[fn] = function () { var r = orig.apply(this, arguments); setTimeout(check, 0); return r; };
    });
    window.addEventListener("popstate", check);
  }

  function start() {
    var style = el("style", { "data-signing-answers": "" });
    style.textContent = css;
    document.head.appendChild(style);
    fetch(API + "/ask", { credentials: "same-origin" })
      .then(function (r) { return r.ok ? r.json() : { status: "not_configured" }; })
      .catch(function () { return { status: "not_configured" }; })
      .then(function (st) {
        if (!st || st.status === "not_configured") { mode = "hidden"; return; }
        mode = st.status === "daily_limit" ? "fallback" : "ok";
        fallbackMessage = "Answers from the assistant are paused for today. Here are the most common answers.";
        mountLauncher();
        mountInlines();
        watchRoute();
        avoidFooter();
        watchKeyboard();
        syncDock();
        window.addEventListener("scroll", avoidFooter, { passive: true });
        window.addEventListener("resize", avoidFooter);
        setTimeout(avoidFooter, 800);
      });
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
