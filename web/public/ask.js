/*
 * Signing.co.za answers box & guided assistant: "Get the answers now".
 * One self-contained script. Add it to a page with:
 *   <script src="/ask.js" defer></script>
 * Optional inline version inside page content:
 *   <div data-signing-answers="inline"></div>
 * It never shows on client signing pages (/s/...), template preview pages (/p/...),
 * /plan.html, inside embedded frames, or on other websites.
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

  // Never show on client signing pages (/s/...), shared template preview pages (/p/...),
  // the legal partner review sample (/partner/...), or /plan.html.
  function isHiddenPage() {
    var p = location.pathname || "";
    return /^\/(s|p|partner)(\/|$)/.test(p) || p === "/plan.html";
  }
  if (isHiddenPage()) return;
  if (window.top !== window.self) return; // never inside the embed.js frame

  var API = "/api/v1";
  var CONTACT = "sterling@thoughtful.co.za";
  var HEADING = "Get the answers now";
  var SUBTITLE = "or ask AI do it for you";
  var RUN_STORAGE_KEY = "sg_guide_run_v1";

  // Hard-coded safety lists (second defense layer; server validates first).
  var ALLOWED_ROUTES = {
    "/": 1, "/login": 1, "/signup": 1, "/app": 1, "/app/businesses/new": 1,
    "/app/profile": 1, "/app/security": 1, "/app/sessions": 1,
    "/features": 1, "/docs": 1, "/whitepaper": 1,
    "/help/enable-2fa": 1, "/help/roles": 1
  };
  var SERIOUS_CONTROLS = {
    "signup.submit": 1, "login.submit": 1, "login.magic": 1,
    "sec.2fa_start": 1, "sec.2fa_confirm": 1, "sec.2fa_disable_open": 1, "sec.2fa_disable_submit": 1,
    "pw.submit": 1, "acct.disable_open": 1, "acct.disable_submit": 1,
    "sess.revoke_all": 1, "pkg.send": 1, "pkg.countersign": 1, "pkg.decline": 1,
    "tpl.save_existing": 1, "tpl.preview_toggle": 1, "team.inv_submit": 1,
    "spec.area": 1, "keys.create_submit": 1, "settings.require_2fa": 1, "settings.save": 1
  };
  var SENSITIVE_CONTROLS = {
    "signup.password": 1, "signup.email_code": 1, "signup.wa_code": 1,
    "login.password": 1, "login.totp": 1,
    "sec.2fa_code": 1, "sec.2fa_disable_code": 1,
    "pw.current": 1, "pw.code": 1, "pw.new": 1, "pw.confirm": 1,
    "spec.area": 1
  };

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
    { q: "Can I take payments with Signing.co.za?", a: "Not yet. Get paid, including invoices and EFT or PayShap payments, is not released yet.", link: ["/features", "See features"] }
  ];

  var css = [
    ".sga[hidden],.sga [hidden]{display:none!important}",
    ".sga-launch{position:fixed;right:16px;bottom:16px;z-index:900;display:flex;align-items:center;gap:8px;padding:6px 16px 6px 6px;border-radius:999px;border:1px solid #33507A;background:#112034;color:#F8FAFC;font:600 15px/1.2 'Plus Jakarta Sans',system-ui,sans-serif;box-shadow:0 8px 24px rgba(0,0,0,.35);cursor:pointer}",
    ".sga-launch img{width:40px;height:40px;border-radius:50%;background:#F6F2EA;object-fit:cover;object-position:center}",
    ".sga-launch:hover{background:#1C324E}",
    ".sga-panel{position:fixed;right:16px;bottom:16px;z-index:901;width:min(400px,calc(100vw - 32px));max-height:min(640px,calc(100dvh - 32px));display:flex;flex-direction:column;background:#112034;color:#F8FAFC;border:1px solid #33507A;border-radius:16px;box-shadow:0 20px 50px rgba(0,0,0,.45);font:400 15px/1.5 'Plus Jakarta Sans',system-ui,sans-serif;overflow:hidden}",
    ".sga-inline{display:block;background:#112034;color:#F8FAFC;border:1px solid #233A59;border-radius:16px;padding:20px;font:400 15px/1.5 'Plus Jakarta Sans',system-ui,sans-serif;margin:24px 0}",
    ".sga-head{display:flex;align-items:center;gap:12px;padding:14px 16px 6px}",
    ".sga-inline .sga-head{padding:0 0 6px}",
    ".sga-dog{width:56px;height:56px;flex:0 0 auto;border-radius:50%;background:#F6F2EA;object-fit:cover;object-position:center}",
    ".sga-titles{flex:1;min-width:0}",
    ".sga-sub{margin:2px 0 0;font-size:13px;line-height:1.3;font-weight:500;color:#CBD5E1}",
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
    ".sga-state.sga-waiting{margin:28px 0;padding:18px 16px;font-size:19px;font-weight:600;line-height:1.4;text-align:center;color:#F8FAFC;background:#192B44;border:1px solid #33507A;border-radius:12px}",
    ".sga-help{display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin:4px 0 0;font-size:13px;color:#CBD5E1}",
    ".sga-help button{min-height:36px;min-width:52px;padding:4px 14px;border-radius:999px;border:1px solid #3F8F6A;background:#0B2E22;color:#F8FAFC;font:600 13px 'Plus Jakarta Sans',system-ui,sans-serif;cursor:pointer}",
    ".sga-help button:hover{border-color:#10B981}",
    ".sga-help button[aria-disabled=true]{opacity:.6;cursor:default}",
    ".sga-common{margin:8px 0 0;padding:0;list-style:none}",
    ".sga-common li{padding:10px 0;border-top:1px solid #233A59}",
    ".sga-common strong{display:block;margin-bottom:4px}",
    ".sga :focus-visible{outline:3px solid #10B981;outline-offset:2px}",
    /* Guided assistant overlay: non-blocking spotlight dim + highlight ring + Guide card (Stop is the only button) */
    ".sgg-dim{position:fixed;background:rgba(7,15,27,.42);pointer-events:none;z-index:920}",
    ".sgg-ring{position:fixed;pointer-events:none;z-index:921;border-radius:10px;box-shadow:0 0 0 3px #10B981,0 0 0 8px rgba(16,185,129,.28);transition:top .22s ease,left .22s ease,width .22s ease,height .22s ease}",
    ".sgg-card{position:fixed;z-index:925;width:min(350px,calc(100vw - 24px));background:#112034;color:#F8FAFC;border:1px solid #33507A;border-radius:16px;box-shadow:0 18px 44px rgba(0,0,0,.52);padding:12px 14px;font:400 14px/1.45 'Plus Jakarta Sans',system-ui,sans-serif;transition:top .24s ease,left .24s ease}",
    ".sgg-top{display:flex;align-items:center;gap:10px}",
    ".sgg-dog{width:44px;height:44px;flex:0 0 auto;border-radius:50%;background:#F6F2EA;object-fit:cover;object-position:center}",
    ".sgg-meta{flex:1;min-width:0}",
    ".sgg-step{font-size:12px;font-weight:700;color:#34D399;letter-spacing:.01em}",
    ".sgg-title{font-size:15px;font-weight:800;color:#F8FAFC;margin:1px 0 0}",
    ".sgg-stop{flex:0 0 auto;min-height:36px;padding:0 14px;border-radius:999px;border:1px solid #EF4444;background:#2A1215;color:#FECACA;font:700 13px 'Plus Jakarta Sans',system-ui,sans-serif;cursor:pointer}",
    ".sgg-stop:hover{background:#451A1F;color:#fff}",
    ".sgg-note{margin:8px 0 0;font-size:14.5px;color:#F8FAFC}",
    ".sgg-ex{margin:4px 0 0;font-size:12.5px;color:#93C5FD}",
    ".sgg-hint{margin:6px 0 0;font-size:12px;color:#94A3B8}",
    ".sgg-reply-form{margin:8px 0 0}",
    ".sgg-reply{width:100%;box-sizing:border-box;padding:8px 10px;border-radius:9px;border:1px solid #33507A;background:#0B1523;color:#F8FAFC;font:inherit;font-size:14px}",
    ".sgg-reply::placeholder{color:#94A3B8}",
    ".sgg-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}",
    "@media (max-width:960px){.sga-launch{left:0;right:0;bottom:0;top:auto!important;width:100%;box-sizing:border-box;justify-content:flex-start;gap:12px;min-height:52px;padding:6px 16px;padding-left:max(16px,env(safe-area-inset-left,0px));padding-right:max(16px,env(safe-area-inset-right,0px));padding-bottom:calc(6px + env(safe-area-inset-bottom,0px));border-radius:0;border:0;border-top:1px solid #33507A;background:#112034;box-shadow:0 -6px 18px rgba(0,0,0,.28);font-size:15px}.sga-launch img{width:38px;height:38px}.sga-launch.sga-kbd{display:none!important}.sga-spacer{display:none!important}.sgg-card{left:8px!important;right:8px!important;width:auto!important;max-width:none;border-radius:14px}}",
    "@media (max-width:480px){.sga-panel{right:8px;left:8px;bottom:8px;width:auto;max-height:calc(100dvh - 16px)}.sga-dog{width:48px;height:48px}.sga-title{font-size:18px}.sga-row{flex-wrap:wrap}.sga-btn{width:100%}}",
    "@media (prefers-reduced-motion:reduce){.sgg-ring,.sgg-card{transition:none!important}}",
    "@media (prefers-reduced-motion:no-preference){.sga-panel{animation:sga-in .16s ease-out}@keyframes sga-in{from{opacity:0;transform:translateY(8px)}to{opacity:1;transform:none}}}"
  ].join("\n");

  var reducedMotionQuery = window.matchMedia ? window.matchMedia("(prefers-reduced-motion: reduce)") : null;
  function prefersReducedMotion() {
    return !!(reducedMotionQuery && reducedMotionQuery.matches);
  }

  function el(tag, attrs, children) {
    var n = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      if (k === "text") n.textContent = attrs[k];
      else n.setAttribute(k, attrs[k]);
    });
    (children || []).forEach(function (c) { if (c) n.appendChild(c); });
    return n;
  }

  function safeHref(href) {
    if (/^https:\/\/(www\.)?signing\.co\.za(\/[^\s]*)?$/.test(href)) return href;
    if (/^\/[A-Za-z0-9/_.#-]*$/.test(href)) return href;
    if (href === "mailto:" + CONTACT) return href;
    return null;
  }

  function appendInline(parent, text) {
    var re = /(\*{2}([^*]+)\*{2})|(\[([^\]]+)\]\(([^)\s]+)\))|(https:\/\/(?:www\.)?signing\.co\.za\/[^\s)]*)|([A-Za-z0-9._%+-]+@[A-Za-z0-9-]+\.[A-Za-z.]+)/g;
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

  // ---- Privacy-safe page context (never reads document text or field values) ----
  function currentPageName() {
    var p = location.pathname || "/";
    if (p === "/") return "home";
    if (p === "/login") return "login";
    if (p === "/signup") return "signup";
    if (p === "/app") return "dashboard";
    if (p === "/app/businesses/new") return "business_new";
    if (p === "/app/profile") return "profile";
    if (p === "/app/security") return "security";
    if (p === "/app/sessions") return "sessions";
    if (/^\/app\/b\/[^/]+\/packages\/[^/]+/.test(p)) return "package_detail";
    if (/^\/app\/b\/[^/]+/.test(p)) return "workspace";
    return "public";
  }

  function currentRole() {
    var rEl = document.querySelector("[data-sg-role]");
    if (rEl) {
      var r = rEl.getAttribute("data-sg-role");
      if (r === "Admin" || r === "Manager" || r === "Filer" || r === "Clerk") return r;
    }
    var aEl = document.querySelector("[data-sg-auth]");
    if (aEl) {
      var a = aEl.getAttribute("data-sg-auth");
      if (a === "signed_in" || a === "signed_out") return a;
    }
    if (/^\/app(\/|$)/.test(location.pathname || "")) return "signed_in";
    return "signed_out";
  }

  function collectRegisteredControls() {
    var nodes = document.querySelectorAll("[data-sg-control]");
    var out = [], seen = {};
    for (var i = 0; i < nodes.length && out.length < 40; i++) {
      var n = nodes[i];
      var id = n.getAttribute("data-sg-control");
      if (!id || seen[id] || !/^[a-z0-9_.]+$/.test(id)) continue;
      if (n.offsetParent === null && n.tagName !== "BODY") continue;
      seen[id] = 1;
      var st = "visible";
      if (n.disabled) st = "disabled";
      else if (n.tagName === "INPUT" || n.tagName === "TEXTAREA") {
        // Check only filled vs empty boolean; NEVER read or send value.
        st = (n.value && n.value.length > 0) ? "filled" : "empty";
      }
      out.push({ id: id, state: st });
    }
    return out;
  }

  // Extract email/phone locally in memory only (never sent to Gemini or sessionStorage).
  function extractLocalSlots(raw) {
    var slots = {};
    if (!raw) return slots;
    var em = raw.match(/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/);
    if (em) slots.email = em[0];
    var ph = raw.match(/(?:\+27|0)\s*\d[\d\s-]{7,11}\d/);
    if (ph) slots.phone = ph[0].replace(/^\+27\s*/, "0").trim();
    return slots;
  }

  // ---- Local conversation intent parser (0 API calls for common replies) ----
  function parseLocalIntent(text, isPending) {
    var s = String(text || "").toLowerCase().trim().replace(/[.!,?]+$/g, "");
    if (!s) return null;
    if (/^(stop|cancel|quit|end|never ?mind|abort|no thanks|nee|cha)$/.test(s)) return "stop";
    if (isPending && /^(no|nope|not now)$/.test(s)) return "stop";
    if (/^(do it|you do it|yes do it|do it for me|do the rest|take over|auto|go ahead|doen dit|doen dit vir my|yenza)$/.test(s) ||
        /\b(do it for me|do the rest|you do it|take over)\b/.test(s)) return "do";
    if (/^(show|show me|show me how|guide|guide me|let me|let me do it|i'?ll do it|wys my|ngibonise|bonisa)$/.test(s) ||
        /\b(show me|guide me|let me do it)\b/.test(s)) return "show";
    if (!isPending && /^(back|go back|previous|prev|terug)$/.test(s)) return "back";
    if (!isPending && /^(next|continue|carry on|done|go on|resume|ready|ok|okay|verder)$/.test(s)) return "next";
    if (isPending && /^(yes|yep|yeah|ok|okay|sure|please|go|ja|yebo)$/.test(s)) return "show";
    // Short unclear reply while waiting for mode choice defaults to showing.
    if (isPending && s.indexOf("?") < 0 && s.split(/\s+/).length <= 3) return "show";
    return null;
  }

  // ---- Guide Runner (two modes: "show" and "do", Stop is the only button) ----
  var pendingGuide = null; // { plan, recordId, localSlots, box }
  var activeRun = null;    // { plan, mode, stepIndex, recordId, localSlots, switched, waitingUser, timer, cleanup, expectedPath }
  var guideUI = null;      // { dims[4], ring, card, dog, stepLabel, titleEl, noteEl, exEl, hintEl, replyForm, replyInput, stopBtn, sr }

  function sendGuideEvent(recordId, recipe, mode, outcome, stepLabel) {
    if (!recordId || !/^[0-9]{8}T[0-9]{6}-[0-9a-f]{16}$/.test(recordId)) return;
    getCSRF().then(function (tok) {
      return fetch(API + "/ask/guide-event", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": tok },
        body: JSON.stringify({ id: recordId, recipe: recipe || "", mode: mode || "", outcome: outcome, step: stepLabel || "" })
      });
    }).catch(function () {});
  }

  function saveRunState() {
    if (!activeRun) {
      try { sessionStorage.removeItem(RUN_STORAGE_KEY); } catch (e) {}
      return;
    }
    try {
      sessionStorage.setItem(RUN_STORAGE_KEY, JSON.stringify({
        plan: activeRun.plan,
        mode: activeRun.mode,
        stepIndex: activeRun.stepIndex,
        recordId: activeRun.recordId,
        switched: activeRun.switched
      }));
    } catch (e) {}
  }

  function loadRunState() {
    try {
      var raw = sessionStorage.getItem(RUN_STORAGE_KEY);
      if (!raw) return null;
      var data = JSON.parse(raw);
      if (!data || !data.plan || !Array.isArray(data.plan.steps) || !data.plan.steps.length) return null;
      return data;
    } catch (e) { return null; }
  }

  function ensureGuideUI() {
    if (guideUI) return guideUI;
    var dims = [];
    for (var i = 0; i < 4; i++) {
      var d = el("div", { "class": "sga sgg-dim", "aria-hidden": "true" });
      d.hidden = true;
      document.body.appendChild(d);
      dims.push(d);
    }
    var ring = el("div", { "class": "sga sgg-ring", "aria-hidden": "true" });
    ring.hidden = true;
    document.body.appendChild(ring);

    var sr = el("div", { "class": "sgg-sr", role: "status", "aria-live": "polite", "aria-atomic": "true" });
    document.body.appendChild(sr);

    var dog = el("img", { "class": "sgg-dog", src: ASSET_BASE + "helper-avatar.png", alt: "", "aria-hidden": "true", width: "44", height: "44" });
    var stepLabel = el("div", { "class": "sgg-step" });
    var titleEl = el("div", { "class": "sgg-title" });
    var meta = el("div", { "class": "sgg-meta" }, [stepLabel, titleEl]);
    var stopBtn = el("button", { "class": "sgg-stop", type: "button", text: "Stop" });
    stopBtn.addEventListener("click", function () { stopGuide("stopped", "Stopped. You can ask again anytime."); });
    var top = el("div", { "class": "sgg-top" }, [dog, meta, stopBtn]);

    var noteEl = el("p", { "class": "sgg-note" });
    var exEl = el("p", { "class": "sgg-ex" });
    exEl.hidden = true;
    var hintEl = el("p", { "class": "sgg-hint" });

    var replyInput = el("input", {
      "class": "sgg-reply",
      type: "text",
      maxlength: "200",
      autocomplete: "off",
      enterkeyhint: "send",
      "aria-label": "Reply to guide (for example: do the rest, show me, back, or carry on)",
      placeholder: "Reply: do it, show me, back, next..."
    });
    var replyForm = el("form", { "class": "sgg-reply-form", novalidate: "" }, [replyInput]);
    replyForm.addEventListener("submit", function (e) {
      e.preventDefault();
      var txt = replyInput.value.trim();
      if (!txt) return;
      replyInput.value = "";
      handleRunCommand(txt);
    });

    var card = el("div", {
      "class": "sga sgg-card",
      role: "dialog",
      "aria-label": "Signing.co.za guide",
      "data-sg-guide-card": "true"
    }, [top, noteEl, exEl, hintEl, replyForm]);
    card.hidden = true;
    document.body.appendChild(card);

    guideUI = {
      dims: dims, ring: ring, card: card, dog: dog, stepLabel: stepLabel,
      titleEl: titleEl, noteEl: noteEl, exEl: exEl, hintEl: hintEl,
      replyForm: replyForm, replyInput: replyInput, stopBtn: stopBtn, sr: sr
    };
    return guideUI;
  }

  function hideHighlight() {
    if (!guideUI) return;
    guideUI.ring.hidden = true;
    for (var i = 0; i < 4; i++) guideUI.dims[i].hidden = true;
  }

  function positionSpotlightAndCard(targetEl) {
    var ui = ensureGuideUI();
    var vw = window.innerWidth, vh = window.innerHeight;
    ui.card.hidden = false;

    if (!targetEl || !document.contains(targetEl)) {
      hideHighlight();
      ui.card.style.top = isPhone() ? "12px" : "24px";
      ui.card.style.bottom = "auto";
      if (!isPhone()) ui.card.style.left = Math.max(12, vw - ui.card.offsetWidth - 20) + "px";
      return;
    }

    var r = targetEl.getBoundingClientRect();
    var pad = 5;
    var top = Math.max(0, r.top - pad);
    var left = Math.max(0, r.left - pad);
    var width = Math.min(vw - left, r.width + pad * 2);
    var height = Math.min(vh - top, r.height + pad * 2);

    ui.ring.hidden = false;
    ui.ring.style.top = top + "px";
    ui.ring.style.left = left + "px";
    ui.ring.style.width = Math.max(24, width) + "px";
    ui.ring.style.height = Math.max(24, height) + "px";

    // 4 non-blocking dim rects around the spotlight so the highlighted control stays 100% usable.
    var d = ui.dims;
    d[0].hidden = false; d[0].style.top = "0px"; d[0].style.left = "0px"; d[0].style.width = vw + "px"; d[0].style.height = top + "px";
    d[1].hidden = false; d[1].style.top = (top + height) + "px"; d[1].style.left = "0px"; d[1].style.width = vw + "px"; d[1].style.height = Math.max(0, vh - top - height) + "px";
    d[2].hidden = false; d[2].style.top = top + "px"; d[2].style.left = "0px"; d[2].style.width = left + "px"; d[2].style.height = height + "px";
    d[3].hidden = false; d[3].style.top = top + "px"; d[3].style.left = (left + width) + "px"; d[3].style.width = Math.max(0, vw - left - width) + "px"; d[3].style.height = height + "px";

    var ch = ui.card.offsetHeight || 160;
    var cw = ui.card.offsetWidth || 340;
    if (isPhone()) {
      // Never cover the highlighted control on phones: dock top if target is in lower half, else bottom.
      var targetMid = r.top + r.height / 2;
      if (targetMid > vh / 2) {
        ui.card.style.top = "10px";
        ui.card.style.bottom = "auto";
      } else {
        ui.card.style.top = "auto";
        ui.card.style.bottom = "10px";
      }
      return;
    }

    // Desktop: place card beside or below/above target without covering it.
    ui.card.style.bottom = "auto";
    var cardLeft = r.right + 16;
    var cardTop = Math.max(12, Math.min(vh - ch - 12, r.top - 8));
    if (cardLeft + cw > vw - 12) {
      cardLeft = r.left - cw - 16;
    }
    if (cardLeft < 12) {
      cardLeft = Math.max(12, Math.min(vw - cw - 12, r.left));
      cardTop = (r.bottom + 14 + ch <= vh - 12) ? (r.bottom + 14) : Math.max(12, r.top - ch - 14);
    }
    ui.card.style.left = cardLeft + "px";
    ui.card.style.top = cardTop + "px";
  }

  function findControl(id) {
    if (!id || !/^[a-z0-9_.]+$/.test(id)) return null;
    var list = document.querySelectorAll('[data-sg-control="' + id + '"]');
    for (var i = 0; i < list.length; i++) {
      if (list[i].offsetParent !== null) return list[i];
    }
    return list[0] || null;
  }

  function isControlSerious(id, node) {
    if (SERIOUS_CONTROLS[id]) return true;
    if (node && node.getAttribute("data-sg-serious") === "true") return true;
    return false;
  }

  function isControlSensitive(id, node) {
    if (SENSITIVE_CONTROLS[id]) return true;
    if (node && (node.getAttribute("data-sg-sensitive") === "true" || (node.tagName === "INPUT" && (node.type || "").toLowerCase() === "password"))) return true;
    return false;
  }

  var isSynthetic = false;
  function setReactValue(node, val) {
    isSynthetic = true;
    try {
      var proto = node.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype :
                  node.tagName === "SELECT" ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
      var desc = Object.getOwnPropertyDescriptor(proto, "value");
      if (desc && desc.set) desc.set.call(node, val);
      else node.value = val;
      node.dispatchEvent(new Event("input", { bubbles: true }));
      node.dispatchEvent(new Event("change", { bubbles: true }));
    } finally {
      isSynthetic = false;
    }
  }

  function clearStepCleanup() {
    if (!activeRun) return;
    if (activeRun.timer) { clearTimeout(activeRun.timer); activeRun.timer = null; }
    if (activeRun.cleanup) { activeRun.cleanup(); activeRun.cleanup = null; }
  }

  function stopGuide(outcome, message) {
    if (!activeRun) return;
    clearStepCleanup();
    var r = activeRun;
    activeRun = null;
    saveRunState();
    hideHighlight();
    if (guideUI) guideUI.card.hidden = true;
    if (launcher && !isHiddenPage() && inlines.length === 0 && (!panel || panel.root.hidden)) {
      launcher.hidden = false;
      syncDock();
    }
    var st = r.plan.steps[Math.min(r.stepIndex, r.plan.steps.length - 1)];
    var stepDesc = (r.stepIndex + 1) + "/" + r.plan.steps.length + ":" + (st ? (st.control || st.route || st.action) : "");
    sendGuideEvent(r.recordId, r.plan.recipe, r.switched ? "switched" : r.mode, outcome, stepDesc);
    if (guideUI && message) guideUI.sr.textContent = message;
    if (panel && message) {
      panel.addSystemNote(message);
    }
  }

  function finishGuide() {
    var title = activeRun ? activeRun.plan.title : "Task";
    stopGuide("finished", "All steps done for: " + title + ".");
  }

  function updateCardText(step, idx, total, mode, waitingMsg) {
    var ui = ensureGuideUI();
    ui.card.hidden = false;
    var modeText = mode === "do" ? "Doing it for you" : "Showing you";
    ui.stepLabel.textContent = "Step " + (idx + 1) + " of " + total + " · " + modeText;
    ui.titleEl.textContent = activeRun ? activeRun.plan.title : "";
    ui.noteEl.textContent = step.note || "";
    if (step.example) {
      ui.exEl.textContent = step.example;
      ui.exEl.hidden = false;
    } else {
      ui.exEl.hidden = true;
    }
    if (waitingMsg) {
      ui.hintEl.textContent = waitingMsg;
    } else if (mode === "do") {
      ui.hintEl.textContent = "Click or type on the page to take over, or type 'show me' or 'back' below.";
    } else {
      ui.hintEl.textContent = "Do this step on the page to move on, or type 'do the rest' or 'back' below.";
    }
    ui.sr.textContent = "Step " + (idx + 1) + " of " + total + ". " + (step.note || "") + (step.example ? " " + step.example : "");
  }

  function navigateToAllowed(route) {
    if (!ALLOWED_ROUTES[route]) return false;
    if (location.pathname === route) return true;
    // Try clicking an in-app SPA link first to avoid a full reload; fallback to location.assign.
    var link = document.querySelector('a[href="' + route + '"]');
    if (link) { link.click(); return true; }
    window.location.assign(route);
    return true;
  }

  function waitForControl(id, timeoutMs, cb) {
    var start = Date.now();
    (function poll() {
      if (!activeRun) return;
      var node = findControl(id);
      if (node) { cb(node); return; }
      if (Date.now() - start >= timeoutMs) { cb(null); return; }
      activeRun.timer = setTimeout(poll, 150);
    })();
  }

  function advanceStep(delta) {
    if (!activeRun) return;
    clearStepCleanup();
    var next = activeRun.stepIndex + (delta || 1);
    if (next < 0) next = 0;
    if (next >= activeRun.plan.steps.length) {
      finishGuide();
      return;
    }
    activeRun.stepIndex = next;
    activeRun.waitingUser = false;
    saveRunState();
    runCurrentStep();
  }

  function runCurrentStep() {
    if (!activeRun) return;
    clearStepCleanup();
    var run = activeRun;
    var steps = run.plan.steps;
    if (run.stepIndex >= steps.length) { finishGuide(); return; }
    var step = steps[run.stepIndex];
    var total = steps.length;

    // 1. Navigate step
    if (step.action === "navigate") {
      if (!ALLOWED_ROUTES[step.route]) {
        stopGuide("stuck", "That page is not allowed. Stopping here.");
        return;
      }
      updateCardText(step, run.stepIndex, total, run.mode);
      positionSpotlightAndCard(null);
      if (location.pathname === step.route) {
        run.timer = setTimeout(function () { advanceStep(1); }, prefersReducedMotion() ? 100 : 400);
        return;
      }
      if (run.mode === "do") {
        run.timer = setTimeout(function () {
          if (!activeRun) return;
          activeRun.stepIndex++;
          saveRunState();
          navigateToAllowed(step.route);
          activeRun.timer = setTimeout(runCurrentStep, 450);
        }, prefersReducedMotion() ? 150 : 750);
      } else {
        // Show mode: if there's a visible link to that route, highlight it; else navigate gently after a brief note.
        var navLink = document.querySelector('a[href="' + step.route + '"]');
        if (navLink && navLink.offsetParent !== null) {
          try { navLink.scrollIntoView({ behavior: prefersReducedMotion() ? "auto" : "smooth", block: "center" }); } catch (e) {}
          positionSpotlightAndCard(navLink);
          var onNavClick = function () { setTimeout(function () { advanceStep(1); }, 350); };
          navLink.addEventListener("click", onNavClick, { once: true });
          run.cleanup = function () { navLink.removeEventListener("click", onNavClick); };
        } else {
          run.timer = setTimeout(function () {
            if (!activeRun) return;
            activeRun.stepIndex++;
            saveRunState();
            navigateToAllowed(step.route);
            activeRun.timer = setTimeout(runCurrentStep, 450);
          }, prefersReducedMotion() ? 200 : 1200);
        }
      }
      return;
    }

    // 2. Explain-only step
    if (step.action === "explain") {
      updateCardText(step, run.stepIndex, total, run.mode, "Read this note, then type 'next' when ready.");
      positionSpotlightAndCard(null);
      if (run.mode === "do") {
        run.timer = setTimeout(function () { advanceStep(1); }, prefersReducedMotion() ? 600 : 2800);
      }
      return;
    }

    // 3. Control-targeted steps: wait up to 3.5s for React/API to render the control.
    updateCardText(step, run.stepIndex, total, run.mode);
    waitForControl(step.control, 3500, function (node) {
      if (!activeRun) return;
      if (!node) {
        var manual = "I could not find that control on this page right now. " + (step.note || "") + " You can do this step by hand, or ask again from the right page.";
        stopGuide("stuck", manual);
        return;
      }

      try { node.scrollIntoView({ behavior: prefersReducedMotion() ? "auto" : "smooth", block: "center" }); } catch (e) {}
      positionSpotlightAndCard(node);
      var reposition = function () { positionSpotlightAndCard(node); };
      window.addEventListener("scroll", reposition, { passive: true });
      window.addEventListener("resize", reposition);

      var serious = isControlSerious(step.control, node);
      var sensitive = isControlSensitive(step.control, node);
      var effAction = step.action;
      if (serious && (effAction === "click" || effAction === "type" || effAction === "select")) effAction = "wait_user";
      if (sensitive && (effAction === "click" || effAction === "type" || effAction === "select")) effAction = "wait_user";

      // Resolve value (server param or local browser-only email/phone slot; NEVER invent!)
      var fillVal = step.value || "";
      if (!fillVal && step.local_slot && run.localSlots && run.localSlots[step.local_slot]) {
        fillVal = run.localSlots[step.local_slot];
      }
      if ((effAction === "type" || effAction === "select") && !fillVal) {
        effAction = "wait_user";
      }

      // Track if user interacts with something else on the page
      var startPath = location.pathname + location.search;
      var onUserInteract = function (ev) {
        if (!activeRun || isSynthetic) return;
        if (ev.target && ev.target.closest && ev.target.closest(".sga")) return;
        if (run.mode === "do" && !run.waitingUser) {
          // Clicking or typing on the page during Do mode pauses it!
          run.waitingUser = true;
          if (run.timer) { clearTimeout(run.timer); run.timer = null; }
          updateCardText(step, run.stepIndex, total, run.mode, "Paused because you clicked or typed. Finish this step, or type 'carry on' below.");
        }
      };
      document.addEventListener("pointerdown", onUserInteract, true);
      document.addEventListener("keydown", onUserInteract, true);

      // Watch for completion by the person (used in Show mode AND for wait_user / serious / sensitive steps)
      var done = false;
      function markDone() {
        if (done || !activeRun) return;
        done = true;
        setTimeout(function () { advanceStep(1); }, 300);
      }

      var onNodeClick = function () {
        if (isSynthetic) return;
        if (effAction === "click" || effAction === "wait_user" || effAction === "point") {
          if (node.tagName !== "INPUT" && node.tagName !== "TEXTAREA" && node.tagName !== "SELECT") {
            markDone();
          }
        }
      };
      var onNodeBlurOrChange = function () {
        if (isSynthetic) return;
        if (node.tagName === "SELECT") { markDone(); return; }
        if (node.tagName === "INPUT" || node.tagName === "TEXTAREA") {
          // Check only filled boolean (safe even on sensitive fields: never reads/stores the value).
          if (node.value && node.value.length > 0) markDone();
        }
      };
      var onNodeKeydown = function (e) {
        if (e.key === "Enter" && (node.tagName === "INPUT" || node.tagName === "SELECT")) {
          if (node.value && node.value.length > 0) markDone();
        }
      };

      node.addEventListener("click", onNodeClick);
      node.addEventListener("blur", onNodeBlurOrChange);
      node.addEventListener("change", onNodeBlurOrChange);
      node.addEventListener("keydown", onNodeKeydown);

      // Detect if user navigated away to another spot
      var routePoll = setInterval(function () {
        if (!activeRun) { clearInterval(routePoll); return; }
        var cur = location.pathname + location.search;
        if (cur !== startPath) {
          clearInterval(routePoll);
          if (effAction === "click" && (step.control === "dash.open_business" || step.control.indexOf("ws.tab.") === 0)) {
            markDone();
          } else {
            run.waitingUser = true;
            updateCardText(step, run.stepIndex, total, run.mode, "You moved to another spot. Type 'carry on' to continue from here, or press Stop.");
          }
        }
      }, 300);

      run.cleanup = function () {
        clearInterval(routePoll);
        window.removeEventListener("scroll", reposition);
        window.removeEventListener("resize", reposition);
        document.removeEventListener("pointerdown", onUserInteract, true);
        document.removeEventListener("keydown", onUserInteract, true);
        node.removeEventListener("click", onNodeClick);
        node.removeEventListener("blur", onNodeBlurOrChange);
        node.removeEventListener("change", onNodeBlurOrChange);
        node.removeEventListener("keydown", onNodeKeydown);
      };

      // ---- Show mode, or serious/sensitive/wait_user/point ----
      if (run.mode === "show" || effAction === "wait_user" || effAction === "point") {
        run.waitingUser = true;
        var waitHint = serious
          ? "Your turn: press this control yourself when ready."
          : sensitive
          ? "Your turn: type this private detail yourself (the assistant never reads or fills it)."
          : effAction === "point"
          ? "Look here on the page, then click it or type 'next' below to move on."
          : (run.mode === "do" ? "Your turn: enter your detail here, then leave the box or type 'carry on'." : null);
        updateCardText(step, run.stepIndex, total, run.mode, waitHint);
        return;
      }

      // ---- Do mode on safe, non-serious, non-sensitive control ----
      var pace = prefersReducedMotion() ? 120 : 850;
      if (effAction === "click") {
        run.timer = setTimeout(function () {
          if (!activeRun || activeRun.waitingUser) return;
          isSynthetic = true; try { node.click(); } finally { isSynthetic = false; }
          markDone();
        }, pace);
        return;
      }

      if (effAction === "select") {
        run.timer = setTimeout(function () {
          if (!activeRun || activeRun.waitingUser) return;
          setReactValue(node, fillVal);
          markDone();
        }, pace);
        return;
      }

      if (effAction === "type") {
        run.timer = setTimeout(function () {
          if (!activeRun || activeRun.waitingUser) return;
          if (prefersReducedMotion()) {
            setReactValue(node, fillVal);
            markDone();
            return;
          }
          var idx = 0;
          setReactValue(node, "");
          (function typeNext() {
            if (!activeRun || activeRun.waitingUser) return;
            idx++;
            setReactValue(node, fillVal.slice(0, idx));
            if (idx < fillVal.length) {
              activeRun.timer = setTimeout(typeNext, 50);
            } else {
              activeRun.timer = setTimeout(markDone, 450);
            }
          })();
        }, pace);
      }
    });
  }

  function startGuide(plan, mode, recordId, localSlots) {
    if (!plan || !plan.steps || !plan.steps.length) return;
    if (activeRun) stopGuide("stopped");
    pendingGuide = null;
    if (panel) panel.root.hidden = true;
    if (launcher) launcher.hidden = true;
    syncDock();
    activeRun = {
      plan: plan,
      mode: mode === "do" ? "do" : "show",
      stepIndex: 0,
      recordId: recordId || "",
      localSlots: localSlots || {},
      switched: false,
      waitingUser: false,
      timer: null,
      cleanup: null
    };
    saveRunState();
    runCurrentStep();
  }

  function handleRunCommand(text) {
    if (!activeRun) return;
    var intent = parseLocalIntent(text, false);
    if (intent === "stop") {
      stopGuide("stopped", "Stopped. Ask anytime if you want to start again.");
      return;
    }
    if (intent === "do") {
      if (activeRun.mode !== "do") activeRun.switched = true;
      activeRun.mode = "do";
      activeRun.waitingUser = false;
      saveRunState();
      runCurrentStep();
      return;
    }
    if (intent === "show") {
      if (activeRun.mode !== "show") activeRun.switched = true;
      activeRun.mode = "show";
      activeRun.waitingUser = false;
      saveRunState();
      runCurrentStep();
      return;
    }
    if (intent === "back") {
      advanceStep(-1);
      return;
    }
    if (intent === "next") {
      if (activeRun.waitingUser && activeRun.mode === "do") {
        // Carry on from where we paused
        advanceStep(1);
      } else {
        advanceStep(1);
      }
      return;
    }
    // Otherwise open the panel and send as a short guide follow-up reply
    openPanel();
    if (panel) {
      panel.input.value = text;
      panel.submit(true);
    }
  }

  // Global Escape stops an active run immediately
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && activeRun) {
      e.preventDefault();
      stopGuide("stopped", "Stopped.");
    }
  });

  // ---- Answers Box UI ----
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
    this.dog = el("img", { "class": "sga-dog", src: ASSET_BASE + "helper-avatar.png", alt: "", "aria-hidden": "true", width: "56", height: "56", decoding: "async" });
    this.title = el("h2", { "class": "sga-title", id: this.id + "-title", text: HEADING });
    this.sub = el("p", { "class": "sga-sub", text: SUBTITLE });
    var titles = el("div", { "class": "sga-titles" }, [this.title, this.sub]);
    var head = el("div", { "class": "sga-head" }, [this.dog, titles]);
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
    this.note = el("p", { "class": "sga-note", id: this.id + "-note", text: "What you type here goes to our AI assistant to answer and guide you. Do not paste passwords, codes, or private client details." });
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

  Box.prototype.setDog = function () {
    // The Helper portrait stays the same in every state.
  };

  Box.prototype.addSystemNote = function (text) {
    var am = el("div", { "class": "sga-msg sga-a" }, [el("span", { "class": "sga-who", text: "Guide" }), el("p", { text: text })]);
    this.out.appendChild(am);
    this.state.textContent = text;
  };

  Box.prototype.submit = function (forceGuideReply) {
    var self = this;
    if (this.busy) return;
    var q = this.input.value.trim();
    if (!q) {
      this.state.textContent = "Type your question first, then choose Get answer.";
      this.input.focus();
      return;
    }

    // Handle local replies to a pending guide or active run without an AI call.
    if (pendingGuide) {
      var pIntent = parseLocalIntent(q, true);
      if (pIntent === "stop") {
        var pg = pendingGuide;
        pendingGuide = null;
        this.input.value = "";
        this.addTurn(q, "No problem. Ask anytime if you want me to guide you.", "");
        sendGuideEvent(pg.recordId, pg.plan.recipe, "ask", "declined", "0");
        return;
      }
      if (pIntent === "show" || pIntent === "do") {
        var pg2 = pendingGuide;
        this.input.value = "";
        this.addTurn(q, pIntent === "do" ? "Starting now. Press Stop or Escape anytime." : "Showing you step by step. Press Stop or Escape anytime.", "");
        startGuide(pg2.plan, pIntent, pg2.recordId, pg2.localSlots);
        return;
      }
    }
    if (activeRun && !forceGuideReply) {
      var aIntent = parseLocalIntent(q, false);
      if (aIntent) {
        this.input.value = "";
        handleRunCommand(q);
        return;
      }
    }

    var localSlots = extractLocalSlots(q);
    var isReply = !!(forceGuideReply || pendingGuide || activeRun);
    var activeRecipe = activeRun ? activeRun.plan.recipe : (pendingGuide ? pendingGuide.plan.recipe : "");

    this.busy = true;
    this.button.setAttribute("aria-disabled", "true");
    this.setDog("working");
    this.state.textContent = "Working on your answer.";
    this.state.classList.add("sga-waiting");
    if (this.starters) this.starters.hidden = true;
    var payload = {
      question: q,
      page: location.pathname,
      page_name: currentPageName(),
      role: currentRole(),
      controls: collectRegisteredControls(),
      history: this.history.slice(-3),
      guide_reply: isReply,
      active_recipe: activeRecipe
    };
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
      self.doneWaiting();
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

      // Handle validated guide plan returned by the server
      var g = res.body.guide;
      if (g && Array.isArray(g.steps) && g.steps.length > 0) {
        if (g.mode === "show" || g.mode === "do") {
          startGuide(g, g.mode, res.body.id, localSlots);
        } else {
          pendingGuide = { plan: g, recordId: res.body.id || "", localSlots: localSlots, box: self };
        }
      } else {
        pendingGuide = null;
      }
    }).catch(function () {
      self.busy = false;
      self.button.removeAttribute("aria-disabled");
      self.doneWaiting();
      self.showFallback("The assistant cannot answer right now. Here are the most common answers.");
    });
  };

  // Waiting is over: shrink the status line again and bring the suggested
  // questions back only while no answer has been shown yet.
  Box.prototype.doneWaiting = function () {
    this.state.classList.remove("sga-waiting");
    if (this.starters) this.starters.hidden = this.out.children.length > 0 || this.form.hidden;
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
    if (this.starters) this.starters.hidden = true;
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
    if (activeRun) stopGuide("stopped");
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
    launcher.hidden = inlines.length > 0 || !!activeRun;
    launcher.setAttribute("aria-expanded", "false");
    syncDock();
    if (lastFocus && lastFocus.focus && document.contains(lastFocus) && lastFocus !== document.body) lastFocus.focus();
    else if (!launcher.hidden) launcher.focus();
  };

  var fallbackMessage = "";

  function mountLauncher() {
    launcher = el("button", { "class": "sga sga-launch", type: "button", "aria-haspopup": "dialog", "aria-expanded": "false" });
    launcher.appendChild(el("img", { src: ASSET_BASE + "helper-avatar.png", alt: "", "aria-hidden": "true", width: "40", height: "40", decoding: "async" }));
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
    if (inlines.length && launcher) launcher.hidden = true;
    syncDock();
  }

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
      body.style.scrollPaddingBottom = "calc(var(--sga-dock) + 8px)";
    } else if (body.classList.contains("sga-docked") || root.style.scrollPaddingBottom) {
      body.classList.remove("sga-docked");
      body.style.paddingBottom = "";
      root.style.scrollPaddingBottom = "";
      body.style.scrollPaddingBottom = "";
    }
  }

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

  var spacerDone = false;
  function reserveSpace() {
    if (spacerDone || !launcher || isPhone()) return;
    var footer = document.querySelector("footer");
    if (!footer) return;
    spacerDone = true;
    /* No empty band under the footer (Eric, 27 Dec 2026): the launcher moves above the footer instead. */
    return;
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
    if (vh - f.bottom >= h + base + 8) return;
    if (f.top - 8 >= h + base) {
      launcher.style.bottom = (vh - f.top + 8) + "px";
      return;
    }
    var head = document.querySelector("header.sh-header") || document.querySelector("body > header");
    var hb = head ? Math.max(0, head.getBoundingClientRect().bottom) : 0;
    launcher.style.bottom = "auto";
    launcher.style.top = (hb + 10) + "px";
  }

  function watchRoute() {
    var check = function () {
      var hide = isHiddenPage();
      if (hide && activeRun) stopGuide("stopped");
      if (launcher) launcher.hidden = hide || (panel && !panel.root.hidden) || !!activeRun || mode === "hidden" || inlines.length > 0;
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

  function resumeSavedRun() {
    var saved = loadRunState();
    if (!saved || isHiddenPage()) return;
    activeRun = {
      plan: saved.plan,
      mode: saved.mode === "do" ? "do" : "show",
      stepIndex: saved.stepIndex || 0,
      recordId: saved.recordId || "",
      localSlots: {},
      switched: !!saved.switched,
      waitingUser: false,
      timer: null,
      cleanup: null
    };
    if (launcher) launcher.hidden = true;
    syncDock();
    setTimeout(runCurrentStep, 350);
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
        if (mode === "ok") resumeSavedRun();
      });
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
  else start();
})();
