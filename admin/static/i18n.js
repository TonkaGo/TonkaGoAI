// Texts of the bundle pages. The code uses English texts; the page
// carries the translations of the user's language (layout.html).
(function () {
  "use strict";
  var labels = {};
  var source = document.getElementById("ai-labels");
  try {
    labels = (source && JSON.parse(source.textContent)) || {};
  } catch (e) { /* English */ }

  // aiText translates text and fills its {name} placeholders.
  window.aiText = function (text, values) {
    var translated = Object.prototype.hasOwnProperty.call(labels, text) ? labels[text] : text;
    if (!values) return translated;
    return translated.replace(/\{(\w+)\}/g, function (match, name) {
      return Object.prototype.hasOwnProperty.call(values, name) ? String(values[name]) : match;
    });
  };
  window.aiLocale = document.documentElement.lang || "en";
})();
