// TonkaGoAI admin pages: stateless helpers shared by the section pages.
// All data flows through the core admin API (same-origin, CSRF from
// /auth/me); this file only handles notices and progressive enhancement.
(function () {
  "use strict";

  var tx = window.aiText;
  var notice = document.getElementById("notice");

  function showNotice(message) {
    if (!notice) return;
    notice.textContent = message;
    notice.hidden = false;
    setTimeout(function () { notice.hidden = true; }, 5000);
  }

  // Asks in the studio's own dialog (bridge action "confirm"). The
  // studio iframe is sandboxed without modals, so window.confirm is
  // always false there; it only serves a page opened on its own.
  function confirmDialog(message, options) {
    if (window.parent === window) return Promise.resolve(window.confirm(message));
    return new Promise(function (resolve) {
      var nonce = Date.now() + "-" + Math.random().toString(36).slice(2);
      function onReply(event) {
        var data = event.data;
        if (event.origin !== window.location.origin || event.source !== window.parent) return;
        if (!data || data["tonkago-bridge"] !== true || data.reply !== nonce) return;
        window.removeEventListener("message", onReply);
        if (!data.ok) showNotice(tx("Confirmation not possible: {reason}", { reason: data.message || tx("Studio does not respond.") }));
        resolve(data.ok === true && data.payload === true);
      }
      window.addEventListener("message", onReply);
      window.parent.postMessage({
        "tonkago-bridge": true, version: 1, action: "confirm", nonce: nonce,
        payload: Object.assign({ message: message }, options || {})
      }, window.location.origin);
    });
  }

  window.tonkagoAI = { showNotice: showNotice, confirm: confirmDialog };

  // CSRF token cache (fetched once from /auth/me, reused for all writes)
  var csrfToken = null;

  function getCSRFToken() {
    if (csrfToken) return Promise.resolve(csrfToken);
    return fetch("/admin/api/v1/auth/me")
      .then(function (r) { return r.json(); })
      .then(function (data) {
        csrfToken = data.csrf_token || "";
        return csrfToken;
      })
      .catch(function () {
        csrfToken = "";
        return "";
      });
  }

  function apiFetch(url, options) {
    options = options || {};
    options.headers = options.headers || {};
    return getCSRFToken().then(function (token) {
      if (token && options.method && options.method !== "GET") {
        options.headers["X-CSRF-Token"] = token;
      }
      return fetch(url, options);
    });
  }

  // Extracts the human message from the core error envelope
  // ({error:{code,message,fields}}) or a flat {message} body; plain
  // text responses (bundle http.Error) pass through unchanged.
  function envelopeError(text) {
    try {
      var j = JSON.parse(text);
      var m = j && j.error && typeof j.error.message === "string" ? j.error.message : "";
      if (!m && j && typeof j.message === "string") m = j.message;
      if (!m && j && typeof j.error === "string") m = j.error;
      if (m) return m;
    } catch (ignore) { /* not JSON: use raw text */ }
    return text;
  }

  // Provider page: providers.js

  // Translation page
  var translateSource = document.getElementById("translate-source");
  if (translateSource) {
    initTranslationPage();
  }

  // Generate page
  var generateKeywords = document.getElementById("generate-keywords");
  if (generateKeywords) {
    initGeneratePage();
  }

  function initGeneratePage() {
    var typeSelect = document.getElementById("generate-type");
    var keywordsInput = document.getElementById("generate-keywords");
    var languageSelect = document.getElementById("generate-language");
    var toneSelect = document.getElementById("generate-tone");
    var generateBtn = document.getElementById("btn-generate");
    var resultDiv = document.getElementById("generate-result");
    var resultTitle = document.getElementById("result-title");
    var resultDescription = document.getElementById("result-description");
    var resultContent = document.getElementById("result-content");
    var acceptBtn = document.getElementById("btn-accept");
    var regenerateBtn = document.getElementById("btn-regenerate");

    function generate() {
      var keywords = keywordsInput.value.trim();
      if (!keywords) {
        showNotice(tx("Please enter keywords."));
        return;
      }

      var type = typeSelect.value;
      var language = languageSelect.value;
      var tone = toneSelect.value;

      generateBtn.disabled = true;
      generateBtn.textContent = tx("Generating…");

      // Call the AI generate endpoint (will be implemented in bundle)
      apiFetch("/admin/plugins/ai/generate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          type: type,
          keywords: keywords,
          language: language,
          tone: tone
        })
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function (data) {
          resultTitle.textContent = data.title || "";
          resultDescription.textContent = data.description || "";
          resultContent.textContent = data.content || "";
          resultDiv.hidden = false;
          showNotice(tx("Generation finished."));
        })
        .catch(function (err) {
          showNotice(tx("Generation failed: {reason}", { reason: err.message }));
        })
        .finally(function () {
          generateBtn.disabled = false;
          generateBtn.textContent = tx("Generate");
        });
    }

    generateBtn.addEventListener("click", generate);
    regenerateBtn.addEventListener("click", generate);

    acceptBtn.addEventListener("click", function () {
      var parentPath = document.getElementById("generate-parent").value.trim();
      var docKey = document.getElementById("generate-key").value.trim();
      if (!docKey) {
        showNotice(tx("Please enter a document key."));
        return;
      }
      createDocument(parentPath, docKey);
    });

    function createDocument(parentPath, docKey) {
      var type = typeSelect.value;
      var language = languageSelect.value;
      var title = resultTitle.textContent;
      var description = resultDescription.textContent;
      var content = resultContent.textContent;

      // Step 1: Ensure parent folder exists (or use root)
      var parentPromise;
      if (!parentPath || parentPath === "/") {
        parentPromise = Promise.resolve(null);
      } else {
        parentPromise = ensureFolder(parentPath);
      }

      parentPromise
        .then(function (parentId) {
          // Step 2: Create the document
          return apiFetch("/admin/api/v1/documents", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              parent_id: parentId,
              key: docKey,
              type: type === "document" ? "document" : "snippet",
              language: language
            })
          });
        })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function (doc) {
          // Step 3: Save editables (title, description, content)
          var editables = [
            { name: "title", type: "text", data: JSON.stringify({ text: title }) },
            { name: "description", type: "text", data: JSON.stringify({ text: description }) },
            { name: "content", type: "wysiwyg", data: JSON.stringify({ text: content }) }
          ];
          return apiFetch("/admin/api/v1/documents/" + doc.id + "/save", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ editables: editables })
          });
        })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function () {
          showNotice(tx("Document created."));
          // Optionally redirect to the document
          // window.location.href = "/admin/documents/" + doc.id;
        })
        .catch(function (err) {
          showNotice(tx("Creation failed: {reason}", { reason: err.message }));
        });
    }

    function ensureFolder(path) {
      // Normalize path: remove leading/trailing slashes, split into segments
      var segments = path.replace(/^\/+|\/+$/g, "").split("/").filter(Boolean);
      if (segments.length === 0) return Promise.resolve(null);

      var parentId = null;
      var chain = Promise.resolve();

      segments.forEach(function (segment) {
        chain = chain.then(function () {
          var url = "/admin/api/v1/documents";
          if (parentId) url += "?parent_id=" + parentId;
          return apiFetch(url, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              parent_id: parentId,
              key: segment,
              type: "folder"
            })
          }).then(function (r) {
            if (r.status === 409) {
              // Folder already exists: fetch it
              return apiFetch("/admin/api/v1/documents/grid?q=" + encodeURIComponent(segment) + "&type=folder&per_page=1")
                .then(function (r2) { return r2.json(); })
                .then(function (data) {
                  var items = data.items || [];
                  if (items.length === 0) throw new Error(tx("Folder not found: {name}", { name: segment }));
                  return items[0].id;
                });
            }
            if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
            return r.json();
          }).then(function (result) {
            parentId = typeof result === "number" ? result : result.id;
          });
        });
      });

      return chain.then(function () { return parentId; });
    }
  }

  function initTranslationPage() {
    var targetSelect = document.getElementById("translate-target");
    var inheritCheck = document.getElementById("translate-inherit");
    var translateBtn = document.getElementById("btn-translate");
    var progressDiv = document.getElementById("translate-progress");
    var progressFill = document.getElementById("progress-fill");
    var progressText = document.getElementById("progress-text");
    var resultsDiv = document.getElementById("translate-results");
    var resultsList = document.getElementById("results-list");

    // Load available languages
    apiFetch("/admin/api/v1/languages")
      .then(function (r) { return r.json(); })
      .then(function (languages) {
        if (!Array.isArray(languages)) return;
        languages.forEach(function (lang) {
          if (!lang.active) return;
          var opt = document.createElement("option");
          opt.value = lang.code;
          opt.textContent = lang.name || lang.code;
          targetSelect.appendChild(opt);
        });
      })
      .catch(function (err) {
        showNotice(tx("Loading languages failed: {reason}", { reason: err.message }));
      });

    // Load documents (simple list for now - could be enhanced with search)
    apiFetch("/admin/api/v1/documents/grid?per_page=100")
      .then(function (r) { return r.json(); })
      .then(function (data) {
        var docs = data.items || data;
        if (!Array.isArray(docs)) return;
        docs.forEach(function (doc) {
          var opt = document.createElement("option");
          opt.value = doc.id;
          opt.textContent = doc.path + " (" + doc.language + ")";
          translateSource.appendChild(opt);
        });
      })
      .catch(function (err) {
        showNotice(tx("Loading documents failed: {reason}", { reason: err.message }));
      });

    // Translation status (coverage per language group)
    var statusBtn = document.getElementById("btn-status");
    var statusSummary = document.getElementById("status-summary");
    var statusTable = document.getElementById("status-table");
    if (statusBtn) {
      statusBtn.addEventListener("click", function () {
        statusBtn.disabled = true;
        statusSummary.textContent = tx("Loading status…");
        apiFetch("/admin/plugins/ai/translate/status")
          .then(function (r) {
            if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
            return r.json();
          })
          .then(function (report) {
            var tbody = statusTable.querySelector("tbody");
            tbody.innerHTML = "";
            var missingCount = 0;
            var staleCount = 0;
            (report.groups || []).forEach(function (g) {
              missingCount += (g.missing || []).length;
              if (g.out_of_sync) staleCount++;
              var tr = document.createElement("tr");
              var state = g.out_of_sync ? tx("outdated") : ((g.missing || []).length ? tx("incomplete") : tx("up to date"));
              [g.source_path || "—", (g.present || []).join(", "), (g.missing || []).join(", ") || "—", state].forEach(function (cell) {
                var td = document.createElement("td");
                td.textContent = cell;
                tr.appendChild(td);
              });
              tbody.appendChild(tr);
            });
            statusTable.hidden = false;
            statusSummary.textContent = tx("{groups} groups, {missing} missing languages, {outdated} outdated.", { groups: (report.groups || []).length, missing: missingCount, outdated: staleCount });
          })
          .catch(function (err) {
            statusSummary.textContent = tx("Error: {reason}", { reason: err.message });
          })
          .finally(function () { statusBtn.disabled = false; });
      });
    }

    var aiTranslateBtn = document.getElementById("btn-translate-ai");
    translateBtn.addEventListener("click", function () { translatePage(false); });
    aiTranslateBtn.addEventListener("click", function () { translatePage(true); });
    function translatePage(useAI) {
      var sourceId = translateSource.value;
      var targetLang = targetSelect.value;
      var inherit = inheritCheck.checked;

      if (!sourceId) {
        showNotice(tx("Please select a source document."));
        return;
      }
      if (!targetLang) {
        showNotice(tx("Please select a target language."));
        return;
      }

      progressDiv.hidden = false;
      resultsDiv.hidden = true;
      progressFill.style.width = "0%";
      progressText.textContent = tx("Creating translation…");

      translateBtn.disabled = aiTranslateBtn.disabled = true;
      var endpoint = useAI ? "/admin/plugins/ai/actions/translate-page" : "/admin/api/v1/documents/" + sourceId + "/translations/create";
      apiFetch(endpoint, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(useAI ? { id: Number(sourceId), language: targetLang } : { language: targetLang, inherit: inherit })
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function (doc) {
          progressFill.style.width = "100%";
          if (useAI) {
            progressText.textContent = doc.message;
            showNotice(doc.message);
            return;
          }
          progressText.textContent = tx("Translation created: {path}", { path: doc.path });
          resultsDiv.hidden = false;
          var li = document.createElement("li");
          li.textContent = "✓ " + doc.path + " (" + doc.language + ")";
          resultsList.appendChild(li);
          showNotice(tx("Translation created."));
        })
        .catch(function (err) {
          progressText.textContent = tx("Error: {reason}", { reason: err.message });
          showNotice(tx("Translation failed: {reason}", { reason: err.message }));
        })
        .finally(function () { translateBtn.disabled = aiTranslateBtn.disabled = false; });
    }
  }

  // Checks page: checks.js

  // Automations page: automations.js (node editor)
})();