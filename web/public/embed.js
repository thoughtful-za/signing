(function () {
  var ORIGIN = (document.currentScript && document.currentScript.src)
    ? new URL(document.currentScript.src).origin
    : "https://signing.co.za";

  function openSigning(code, options) {
    options = options || {};
    if (!code || !/^[0-9A-Za-z]{12,16}$/.test(code)) {
      throw new Error("Provide a 12 to 16 character signing code.");
    }
    var overlay = document.createElement("div");
    overlay.setAttribute("role", "dialog");
    overlay.setAttribute("aria-modal", "true");
    overlay.style.cssText = "position:fixed;inset:0;background:rgba(17,32,52,.55);z-index:2147483646;display:flex;align-items:center;justify-content:center;padding:16px;";
    var frame = document.createElement("iframe");
    frame.title = "Sign document";
    frame.src = ORIGIN + "/s/" + code;
    frame.style.cssText = "width:min(960px,100%);height:min(90vh,900px);border:0;border-radius:12px;background:#fff;";
    overlay.appendChild(frame);
    document.body.appendChild(overlay);

    function close() {
      window.removeEventListener("message", onMessage);
      overlay.remove();
    }
    function onMessage(event) {
      if (event.origin !== ORIGIN) return;
      if (event.data && event.data.type === "signing.completed") {
        if (typeof options.onComplete === "function") options.onComplete(event.data);
        close();
      }
    }
    overlay.addEventListener("click", function (e) {
      if (e.target === overlay) close();
    });
    window.addEventListener("message", onMessage);
    return { close: close };
  }

  window.SigningWidget = { open: openSigning };
})();
