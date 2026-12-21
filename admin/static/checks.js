// TonkaGoAI site check page: runs the report, opens a finding's page in
// the studio (iframe bridge "open", fallback: studio URL) and fills
// missing content for every language version of the page, by hand or
// with AI suggestions. All text goes through textContent.
(function () {
  "use strict";

  const runButton = document.getElementById("btn-run-checks");
  if (!runButton) return;

  const BASE = "/admin/plugins/ai/checks";
  const $ = (id) => document.getElementById(id);
  const el = (tag, className, text) => {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  };
  const severityLabels = { error: "Fehler", warning: "Warnung", hint: "Hinweis" };
  const fixLabels = {
    seo_title: "SEO-Titel",
    seo_description: "SEO-Beschreibung",
    image_alt: "Alt-Text",
    text: "Text",
  };

  let csrf = null;
  async function post(path, body) {
    if (csrf === null) {
      try {
        const me = await (await fetch("/admin/api/v1/auth/me", { credentials: "same-origin" })).json();
        csrf = me.csrf_token || "";
      } catch (e) {
        csrf = "";
      }
    }
    const res = await fetch(BASE + path, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
      body: JSON.stringify(body || {}),
    });
    const text = await res.text();
    let data = {};
    try { data = text ? JSON.parse(text) : {}; } catch (e) { data = { message: text }; }
    if (!res.ok) throw new Error(data.message || data.error || res.statusText);
    return data;
  }

  function bridge(action, payload, timeoutMs) {
    return new Promise((resolve, reject) => {
      if (window.parent === window) {
        reject(new Error("no studio"));
        return;
      }
      const nonce = Date.now() + "-" + Math.random().toString(36).slice(2);
      const onReply = (event) => {
        if (event.origin !== window.location.origin) return;
        const data = event.data;
        if (!data || data["tonkago-bridge"] !== true || data.reply !== nonce) return;
        window.removeEventListener("message", onReply);
        if (data.ok) resolve(data.payload); else reject(new Error(data.message));
      };
      window.addEventListener("message", onReply);
      window.parent.postMessage({ "tonkago-bridge": true, version: 1, action, nonce, payload }, window.location.origin);
      setTimeout(() => {
        window.removeEventListener("message", onReply);
        reject(new Error("bridge timeout"));
      }, timeoutMs || 4000);
    });
  }

  function openDocument(id) {
    bridge("open", { kind: "document", id: id }).catch(() => {
      const url = "/admin/documents/" + encodeURIComponent(id);
      try { window.top.location.href = url; } catch (e) { window.location.href = url; }
    });
  }

  function notify(message) {
    if (window.tonkagoAI && window.tonkagoAI.showNotice) window.tonkagoAI.showNotice(message);
  }

  let findings = [];

  function visible(f) {
    switch ($("checks-filter").value) {
      case "fixable": return Boolean(f.fix);
      case "error": return f.severity === "error";
      case "warning": return f.severity === "error" || f.severity === "warning";
      default: return true;
    }
  }

  function render() {
    const tbody = document.querySelector("#checks-table tbody");
    tbody.replaceChildren();
    const rows = findings.filter(visible);
    if (!rows.length) {
      const tr = el("tr");
      const td = el("td", "hint", "Keine Befunde in dieser Ansicht.");
      td.colSpan = 5;
      tr.appendChild(td);
      tbody.appendChild(tr);
      return;
    }
    for (const f of rows) {
      const tr = el("tr");
      const page = el("td");
      if (f.document_id) {
        const link = el("button", "link-button", f.path);
        link.type = "button";
        link.title = "Seite im Studio öffnen";
        link.addEventListener("click", () => openDocument(f.document_id));
        page.appendChild(link);
      } else {
        page.textContent = f.path || "";
      }
      tr.appendChild(page);
      tr.appendChild(el("td", "", f.language || ""));
      tr.appendChild(el("td", "checks-severity is-" + f.severity, severityLabels[f.severity] || f.severity));
      tr.appendChild(el("td", "", f.message));
      const action = el("td", "checks-action");
      if (f.document_id) {
        const open = el("button", "is-small", "Öffnen");
        open.type = "button";
        open.addEventListener("click", () => openDocument(f.document_id));
        action.appendChild(open);
      }
      if (f.fix) {
        const fix = el("button", "is-small primary", "Ergänzen");
        fix.type = "button";
        fix.title = fixLabels[f.fix] + " in allen Sprachen ergänzen";
        fix.addEventListener("click", () => openFix(f));
        action.appendChild(fix);
      }
      tr.appendChild(action);
      tbody.appendChild(tr);
    }
  }

  const site = $("checks-site");
  post("/sites", {}).then((sites) => {
    for (const key of Object.keys(sites).sort()) site.add(new Option(key, key));
  }).catch((error) => {
    $("checks-status").hidden = false;
    $("checks-status").textContent = error.message;
  });
  site.addEventListener("change", () => { $("checks-result").hidden = true; });
  async function run() {
    const status = $("checks-status");
    site.disabled = runButton.disabled = true;
    status.hidden = false;
    status.textContent = "Prüfung läuft…";
    try {
      const report = await post("/run?site=" + encodeURIComponent(site.value), {});
      findings = report.findings || [];
      const fixable = findings.filter((f) => f.fix).length;
      $("checks-summary").textContent = report.scanned + " Seiten geprüft, " + findings.length + " Befunde, davon " +
        fixable + " direkt ergänzbar.";
      $("checks-result").hidden = false;
      render();
      status.textContent = "Fertig.";
    } catch (e) {
      status.textContent = "Fehler: " + e.message;
    } finally {
      site.disabled = runButton.disabled = false;
    }
  }

  // --- fix dialog ---------------------------------------------------------

  const dialog = $("fix-dialog");
  let current = null; // { finding, versions: [{...,input}] }

  async function openFix(f) {
    current = { finding: f, versions: [] };
    $("fix-title").textContent = fixLabels[f.fix] + (f.field ? " „" + f.field + "“" : "") + " ergänzen";
    $("fix-hint").textContent = "Für alle Sprachversionen von " + f.path + ". " +
      (f.fix === "seo_title" || f.fix === "seo_description"
        ? "SEO-Felder gelten sofort, auch auf veröffentlichten Seiten."
        : "Wird als Entwurf gespeichert; veröffentlichen im Seiteneditor.");
    $("fix-message").textContent = "Lade Sprachversionen…";
    $("fix-versions").replaceChildren();
    $("fix-suggest").disabled = true;
    $("fix-save").disabled = true;
    dialog.showModal();
    try {
      const data = await post("/versions", { document_id: f.document_id, fix: f.fix, field: f.field || "" });
      $("fix-message").textContent = "";
      renderVersions(data);
    } catch (e) {
      $("fix-message").textContent = "Fehler: " + e.message;
    }
  }

  function renderVersions(data) {
    const box = $("fix-versions");
    box.replaceChildren();
    const long = current.finding.fix === "text" || current.finding.fix === "seo_description";
    current.versions = (data.versions || []).map((v) => {
      const field = el("div", "studio-field");
      const id = "fix-value-" + v.document_id;
      const label = el("label", "", v.language.toUpperCase() + " · " + v.path + (v.published ? "" : " (Entwurf)"));
      label.htmlFor = id;
      const input = el(long ? "textarea" : "input");
      input.id = id;
      if (!long) input.type = "text";
      else input.rows = current.finding.fix === "text" ? 5 : 3;
      input.maxLength = data.max_length || 5000;
      input.value = v.value || "";
      input.disabled = !v.exists;
      const counter = el("small", "hint");
      const count = () => { counter.textContent = input.value.length + " / " + input.maxLength + " Zeichen"; };
      input.addEventListener("input", count);
      count();
      field.appendChild(label);
      field.appendChild(input);
      field.appendChild(v.exists ? counter : el("small", "hint", "Diese Sprachversion hat dieses Feld nicht."));
      box.appendChild(field);
      return { ...v, input: input };
    });
    if (current.versions.length === 1) {
      box.appendChild(el("p", "hint", "Keine weiteren Sprachversionen verknüpft. Weitere Sprachen erscheinen hier, sobald die Seiten als Übersetzungen verknüpft sind."));
    }
    $("fix-suggest").disabled = !data.can_suggest;
    $("fix-suggest").title = data.can_suggest ? "" : "Dafür fehlt das Recht „Inhalte mit KI schreiben“.";
    $("fix-save").disabled = false;
  }

  $("fix-suggest").addEventListener("click", async () => {
    if (!current) return;
    const f = current.finding;
    $("fix-suggest").disabled = true;
    $("fix-message").textContent = "KI schreibt Vorschläge…";
    try {
      const data = await post("/suggest", { document_id: f.document_id, fix: f.fix, field: f.field || "" });
      let count = 0;
      for (const v of current.versions) {
        const value = data.suggestions && data.suggestions[String(v.document_id)];
        if (value && !v.input.disabled) {
          v.input.value = value;
          v.input.dispatchEvent(new Event("input"));
          count++;
        }
      }
      $("fix-message").textContent = count + " Vorschläge eingesetzt – prüfen und speichern." +
        (data.failures && data.failures.length ? " Nicht möglich: " + data.failures.join(" | ") : "");
    } catch (e) {
      $("fix-message").textContent = "Fehler: " + e.message;
    } finally {
      $("fix-suggest").disabled = false;
    }
  });

  $("fix-save").addEventListener("click", async () => {
    if (!current) return;
    const f = current.finding;
    const values = current.versions
      .filter((v) => !v.input.disabled && v.input.value.trim() !== "" && v.input.value.trim() !== (v.value || "").trim())
      .map((v) => ({ document_id: v.document_id, value: v.input.value.trim() }));
    if (!values.length) {
      $("fix-message").textContent = "Keine Änderungen.";
      return;
    }
    $("fix-save").disabled = true;
    try {
      const res = await post("/apply", { document_id: f.document_id, fix: f.fix, field: f.field || "", values: values });
      notify(res.message);
      // Drop the findings this fix resolved.
      const done = new Set(values.map((v) => v.document_id));
      findings = findings.filter((x) => !(x.fix === f.fix && (x.field || "") === (f.field || "") && done.has(x.document_id)));
      render();
      dialog.close();
    } catch (e) {
      $("fix-message").textContent = "Fehler: " + e.message;
    } finally {
      $("fix-save").disabled = false;
    }
  });

  runButton.addEventListener("click", run);
  $("checks-filter").addEventListener("change", render);
})();
