// TonkaGoAI admin pages: stateless helpers shared by the section pages.
// All data flows through the core admin API (same-origin, CSRF from
// /auth/me); this file only handles notices and progressive enhancement.
(function () {
  "use strict";

  var notice = document.getElementById("notice");

  function showNotice(message) {
    if (!notice) return;
    notice.textContent = message;
    notice.hidden = false;
  }

  window.tonkagoAI = { showNotice: showNotice };
})();