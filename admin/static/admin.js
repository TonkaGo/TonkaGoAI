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
    setTimeout(function () { notice.hidden = true; }, 5000);
  }

  window.tonkagoAI = { showNotice: showNotice };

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

  // Provider configuration page
  var providersTable = document.getElementById("provider-tbody");
  if (providersTable) {
    initProvidersPage();
  }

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
        showNotice("Bitte Stichwörter eingeben.");
        return;
      }

      var type = typeSelect.value;
      var language = languageSelect.value;
      var tone = toneSelect.value;

      generateBtn.disabled = true;
      generateBtn.textContent = "Generiere…";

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
          if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
          return r.json();
        })
        .then(function (data) {
          resultTitle.textContent = data.title || "";
          resultDescription.textContent = data.description || "";
          resultContent.textContent = data.content || "";
          resultDiv.hidden = false;
          showNotice("Generierung abgeschlossen.");
        })
        .catch(function (err) {
          showNotice("Fehler bei der Generierung: " + err.message);
        })
        .finally(function () {
          generateBtn.disabled = false;
          generateBtn.textContent = "Generieren";
        });
    }

    generateBtn.addEventListener("click", generate);
    regenerateBtn.addEventListener("click", generate);

    acceptBtn.addEventListener("click", function () {
      var parentPath = document.getElementById("generate-parent").value.trim();
      var docKey = document.getElementById("generate-key").value.trim();
      if (!docKey) {
        showNotice("Bitte einen Dokumentschlüssel eingeben.");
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
              type: type === "page" ? "page" : "snippet",
              language: language
            })
          });
        })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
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
          if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
          return r.json();
        })
        .then(function () {
          showNotice("Dokument erfolgreich erstellt.");
          // Optionally redirect to the document
          // window.location.href = "/admin/documents/" + doc.id;
        })
        .catch(function (err) {
          showNotice("Fehler beim Erstellen: " + err.message);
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
                  if (items.length === 0) throw new Error("Ordner nicht gefunden: " + segment);
                  return items[0].id;
                });
            }
            if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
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
          var opt = document.createElement("option");
          opt.value = lang.code;
          opt.textContent = lang.name || lang.code;
          targetSelect.appendChild(opt);
        });
      })
      .catch(function (err) {
        showNotice("Fehler beim Laden der Sprachen: " + err.message);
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
        showNotice("Fehler beim Laden der Dokumente: " + err.message);
      });

    translateBtn.addEventListener("click", function () {
      var sourceId = translateSource.value;
      var targetLang = targetSelect.value;
      var inherit = inheritCheck.checked;

      if (!sourceId) {
        showNotice("Bitte ein Quelldokument auswählen.");
        return;
      }
      if (!targetLang) {
        showNotice("Bitte eine Zielsprache auswählen.");
        return;
      }

      progressDiv.hidden = false;
      resultsDiv.hidden = true;
      progressFill.style.width = "0%";
      progressText.textContent = "Erstelle Übersetzung…";

      apiFetch("/admin/api/v1/documents/" + sourceId + "/translations/create", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ language: targetLang, inherit: inherit })
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
          return r.json();
        })
        .then(function (doc) {
          progressFill.style.width = "100%";
          progressText.textContent = "Übersetzung erstellt: " + doc.path;
          resultsDiv.hidden = false;
          var li = document.createElement("li");
          li.textContent = "✓ " + doc.path + " (" + doc.language + ")";
          resultsList.appendChild(li);
          showNotice("Übersetzung erfolgreich erstellt.");
        })
        .catch(function (err) {
          progressText.textContent = "Fehler: " + err.message;
          showNotice("Fehler bei der Übersetzung: " + err.message);
        });
    });
  }

  function initProvidersPage() {
    var providers = [];
    var dialog = document.getElementById("provider-dialog");
    var form = document.getElementById("provider-form");
    var dialogTitle = document.getElementById("dialog-title");
    var indexInput = document.getElementById("provider-index");
    var nameInput = document.getElementById("provider-name");
    var kindInput = document.getElementById("provider-kind");
    var baseURLInput = document.getElementById("provider-baseurl");
    var apiKeyInput = document.getElementById("provider-apikey");
    var apikeyHint = document.getElementById("apikey-hint");
    var modelInput = document.getElementById("provider-model");
    var tasksDiv = document.getElementById("provider-tasks");
    var priorityInput = document.getElementById("provider-priority");
    var disabledInput = document.getElementById("provider-disabled");

    function loadProviders() {
      fetch("/admin/plugins/ai/providers")
        .then(function (r) { return r.json(); })
        .then(function (data) {
          providers = data || [];
          renderTable();
        })
        .catch(function (err) {
          showNotice("Fehler beim Laden der Anbieter: " + err.message);
        });
    }

    function renderTable() {
      providersTable.innerHTML = "";
      if (providers.length === 0) {
        providersTable.innerHTML = '<tr><td colspan="7" class="placeholder">Keine Anbieter konfiguriert. Klicke auf "Anbieter hinzufügen".</td></tr>';
        return;
      }
      providers.forEach(function (p, idx) {
        var tr = document.createElement("tr");
        var tasks = (p.tasks || []).join(", ") || "alle";
        var status = p.disabled ? "Deaktiviert" : "Aktiv";
        tr.innerHTML =
          "<td>" + escapeHtml(p.name) + "</td>" +
          "<td>" + escapeHtml(p.kind) + "</td>" +
          "<td>" + escapeHtml(p.model || "-") + "</td>" +
          "<td>" + escapeHtml(tasks) + "</td>" +
          "<td>" + p.priority + "</td>" +
          "<td>" + status + "</td>" +
          "<td>" +
            '<button type="button" class="btn btn-sm" data-action="edit" data-index="' + idx + '">Bearbeiten</button> ' +
            '<button type="button" class="btn btn-sm" data-action="test" data-index="' + idx + '">Test</button> ' +
            '<button type="button" class="btn btn-sm btn-danger" data-action="delete" data-index="' + idx + '">Löschen</button>' +
          "</td>";
        providersTable.appendChild(tr);
      });
    }

    function openDialog(idx) {
      form.reset();
      if (idx >= 0 && idx < providers.length) {
        var p = providers[idx];
        dialogTitle.textContent = "Anbieter bearbeiten";
        indexInput.value = idx;
        nameInput.value = p.name || "";
        kindInput.value = p.kind || "openai";
        baseURLInput.value = p.base_url || "";
        modelInput.value = p.model || "";
        priorityInput.value = p.priority || 0;
        disabledInput.checked = p.disabled || false;
        apikeyHint.hidden = !p.has_api_key;
        apiKeyInput.value = "";
        // Set tasks
        var checkboxes = tasksDiv.querySelectorAll("input[type=checkbox]");
        checkboxes.forEach(function (cb) {
          cb.checked = (p.tasks || []).indexOf(cb.value) >= 0;
        });
      } else {
        dialogTitle.textContent = "Anbieter hinzufügen";
        indexInput.value = "-1";
        apikeyHint.hidden = true;
      }
      dialog.showModal();
    }

    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var idx = parseInt(indexInput.value, 10);
      var tasks = [];
      tasksDiv.querySelectorAll("input[type=checkbox]:checked").forEach(function (cb) {
        tasks.push(cb.value);
      });
      var provider = {
        name: nameInput.value.trim(),
        kind: kindInput.value,
        base_url: baseURLInput.value.trim(),
        model: modelInput.value.trim(),
        tasks: tasks,
        priority: parseInt(priorityInput.value, 10) || 0,
        disabled: disabledInput.checked
      };
      // Only send API key if user entered one
      var apiKey = apiKeyInput.value.trim();
      if (apiKey) {
        provider.api_key = apiKey;
      } else if (idx >= 0 && providers[idx].has_api_key) {
        // Keep existing key - send empty to indicate no change
        provider.api_key = "";
      }
      if (idx >= 0) {
        providers[idx] = provider;
      } else {
        providers.push(provider);
      }
      saveProviders();
      dialog.close();
    });

    function saveProviders() {
      apiFetch("/admin/plugins/ai/providers", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ providers: providers })
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
          return r.json();
        })
        .then(function (data) {
          providers = data || [];
          renderTable();
          showNotice("Anbieter gespeichert.");
        })
        .catch(function (err) {
          showNotice("Fehler beim Speichern: " + err.message);
        });
    }

    function testProvider(idx) {
      if (idx < 0 || idx >= providers.length) return;
      var p = providers[idx];
      showNotice("Teste Verbindung zu " + p.name + "…");
      apiFetch("/admin/plugins/ai/providers/test", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: p.name })
      })
        .then(function (r) { return r.json(); })
        .then(function (data) {
          if (data.ok) {
            showNotice("✓ " + p.name + ": " + (data.message || "Verbindung erfolgreich"));
          } else {
            showNotice("✗ " + p.name + ": " + (data.message || "Verbindung fehlgeschlagen"));
          }
        })
        .catch(function (err) {
          showNotice("Fehler beim Testen: " + err.message);
        });
    }

    providersTable.addEventListener("click", function (e) {
      var btn = e.target.closest("button[data-action]");
      if (!btn) return;
      var action = btn.getAttribute("data-action");
      var idx = parseInt(btn.getAttribute("data-index"), 10);
      if (action === "edit") {
        openDialog(idx);
      } else if (action === "test") {
        testProvider(idx);
      } else if (action === "delete") {
        if (confirm("Anbieter wirklich löschen?")) {
          providers.splice(idx, 1);
          saveProviders();
        }
      }
    });

    document.getElementById("btn-add-provider").addEventListener("click", function () {
      openDialog(-1);
    });

    document.getElementById("btn-cancel-provider").addEventListener("click", function () {
      dialog.close();
    });

    document.getElementById("btn-save-providers").addEventListener("click", function () {
      saveProviders();
    });

    function escapeHtml(str) {
      if (!str) return "";
      var div = document.createElement("div");
      div.textContent = str;
      return div.innerHTML;
    }

    loadProviders();
  }
})();