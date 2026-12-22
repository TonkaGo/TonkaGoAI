// TonkaGoAI provider page: presets for many vendors, unsaved test,
// model discovery and advanced settings. Keys are write-only: the list
// only says whether one is stored; an empty key field keeps it.
(function () {
  "use strict";

  const tbody = document.getElementById("prov-tbody");
  if (!tbody) return;

  const tx = window.aiText;

  const BASE = "/admin/plugins/ai/providers";
  const $ = (id) => document.getElementById(id);
  const el = (tag, className, text) => {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  };
  const taskNames = { translate: tx("Translation"), generate: tx("Generating"), rewrite: tx("Rewrite"), check: tx("Check"), automate: tx("Automation"), default: tx("Standard"), image: tx("Image") };
  const kindNames = { openai: tx("OpenAI-compatible"), anthropic: "Anthropic", ollama: tx("Ollama/local") };

  let csrf = null;
  async function request(path, method, body) {
    if (csrf === null) {
      try {
        const me = await (await fetch("/admin/api/v1/auth/me", { credentials: "same-origin" })).json();
        csrf = me.csrf_token || "";
      } catch (e) {
        csrf = "";
      }
    }
    const opts = { method: method || "GET", credentials: "same-origin", headers: {} };
    if (body !== undefined) {
      opts.body = JSON.stringify(body);
      opts.headers["Content-Type"] = "application/json";
    }
    if (opts.method !== "GET") opts.headers["X-CSRF-Token"] = csrf;
    const res = await fetch(BASE + path, opts);
    const text = await res.text();
    if (!res.ok) throw new Error(text.trim() || res.statusText);
    return text ? JSON.parse(text) : null;
  }

  function notify(message) {
    if (window.tonkagoAI && window.tonkagoAI.showNotice) window.tonkagoAI.showNotice(message);
  }

  let providers = [];
  let presets = [];
  let editing = -1;

  async function load() {
    try {
      const [list, meta] = await Promise.all([request("/api"), request("/presets")]);
      providers = list || [];
      presets = meta.presets || [];
      fillPresets();
      renderTable();
      showFile(meta.file);
    } catch (e) {
      tbody.textContent = "";
      const tr = el("tr");
      const td = el("td", "hint", tx("Loading failed: {reason}", { reason: e.message }));
      td.colSpan = 7;
      tr.appendChild(td);
      tbody.appendChild(tr);
    }
  }

  // Hint on the providers file of the project (docs/providers.md).
  function showFile(file) {
    const box = $("prov-file");
    if (!file || !box) return;
    box.hidden = false;
    box.classList.toggle("is-problem", !!file.error);
    box.textContent = file.error
      ? tx("Project file ignored: {reason}", { reason: file.error })
      : file.found
        ? tx("Providers from {path} are changed in the file, not here.", { path: file.path })
        : tx("For developers: providers can also be shipped with the project in {path}.", { path: file.path });
  }

  function fillPresets() {
    const select = $("prov-preset");
    while (select.options.length > 1) select.remove(1);
    presets.forEach((p) => {
      const o = el("option", "", p.label + (p.local ? " – " + tx("local") : ""));
      o.value = p.key;
      select.appendChild(o);
    });
  }

  function renderTable() {
    tbody.textContent = "";
    if (!providers.length) {
      const tr = el("tr");
      const td = el("td", "hint", tx("No provider yet. Choose a template with “Add provider”."));
      td.colSpan = 7;
      tr.appendChild(td);
      tbody.appendChild(tr);
      return;
    }
    providers.slice().map((p, i) => ({ p, i })).sort((a, b) => b.p.priority - a.p.priority).forEach(({ p, i }) => {
      const tr = el("tr");
      const name = el("td", "", p.name);
      if (p.source === "file") name.appendChild(el("small", "hint provider-note", tx("from the project file")));
      if (p.problem) name.appendChild(el("small", "provider-note is-problem", tx("Not active: {reason}", { reason: p.problem })));
      tr.appendChild(name);
      tr.appendChild(el("td", "", kindNames[p.kind] || p.kind));
      tr.appendChild(el("td", "", p.model || "—"));
      tr.appendChild(el("td", "", p.tasks && p.tasks.length ? p.tasks.map((t) => taskNames[t] || t).join(", ") : tx("all (fallback)")));
      tr.appendChild(el("td", "", String(p.priority || 0)));
      const status = el("td", "");
      status.appendChild(el("span", "provider-pill " + (p.disabled || p.problem ? "is-off" : "is-on"), p.disabled || p.problem ? tx("off") : tx("active")));
      status.appendChild(el("span", "provider-pill " + (p.has_api_key ? "is-key" : "is-nokey"), p.has_api_key ? tx("Key set") : tx("No key")));
      tr.appendChild(status);
      const actions = el("td", "provider-actions");
      const buttons = p.source === "file"
        ? [[tx("Test"), () => testSaved(i, actions)]]
        : [[tx("Edit"), () => openDialog(i)], [tx("Test"), () => testSaved(i, actions)], [tx("Delete"), () => removeProvider(i), "danger"]];
      buttons.forEach(([label, fn, style]) => {
        const b = el("button", "is-small" + (style ? " " + style : ""), label);
        b.type = "button";
        b.addEventListener("click", fn);
        actions.appendChild(b);
      });
      tr.appendChild(actions);
      tbody.appendChild(tr);
    });
  }

  function extraInputs() {
    return Array.from(document.querySelectorAll("[data-extra]"));
  }

  function openDialog(index) {
    editing = index;
    const p = index >= 0 ? providers[index] : { kind: "openai", priority: 0, tasks: [], extra: {} };
    $("prov-title").textContent = index >= 0 ? tx("Edit provider") : tx("Add provider");
    $("prov-preset").value = "";
    $("prov-preset-note").hidden = true;
    $("prov-name").value = p.name || "";
    $("prov-kind").value = p.kind || "openai";
    $("prov-baseurl").value = p.base_url || "";
    $("prov-apikey").value = "";
    $("prov-key-state").hidden = !p.has_api_key;
    $("prov-clear-wrap").hidden = !p.has_api_key;
    $("prov-clear-key").checked = false;
    $("prov-model").value = p.model || "";
    $("prov-models").textContent = "";
    $("prov-models-state").hidden = true;
    $("prov-priority").value = p.priority || 0;
    $("prov-disabled").checked = !!p.disabled;
    $("prov-tasks").querySelectorAll("input").forEach((cb) => { cb.checked = (p.tasks || []).includes(cb.value); });
    const extra = p.extra || {};
    extraInputs().forEach((input) => { input.value = extra[input.dataset.extra] || ""; });
    document.querySelector(".provider-advanced").open = Object.keys(extra).length > 0;
    $("prov-test-result").hidden = true;
    $("prov-dialog").showModal();
    if (index < 0) $("prov-preset").focus();
  }

  function applyPreset(key) {
    const preset = presets.find((p) => p.key === key);
    if (!preset) return;
    if (!$("prov-name").value.trim() || editing < 0) $("prov-name").value = preset.label.replace(/ \(.*\)$/, "");
    $("prov-kind").value = preset.kind;
    $("prov-baseurl").value = preset.base_url || "";
    $("prov-model").value = preset.model || "";
    $("prov-apikey").placeholder = preset.key_hint ? tx("Key ({hint})", { hint: preset.key_hint }) : (preset.local ? tx("usually not needed") : tx("Enter the key"));
    extraInputs().forEach((input) => { input.value = (preset.extra || {})[input.dataset.extra] || ""; });
    document.querySelector(".provider-advanced").open = !!(preset.extra && Object.keys(preset.extra).length);
    if (preset.tasks) {
      $("prov-tasks").querySelectorAll("input").forEach((cb) => { cb.checked = preset.tasks.includes(cb.value); });
    }
    const note = $("prov-preset-note");
    note.textContent = preset.note || "";
    note.hidden = !preset.note;
  }

  function formConfig() {
    const extra = {};
    extraInputs().forEach((input) => {
      if (input.value.trim()) extra[input.dataset.extra] = input.value.trim();
    });
    const tasks = Array.from($("prov-tasks").querySelectorAll("input:checked")).map((cb) => cb.value);
    const cfg = {
      name: $("prov-name").value.trim(),
      kind: $("prov-kind").value,
      base_url: $("prov-baseurl").value.trim(),
      model: $("prov-model").value.trim(),
      tasks: tasks,
      priority: parseInt($("prov-priority").value, 10) || 0,
      disabled: $("prov-disabled").checked,
      extra: extra,
    };
    const key = $("prov-apikey").value.trim();
    if (key) cfg.api_key = key;
    if (editing >= 0) cfg.previous_name = providers[editing].name;
    if ($("prov-clear-key").checked) cfg.clear_api_key = true;
    return cfg;
  }

  function payloadFor(list) {
    // Saved entries are sent with previous_name so the server keeps
    // their stored keys (the browser never knows them).
    // Providers of the project file are read-only and not sent.
    return list.filter((p) => p.source !== "file").map((p) => {
      if (p.previous_name !== undefined || p.api_key !== undefined || p.clear_api_key) return p;
      const copy = Object.assign({}, p);
      delete copy.has_api_key;
      delete copy.problem;
      copy.previous_name = p.name;
      return copy;
    });
  }

  async function saveAll(list) {
    const saved = await request("/api", "PUT", { providers: payloadFor(list) });
    providers = saved || [];
    renderTable();
  }

  $("prov-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const cfg = formConfig();
    if (!cfg.name) return;
    const list = providers.map((p) => Object.assign({}, p));
    if (editing >= 0) list[editing] = cfg;
    else list.push(cfg);
    try {
      await saveAll(list);
      $("prov-dialog").close();
      notify(tx("Provider saved."));
    } catch (err) {
      showResult(false, err.message);
    }
  });

  function showResult(ok, message) {
    const box = $("prov-test-result");
    box.className = "plugin-notice " + (ok ? "is-success" : "is-error");
    box.textContent = message;
    box.hidden = false;
  }

  $("prov-test").addEventListener("click", async () => {
    const btn = $("prov-test");
    btn.disabled = true;
    showResult(true, tx("Testing connection…"));
    try {
      const res = await request("/test", "POST", { provider: formConfig() });
      showResult(res.ok, res.message);
    } catch (err) {
      showResult(false, err.message);
    } finally {
      btn.disabled = false;
    }
  });

  $("prov-load-models").addEventListener("click", async () => {
    const state = $("prov-models-state");
    state.hidden = false;
    state.textContent = tx("Loading models…");
    try {
      const res = await request("/models", "POST", { provider: formConfig() });
      if (!res.ok) {
        state.textContent = tx("Not available: {reason}", { reason: res.message });
        return;
      }
      const list = $("prov-models");
      list.textContent = "";
      (res.models || []).forEach((m) => {
        const o = el("option");
        o.value = m;
        list.appendChild(o);
      });
      state.textContent = tx("{count} models found – choose one in the field or type.", { count: (res.models || []).length });
      $("prov-model").focus();
    } catch (err) {
      state.textContent = err.message;
    }
  });

  async function testSaved(index, cell) {
    const p = providers[index];
    const result = el("span", "provider-test-inline", tx("testing…"));
    cell.appendChild(result);
    try {
      const res = await request("/test", "POST", { name: p.name });
      result.textContent = res.ok ? "✓ OK" : "✗ " + res.message;
      result.className = "provider-test-inline " + (res.ok ? "is-ok" : "is-error");
    } catch (err) {
      result.textContent = "✗ " + err.message;
      result.className = "provider-test-inline is-error";
    }
    setTimeout(() => result.remove(), 10000);
  }

  async function removeProvider(index) {
    const name = providers[index].name;
    const ok = await window.tonkagoAI.confirm(tx("Remove provider “{name}”? The stored key is deleted.", { name: name }),
      { title: tx("Remove provider"), confirm_label: tx("Remove"), danger: true });
    if (!ok) return;
    const list = providers.filter((_, i) => i !== index);
    try {
      await saveAll(list);
      notify(tx("Provider removed."));
    } catch (err) {
      notify(err.message);
    }
  }

  $("prov-preset").addEventListener("change", (e) => applyPreset(e.target.value));
  $("prov-add").addEventListener("click", () => openDialog(-1));
  $("prov-dialog").addEventListener("close", () => { $("prov-apikey").value = ""; });
  $("prov-cancel").addEventListener("click", () => $("prov-dialog").close());

  load();
})();
