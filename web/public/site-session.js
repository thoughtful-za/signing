/* Signing.co.za public pages: show "Dashboard" in the top bar when this
   browser is signed in. The hint in localStorage holds no secret (only "1").
   The real check is GET /api/v1/auth/me, which renews an expired short-lived
   sign-in the same way the app does, without replacing the long-lived one.
   A 503, a rate limit or a network error never changes the buttons and never
   clears the hint. Only a clear "not signed in" answer (401 or 403) does. */
(function () {
  var KEY = "signing-signed-in";
  var root = document.documentElement;

  function readHint() {
    try { return localStorage.getItem(KEY) === "1"; } catch (e) { return false; }
  }
  function apply(signedIn) {
    root.classList.toggle("signing-signed-in", signedIn);
    try {
      if (signedIn) localStorage.setItem(KEY, "1");
      else localStorage.removeItem(KEY);
    } catch (e) {}
  }

  function check() {
    var req;
    try {
      req = fetch("/api/v1/auth/me", { credentials: "same-origin", cache: "no-store", headers: { Accept: "application/json" } });
    } catch (e) {
      return;
    }
    req.then(function (res) {
      if (res.status === 401 || res.status === 403) {
        apply(false);
        return null;
      }
      if (!res.ok) return null;
      return res.json().then(function (data) {
        if (!data || typeof data !== "object") return;
        // Waiting for the authenticator code means sign-in is not finished yet.
        apply(!data.pending2fa && !!data.user);
      }, function () {});
    }).catch(function () {});
  }

  // Another tab signed in or logged out.
  window.addEventListener("storage", function (e) {
    if (e.key === KEY || e.key === null) root.classList.toggle("signing-signed-in", readHint());
  });
  // Back/forward cache: the page may be shown again after logging out elsewhere.
  window.addEventListener("pageshow", function (e) {
    if (e.persisted) {
      root.classList.toggle("signing-signed-in", readHint());
      check();
    }
  });

  check();
})();
