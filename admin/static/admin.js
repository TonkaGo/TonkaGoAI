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
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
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

    // Translation status (coverage per language group)
    var statusBtn = document.getElementById("btn-status");
    var statusSummary = document.getElementById("status-summary");
    var statusTable = document.getElementById("status-table");
    if (statusBtn) {
      statusBtn.addEventListener("click", function () {
        statusBtn.disabled = true;
        statusSummary.textContent = "Lade Status…";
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
              var state = g.out_of_sync ? "veraltet" : ((g.missing || []).length ? "unvollständig" : "aktuell");
              [g.source_path || "—", (g.present || []).join(", "), (g.missing || []).join(", ") || "—", state].forEach(function (cell) {
                var td = document.createElement("td");
                td.textContent = cell;
                tr.appendChild(td);
              });
              tbody.appendChild(tr);
            });
            statusTable.hidden = false;
            statusSummary.textContent = (report.groups || []).length + " Gruppen, " + missingCount + " fehlende Sprachen, " + staleCount + " veraltet.";
          })
          .catch(function (err) {
            statusSummary.textContent = "Fehler: " + err.message;
          })
          .finally(function () { statusBtn.disabled = false; });
      });
    }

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
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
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
      fetch("/admin/plugins/ai/providers/api")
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
      apiFetch("/admin/plugins/ai/providers/api", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ providers: providers })
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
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

  // Checks page
  var runChecksBtn = document.getElementById("btn-run-checks");
  if (runChecksBtn) {
    initChecksPage();
  }

  // Automations page (n8n-style studio inside the bundle)
  var flowList = document.getElementById("flow-list");
  if (flowList) {
    initAutomationsPage();
  }

  function initChecksPage() {
    var status = document.getElementById("checks-status");
    var result = document.getElementById("checks-result");
    var summary = document.getElementById("checks-summary");
    var tbody = document.querySelector("#checks-table tbody");

    function run() {
      runChecksBtn.disabled = true;
      status.hidden = false;
      status.textContent = "Prüfung läuft…";
      result.hidden = true;
      apiFetch("/admin/plugins/ai/checks/run", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function (report) {
          tbody.innerHTML = "";
          (report.findings || []).forEach(function (f) {
            var tr = document.createElement("tr");
            [f.path, f.severity, f.code, f.message].forEach(function (cell) {
              var td = document.createElement("td");
              td.textContent = cell || "";
              tr.appendChild(td);
            });
            tbody.appendChild(tr);
          });
          summary.textContent = report.scanned + " Seiten geprüft, " + (report.findings || []).length + " Befunde (" +
            report.started_at + " → " + report.finished_at + ").";
          result.hidden = false;
          status.textContent = "Fertig.";
        })
        .catch(function (err) {
          status.textContent = "Fehler: " + err.message;
        })
        .finally(function () {
          runChecksBtn.disabled = false;
        });
    }
    runChecksBtn.addEventListener("click", run);
  }

  function initAutomationsPage() {
    var listEl = document.getElementById("flow-list");
    var canvas = document.getElementById("flow-canvas");
    var nameInput = document.getElementById("flow-name");
    var triggerSelect = document.getElementById("flow-trigger");
    var triggerExtra = document.getElementById("flow-trigger-extra");
    var triggerValue = document.getElementById("flow-trigger-value");
    var enabledInput = document.getElementById("flow-enabled");
    var statusEl = document.getElementById("flow-status");
    var editor = document.getElementById("step-editor");
    var stepType = document.getElementById("step-type");
    var stepParams = document.getElementById("step-params");

    var flows = [];
    var current = null;
    var selectedStep = -1;

    var stepLabels = {
      ai_text: "KI-Text generieren",
      site_check: "Website-Prüfung",
      mail: "E-Mail senden",
      translate_object: "Objekt übersetzen",
      translate_page: "Seite übersetzen",
      create_object: "Objekt anlegen",
      update_object: "Objekt aktualisieren",
      publish_object: "Objekt veröffentlichen / zurückziehen",
      delete_object: "Objekt löschen",
      create_document: "Seite anlegen",
      update_document: "Seite bearbeiten",
      publish_document: "Seite veröffentlichen / zurückziehen",
      delete_document: "Seite löschen",
      http_request: "HTTP-Anfrage",
      log: "Notiz / Log",
    };
    var triggerLabels = {
      manual: "Manuell",
      schedule: "Zeitplan",
      new_object: "Neues Objekt",
      document_published: "Seite veröffentlicht",
      webhook: "Webhook",
    };
    var paramDefs = {
      ai_text: [{ key: "prompt", label: "Prompt", area: true }],
      site_check: [],
      mail: [
        { key: "document_id", label: "E-Mail-Dokument-ID" },
        { key: "recipients", label: "Empfänger (kommagetrennt)" },
        { key: "subject", label: "Betreff (optional)" },
      ],
      translate_object: [{ key: "object_id", label: "Objekt-ID" }],
      translate_page: [
        { key: "document_id", label: "Dokument-ID" },
        { key: "target_language", label: "Zielsprache (leer = nächste installierte)" },
      ],
      create_object: [
        { key: "class_key", label: "Klassen-Key" },
        { key: "key", label: "Schlüssel" },
        { key: "parent_id", label: "Eltern-ID (optional)" },
        { key: "data_json", label: "Daten (JSON)", area: true },
        { key: "published", label: "Veröffentlichen (true/false)" },
      ],
      update_object: [
        { key: "object_id", label: "Objekt-ID" },
        { key: "data_json", label: "Daten (JSON)", area: true },
        { key: "merge", label: "Mit Bestand mischen (true/false)" },
      ],
      publish_object: [
        { key: "object_id", label: "Objekt-ID" },
        { key: "published", label: "true = veröffentlichen, false = zurückziehen" },
      ],
      delete_object: [{ key: "object_id", label: "Objekt-ID" }],
      create_document: [
        { key: "key", label: "Schlüssel" },
        { key: "type", label: "Typ (page/snippet/link/folder/email)" },
        { key: "template", label: "Template (optional)" },
        { key: "language", label: "Sprache (optional)" },
        { key: "parent_id", label: "Eltern-ID (optional)" },
        { key: "seo_title", label: "Titel (optional)" },
        { key: "nav_name", label: "Navigation (optional)" },
        { key: "editables_json", label: "Editables (JSON-Liste)", area: true },
        { key: "published", label: "Veröffentlichen (true/false)" },
      ],
      update_document: [
        { key: "document_id", label: "Dokument-ID" },
        { key: "editables_json", label: "Editables (JSON-Liste)", area: true },
        { key: "seo_title", label: "Neuer Titel (ohne Editables)" },
        { key: "nav_name", label: "Neue Navigation (ohne Editables)" },
        { key: "published", label: "Veröffentlichen (true/false)" },
      ],
      publish_document: [
        { key: "document_id", label: "Dokument-ID" },
        { key: "published", label: "true = veröffentlichen, false = zurückziehen" },
      ],
      delete_document: [{ key: "document_id", label: "Dokument-ID" }],
      http_request: [
        { key: "method", label: "Methode (GET/POST/PUT/DELETE)" },
        { key: "url", label: "URL" },
        { key: "body", label: "Body (optional)", area: true },
        { key: "header_Content-Type", label: "Header Content-Type (optional)" },
        { key: "allow_private", label: "Private Ziele erlauben (true/false)" },
      ],
      log: [{ key: "message", label: "Nachricht", area: true }],
    };

    function showStatus(text) {
      statusEl.hidden = false;
      statusEl.textContent = text;
    }

    function loadFlows() {
      return apiFetch("/admin/plugins/ai/automations/list")
        .then(function (r) { return r.json(); })
        .then(function (data) {
          flows = Array.isArray(data) ? data : [];
          renderList();
        })
        .catch(function (err) { showStatus("Fehler beim Laden: " + err.message); });
    }

    function renderList() {
      listEl.innerHTML = "";
      flows.forEach(function (flow) {
        var li = document.createElement("li");
        var btn = document.createElement("button");
        btn.type = "button";
        btn.className = "btn btn-sm" + (current && current.id === flow.id ? " btn-primary" : "");
        btn.textContent = flow.name + (flow.enabled ? "" : " (aus)");
        btn.addEventListener("click", function () { selectFlow(flow); });
        li.appendChild(btn);
        listEl.appendChild(li);
      });
    }

    function selectFlow(flow) {
      current = JSON.parse(JSON.stringify(flow));
      selectedStep = -1;
      nameInput.value = current.name || "";
      triggerSelect.value = current.trigger_type || "manual";
      enabledInput.checked = current.enabled !== false;
      var extra = "";
      if (current.trigger_data) {
        extra = current.trigger_data.every_minutes || current.trigger_data.class_key || current.trigger_data.webhook_token || "";
      }
      triggerValue.value = extra;
      syncTriggerExtra();
      renderList();
      renderCanvas();
      editor.hidden = true;
    }

    function syncTriggerExtra() {
      var t = triggerSelect.value;
      triggerExtra.hidden = !(t === "schedule" || t === "new_object" || t === "webhook");
      triggerValue.placeholder =
        t === "schedule" ? "Minuten (z. B. 60)" :
        t === "webhook" ? "Webhook-Token (geheim, z. B. zufällig generieren)" :
        "Klassen-Key (z. B. shop_order)";
    }
    triggerSelect.addEventListener("change", syncTriggerExtra);

    function renderCanvas() {
      canvas.innerHTML = "";
      var empty = document.getElementById("canvas-empty");
      if (!current) {
        canvas.appendChild(empty);
        return;
      }
      var triggerNode = document.createElement("div");
      triggerNode.className = "flow-node flow-trigger";
      triggerNode.textContent = "Trigger: " + (triggerLabels[current.trigger_type] || current.trigger_type);
      canvas.appendChild(triggerNode);
      (current.steps || []).forEach(function (step, idx) {
        var arrow = document.createElement("div");
        arrow.className = "flow-arrow";
        arrow.textContent = "→";
        canvas.appendChild(arrow);
        var node = document.createElement("button");
        node.type = "button";
        node.className = "flow-node" + (idx === selectedStep ? " flow-node-selected" : "");
        node.textContent = (stepLabels[step.type] || step.type) + (step.params && step.params.prompt ? ": " + String(step.params.prompt).slice(0, 40) : "");
        node.addEventListener("click", function () { openStepEditor(idx); });
        canvas.appendChild(node);
      });
      var tail = document.createElement("div");
      tail.className = "flow-arrow";
      tail.textContent = "→ Ende";
      canvas.appendChild(tail);
    }

    function openStepEditor(idx) {
      selectedStep = idx;
      var step = current.steps[idx];
      stepType.value = step.type;
      var cont = document.getElementById("step-continue");
      if (cont) cont.checked = !!step.continue_on_error;
      renderStepParams(step);
      editor.hidden = false;
      renderCanvas();
    }

    function renderStepParams(step) {
      stepParams.innerHTML = "";
      (paramDefs[step.type] || []).forEach(function (def) {
        var group = document.createElement("div");
        group.className = "form-group";
        var label = document.createElement("label");
        label.textContent = def.label;
        var input;
        if (def.area) {
          input = document.createElement("textarea");
          input.rows = 3;
        } else {
          input = document.createElement("input");
          input.type = "text";
        }
        input.dataset.param = def.key;
        input.value = (step.params && step.params[def.key]) || "";
        group.appendChild(label);
        group.appendChild(input);
        stepParams.appendChild(group);
      });
    }
    stepType.addEventListener("change", function () {
      renderStepParams({ type: stepType.value, params: {} });
    });

    document.getElementById("btn-step-save").addEventListener("click", function () {
      if (!current || selectedStep < 0) return;
      var params = {};
      stepParams.querySelectorAll("[data-param]").forEach(function (input) {
        params[input.dataset.param] = input.value.trim();
      });
      var cont = document.getElementById("step-continue");
      current.steps[selectedStep] = { type: stepType.value, params: params, continue_on_error: cont ? cont.checked : false };
      editor.hidden = true;
      selectedStep = -1;
      renderCanvas();
    });

    document.getElementById("btn-step-delete").addEventListener("click", function () {
      if (!current || selectedStep < 0) return;
      current.steps.splice(selectedStep, 1);
      editor.hidden = true;
      selectedStep = -1;
      renderCanvas();
    });

    document.getElementById("btn-add-step").addEventListener("click", function () {
      if (!current) { showStatus("Erst einen Flow wählen oder neu erstellen."); return; }
      current.steps = current.steps || [];
      current.steps.push({ type: "ai_text", params: { prompt: "" } });
      openStepEditor(current.steps.length - 1);
    });

    document.getElementById("btn-new-flow").addEventListener("click", function () {
      current = { name: "", enabled: true, trigger_type: "manual", trigger_data: {}, steps: [] };
      selectedStep = -1;
      nameInput.value = "";
      triggerSelect.value = "manual";
      triggerValue.value = "";
      enabledInput.checked = true;
      syncTriggerExtra();
      editor.hidden = true;
      renderCanvas();
    });

    function collectFlow() {
      var triggerData = {};
      var t = triggerSelect.value;
      if (t === "schedule") {
        triggerData.every_minutes = parseInt(triggerValue.value, 10) || 60;
      } else if (t === "new_object") {
        triggerData.class_key = triggerValue.value.trim();
      } else if (t === "webhook") {
        triggerData.webhook_token = triggerValue.value.trim();
      }
      return {
        id: current && current.id ? current.id : 0,
        name: nameInput.value.trim(),
        enabled: enabledInput.checked,
        trigger_type: t,
        trigger_data: triggerData,
        steps: current ? current.steps || [] : [],
      };
    }

    document.getElementById("btn-save-flow").addEventListener("click", function () {
      if (!current) { showStatus("Erst einen Flow wählen oder neu erstellen."); return; }
      var flow = collectFlow();
      if (!flow.name) { showStatus("Bitte einen Namen geben."); return; }
      apiFetch("/admin/plugins/ai/automations/create", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(flow),
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function (saved) {
          showStatus("Flow gespeichert: " + saved.name);
          return loadFlows().then(function () {
            var found = flows.find(function (f) { return f.id === saved.id; });
            if (found) selectFlow(found);
          });
        })
        .catch(function (err) { showStatus("Fehler beim Speichern: " + err.message); });
    });

    document.getElementById("btn-run-flow").addEventListener("click", function () {
      if (!current || !current.id) { showStatus("Erst speichern, dann ausführen."); return; }
      apiFetch("/admin/plugins/ai/automations/" + current.id + "/run", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(envelopeError(t)); });
          return r.json();
        })
        .then(function (data) {
          showStatus(data.message || "Ausgeführt.");
          loadFlows();
        })
        .catch(function (err) { showStatus("Fehler: " + err.message); });
    });

    loadFlows();
  }
})();