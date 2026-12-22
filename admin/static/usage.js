// TonkaGoAI usage & limits page: own usage per calendar period with the
// limits that apply, and for admins the monthly usage of all users, the
// limits editor and the code lock. All text is set via textContent.
(function () {
  "use strict";

  const mine = document.getElementById("usage-mine");
  if (!mine) return;

  const tx = window.aiText;

  const BASE = "/admin/plugins/ai/usage";
  const $ = (id) => document.getElementById(id);
  const el = (tag, className, text) => {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  };
  const fmt = (n) => Number(n || 0).toLocaleString(window.aiLocale);
  const when = (iso) => {
    const d = new Date(iso);
    return isNaN(d) ? "" : d.toLocaleString(window.aiLocale, { dateStyle: "short", timeStyle: "short" });
  };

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
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.message || data.error || res.statusText);
    return data;
  }

  function notify(message) {
    if (window.tonkagoAI && window.tonkagoAI.showNotice) window.tonkagoAI.showNotice(message);
  }

  let state = null;

  function meter(used, max) {
    const box = el("div", "usage-meter");
    const fill = el("span");
    const ratio = max > 0 ? Math.min(1, used / max) : 0;
    fill.style.width = Math.round(ratio * 100) + "%";
    if (max > 0 && used >= max) box.classList.add("is-full");
    box.appendChild(fill);
    return box;
  }

  function renderMine() {
    mine.replaceChildren();
    const titles = { hour: tx("This hour"), day: tx("Today"), week: tx("This week"), month: tx("This month") };
    for (const p of state.mine || []) {
      const card = el("div", "usage-period");
      card.appendChild(el("small", "", titles[p.period] || p.label));
      card.appendChild(el("strong", "", tx("{count} tokens", { count: fmt(p.tokens) })));
      card.appendChild(el("small", "", tx("{requests} requests · {images} images", { requests: fmt(p.requests), images: fmt(p.images) })));
      mine.appendChild(card);
    }

    const box = $("usage-my-limits");
    box.replaceChildren();
    if (state.admin) {
      box.appendChild(el("p", "hint", tx("As an admin you have no limits.")));
      return;
    }
    const limits = state.my_limits || [];
    if (!limits.length) {
      box.appendChild(el("p", "hint", tx("No limits apply to you.")));
      return;
    }
    const table = el("table", "provider-table");
    const head = el("tr");
    [tx("Limit"), tx("Requests"), tx("Tokens"), tx("Images"), tx("Resets")].forEach((t) => head.appendChild(el("th", "", t)));
    table.appendChild(el("thead")).appendChild(head);
    const body = el("tbody");
    for (const l of limits) {
      const row = el("tr");
      row.appendChild(el("td", "", l.label));
      [["requests", "max_requests"], ["tokens", "max_tokens"], ["images", "max_images"]].forEach(([used, max]) => {
        const cell = el("td");
        if (l[max] > 0) {
          cell.appendChild(el("span", "", fmt(l.used[used]) + " / " + fmt(l[max])));
          cell.appendChild(meter(l.used[used], l[max]));
        } else {
          cell.textContent = "–";
        }
        row.appendChild(cell);
      });
      row.appendChild(el("td", "", when(l.used.resets_at)));
      body.appendChild(row);
    }
    table.appendChild(body);
    box.appendChild(table);
  }

  function renderMonth() {
    const tbody = $("usage-month");
    tbody.replaceChildren();
    const rows = state.month || [];
    if (!rows.length) {
      const tr = el("tr");
      const td = el("td", "hint", tx("No usage this month yet."));
      td.colSpan = 5;
      tr.appendChild(td);
      tbody.appendChild(tr);
      return;
    }
    for (const u of rows) {
      const tr = el("tr");
      tr.appendChild(el("td", "", u.name));
      tr.appendChild(el("td", "", fmt(u.requests)));
      tr.appendChild(el("td", "", fmt(u.tokens)));
      tr.appendChild(el("td", "", fmt(u.images)));
      const parts = Object.entries(u.by_feature || {})
        .sort((a, b) => b[1] - a[1])
        .map(([feature, tokens]) => (state.feature_labels[feature] || feature) + ": " + fmt(tokens));
      tr.appendChild(el("td", "", parts.join(" · ")));
      tbody.appendChild(tr);
    }
  }

  function select(options, value) {
    const s = el("select");
    for (const [v, label] of options) {
      const o = el("option", "", label);
      o.value = String(v);
      if (String(v) === String(value)) o.selected = true;
      s.appendChild(o);
    }
    return s;
  }

  function limitRow(limit) {
    const tr = el("tr");
    const scope = select([["all", tx("All")], ["role", tx("Role")], ["user", tx("Person")]], limit.scope || "all");
    const subjectCell = el("td");
    const fillSubject = () => {
      subjectCell.replaceChildren();
      if (scope.value === "all") {
        subjectCell.appendChild(el("span", "hint", "–"));
        return;
      }
      const list = scope.value === "role" ? state.roles || [] : state.users || [];
      const s = select([["", tx("— choose —")]].concat(list.map((e) => [e.id, e.name])), limit.subject_id || "");
      s.dataset.role = "subject";
      subjectCell.appendChild(s);
    };
    scope.addEventListener("change", () => {
      limit.subject_id = 0;
      fillSubject();
    });
    const feature = select([["", tx("All functions")]].concat(state.features.map((f) => [f, state.feature_labels[f] || f])), limit.feature || "");
    const period = select(state.periods.map((p) => [p, tx("per {period}", { period: state.period_labels[p] })]), limit.period || "day");
    const number = (value) => {
      const input = el("input");
      input.type = "number";
      input.min = "0";
      input.step = "1";
      input.value = String(value || 0);
      return input;
    };
    const requests = number(limit.max_requests);
    const tokens = number(limit.max_tokens);
    const images = number(limit.max_images);
    const remove = el("button", "", tx("Remove"));
    remove.type = "button";
    remove.addEventListener("click", () => tr.remove());
    [scope, null, feature, period, requests, tokens, images, remove].forEach((node) => {
      if (node === null) {
        tr.appendChild(subjectCell);
        return;
      }
      const td = el("td");
      td.appendChild(node);
      tr.appendChild(td);
    });
    fillSubject();
    tr._read = () => {
      const subject = subjectCell.querySelector("select");
      return {
        scope: scope.value,
        subject_id: scope.value === "all" ? 0 : Number(subject && subject.value) || 0,
        feature: feature.value,
        period: period.value,
        max_requests: Math.max(0, Math.floor(Number(requests.value) || 0)),
        max_tokens: Math.max(0, Math.floor(Number(tokens.value) || 0)),
        max_images: Math.max(0, Math.floor(Number(images.value) || 0)),
      };
    };
    return tr;
  }

  function renderLimits() {
    const tbody = $("usage-limits");
    tbody.replaceChildren();
    for (const limit of state.limits || []) tbody.appendChild(limitRow(limit));
  }

  async function load() {
    try {
      state = await request("/api");
    } catch (e) {
      mine.replaceChildren(el("p", "hint", tx("Usage not available: {reason}", { reason: e.message })));
      return;
    }
    renderMine();
    const admin = Boolean(state.admin);
    $("usage-admin").hidden = !admin;
    $("usage-limits-card").hidden = !admin;
    $("usage-code-card").hidden = !admin;
    $("history-card").hidden = false;
    $("history-admin").hidden = !admin || !Number.isInteger(state.history_days);
    if (!admin) return;
    $("history-days").value = state.history_days ?? "";
    renderMonth();
    renderLimits();
    $("usage-code-lock").checked = state.code_admin_only !== false;
  }

  const historyItems = $("history-items");
  const labels = historyItems.dataset;
  let next = 0;
  async function showHistory(before) {
    const controls = [$("history-more"), $("history-newest"), $("history-older")];
    controls.forEach(button => { button.disabled = true; });
    try {
      const result = await request("/history?before=" + before);
      historyItems.replaceChildren();
      next = result.next;
      $("history-more").hidden = true;
      $("history-newest").hidden = !before;
      $("history-older").hidden = !next;
      if (!result.items.length) historyItems.append(el("p", "hint", labels.empty));
      for (const item of result.items) {
        const row = el("details", "history-exchange");
        const heading = el("summary");
        const button = el("button");
        button.type = "button";
        function render() {
          heading.textContent = "#" + item.document + " · " + labels[item.panel] + " · " + when(item.at) + " · " + item.prompt.slice(0, 65);
          button.textContent = item.shared ? labels.private : labels.share;
          heading.prepend(el("span", "material-symbol", item.shared ? "group" : "lock"));
        }
        render();
        button.addEventListener("click", async () => {
          button.disabled = true;
          try {
            const saved = await request("/history", "PUT", { id: item.id, shared: !item.shared });
            item.shared = saved.shared;
            render();
          } catch (e) { notify(e.message); }
          finally { button.disabled = false; }
        });
        row.append(heading, el("p", "", item.prompt), el("p", "", item.answer), button);
        historyItems.append(row);
      }
    } catch (e) { notify(e.message); }
    finally { controls.forEach(button => { button.disabled = false; }); }
  }
  $("history-more").onclick = $("history-newest").onclick = () => showHistory(0);
  $("history-older").onclick = () => showHistory(next);
  $("history-settings").addEventListener("submit", async event => {
    event.preventDefault();
    const days = $("history-days").valueAsNumber;
    try {
      const saved = await request("/settings", "PUT", { history_days: days });
      state.history_days = days;
      notify(saved.message);
      if ($("history-more").hidden) await showHistory(0);
    } catch (e) { notify(e.message); }
  });

  $("usage-limit-add").addEventListener("click", () => {
    $("usage-limits").appendChild(limitRow({ scope: "all", period: "day" }));
  });
  $("usage-limits-save").addEventListener("click", async () => {
    const limits = Array.from($("usage-limits").children).map((tr) => tr._read());
    try {
      const res = await request("/limits", "PUT", { limits });
      notify(res.message || tx("Saved."));
      await load();
    } catch (e) {
      notify(e.message);
    }
  });
  $("usage-code-lock").addEventListener("change", async (event) => {
    try {
      const res = await request("/settings", "PUT", { code_admin_only: event.target.checked });
      notify(res.message || tx("Saved."));
    } catch (e) {
      event.target.checked = !event.target.checked;
      notify(e.message);
    }
  });

  load();
})();
