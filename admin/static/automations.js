// TonkaGoAI automation editor: node canvas in the n8n style.
// Flows are graphs ({nodes, connections}); the node catalog (types,
// params, ports, outputs) comes from the server, so this file has no
// knowledge of individual node types beyond rendering. All user data is
// rendered with textContent / value, never as HTML.
(function () {
  "use strict";

  const app = document.getElementById("flow-app");
  if (!app) return;
  const tr = window.aiText;

  const API = "/admin/plugins/ai/automations";
  const GRID = 20;
  const DRAG_TYPE = "application/x-tonkago-node";
  const DRAG_PREFIX = "tonkago-node:";
  const NODE_WIDTH = 240;
  const $ = (id) => document.getElementById(id);
  const el = (tag, className, text) => {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  };
  const icon = (name) => {
    const span = el("span", "material-symbol", name);
    span.setAttribute("aria-hidden", "true");
    return span;
  };
  const clone = (value) => JSON.parse(JSON.stringify(value));

  // ---------------------------------------------------------------- API

  let csrf = null;
  async function csrfToken() {
    if (csrf !== null) return csrf;
    try {
      const res = await fetch("/admin/api/v1/auth/me", { credentials: "same-origin" });
      const data = await res.json();
      csrf = data.csrf_token || "";
    } catch (e) {
      csrf = "";
    }
    return csrf;
  }

  async function request(path, options) {
    const opts = Object.assign({ method: "GET", headers: {}, credentials: "same-origin" }, options || {});
    if (opts.body !== undefined && typeof opts.body !== "string") {
      opts.body = JSON.stringify(opts.body);
      opts.headers["Content-Type"] = "application/json";
    }
    if (opts.method !== "GET") opts.headers["X-CSRF-Token"] = await csrfToken();
    const res = await fetch(API + path, opts);
    const text = await res.text();
    if (!res.ok) {
      let message = text;
      try {
        const parsed = JSON.parse(text);
        message = (parsed.error && (parsed.error.message || parsed.error)) || parsed.message || text;
      } catch (e) { /* plain text */ }
      const error = new Error(String(message).trim() || res.statusText);
      error.status = res.status;
      throw error;
    }
    return text ? JSON.parse(text) : null;
  }

  // -------------------------------------------------------------- state

  const S = {
    catalog: null,
    types: {},
    flows: [],
    flow: null, // {id, name, description, enabled, graph, ...}
    dirty: false,
    selected: null, // {kind: "node", id} | {kind: "edge", index}
    view: { x: 40, y: 40, z: 1 },
    runs: [],
    run: null, // displayed run {steps}
    undo: [],
    redo: [],
    sideHidden: false,
    inspectorHidden: false,
  };

  const stage = $("flow-stage");
  const viewport = $("flow-viewport");
  const nodesLayer = $("flow-nodes");
  const edgesLayer = $("flow-edges");
  const inspector = $("flow-inspector");
  const SVG = "http://www.w3.org/2000/svg";

  const portLabels = { main: "", error: tr("Error"), true: tr("true"), false: tr("false"), each: tr("per item"), done: tr("done"), default: tr("else") };
  const categoryColors = { trigger: "trigger", logic: "logic", data: "data", ai: "ai", output: "output" };

  function toast(message, kind) {
    const box = $("flow-toast");
    box.textContent = message;
    box.className = "flow-toast is-" + (kind || "info");
    box.hidden = false;
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => { box.hidden = true; }, kind === "error" ? 8000 : 3500);
  }

  function setDirty(dirty) {
    S.dirty = dirty;
    $("flow-dirty").hidden = !dirty;
  }

  // A paused flow that cannot run yet is a draft (issue: what is missing).
  function isDraft(flow) {
    return !!flow && !flow.enabled && !!flow.issue;
  }

  function renderDraftBadge() {
    const badge = $("flow-draft");
    badge.hidden = !isDraft(S.flow);
    badge.title = badge.hidden ? "" : tr("Still open: {reason}", { reason: S.flow.issue });
  }

  function graph() {
    return S.flow ? S.flow.graph : null;
  }

  function nodeType(type) {
    return S.types[type] || { type: type, label: type, icon: "help", category: "logic", outputs: ["main"], params: [], produces: [] };
  }

  function findNode(id) {
    const g = graph();
    return g ? g.nodes.find((n) => n.id === id) : null;
  }

  function pushUndo() {
    if (!S.flow) return;
    S.undo.push(JSON.stringify(S.flow.graph));
    if (S.undo.length > 80) S.undo.shift();
    S.redo = [];
    setDirty(true);
  }

  function undo() {
    if (!S.undo.length) return;
    S.redo.push(JSON.stringify(S.flow.graph));
    S.flow.graph = JSON.parse(S.undo.pop());
    S.selected = null;
    setDirty(true);
    render();
  }

  function redo() {
    if (!S.redo.length) return;
    S.undo.push(JSON.stringify(S.flow.graph));
    S.flow.graph = JSON.parse(S.redo.pop());
    S.selected = null;
    setDirty(true);
    render();
  }

  function newID(type) {
    const base = (type.split(".")[1] || "node").replace(/[^a-z0-9]/g, "_");
    let i = 1;
    while (findNode(base + "_" + i)) i++;
    return base + "_" + i;
  }

  function randomToken() {
    const bytes = new Uint8Array(30);
    crypto.getRandomValues(bytes);
    return btoa(String.fromCharCode.apply(null, bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function defaultParams(type) {
    const params = {};
    nodeType(type).params.forEach((p) => {
      if (p.default) params[p.key] = p.default;
    });
    if (type === "trigger.webhook") params.webhook_token = randomToken();
    return params;
  }

  // ------------------------------------------------------------ catalog

  async function loadCatalog() {
    S.catalog = await request("/catalog");
    S.catalog.nodes.forEach((t) => { S.types[t.type] = t; });
    renderPalette();
  }

  function renderPalette() {
    const box = $("palette");
    const query = $("palette-search").value.trim().toLowerCase();
    box.textContent = "";
    S.catalog.categories.forEach((cat) => {
      const items = S.catalog.nodes.filter((t) => t.category === cat.key &&
        (!query || (t.label + " " + t.description + " " + t.type).toLowerCase().includes(query)));
      if (!items.length) return;
      const group = el("div", "flow-palette-group");
      group.appendChild(el("h4", "", cat.name));
      items.forEach((t) => {
        // A div (not a button): Firefox never starts a drag on buttons.
        const item = el("div", "flow-palette-item cat-" + categoryColors[t.category]);
        item.setAttribute("role", "button");
        item.tabIndex = 0;
        item.draggable = true;
        item.title = t.description;
        item.appendChild(icon(t.icon));
        const text = el("span", "flow-palette-text");
        text.appendChild(el("strong", "", t.label));
        text.appendChild(el("small", "", t.description));
        item.appendChild(text);
        item.addEventListener("dragstart", (e) => {
          e.dataTransfer.setData(DRAG_TYPE, t.type);
          e.dataTransfer.setData("text/plain", DRAG_PREFIX + t.type);
          e.dataTransfer.effectAllowed = "copy";
          item.classList.add("is-dragging");
        });
        item.addEventListener("dragend", () => item.classList.remove("is-dragging"));
        item.addEventListener("click", () => addNodeFromPalette(t.type));
        item.addEventListener("keydown", (e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            addNodeFromPalette(t.type);
          }
        });
        group.appendChild(item);
      });
      box.appendChild(group);
    });
  }

  // -------------------------------------------------------------- flows

  async function loadFlows(selectID) {
    S.flows = await request("/list");
    renderFlowList();
    if (selectID) {
      const flow = S.flows.find((f) => f.id === selectID);
      if (flow) openFlow(flow);
    }
  }

  function triggerOf(flow) {
    const g = flow.graph || { nodes: [] };
    return g.nodes.find((n) => n.type.indexOf("trigger.") === 0);
  }

  function renderFlowList() {
    const list = $("flow-list");
    const query = $("flow-search").value.trim().toLowerCase();
    list.textContent = "";
    const flows = S.flows.filter((f) => !query || f.name.toLowerCase().includes(query) || (f.description || "").toLowerCase().includes(query));
    if (!flows.length) {
      list.appendChild(el("li", "flow-list-empty hint", S.flows.length ? tr("No flow found.") : tr("No flows yet. Create the first one with “New Flow”.")));
    }
    flows.forEach((flow) => {
      const li = el("li", "flow-list-item" + (S.flow && S.flow.id === flow.id ? " is-active" : ""));
      const main = el("button", "flow-list-main");
      main.type = "button";
      const trig = triggerOf(flow);
      const t = trig ? nodeType(trig.type) : null;
      main.appendChild(icon(t ? t.icon : "bolt"));
      const text = el("span", "flow-list-text");
      text.appendChild(el("strong", "", flow.name));
      const meta = el("small", "");
      meta.textContent = (isDraft(flow) ? tr("Draft") + " · " : "") + (t ? t.label : tr("No trigger")) + (flow.last_status ? " · " + statusLabel(flow.last_status) : "") +
        (flow.last_run_at ? " · " + formatTime(flow.last_run_at) : "");
      text.appendChild(meta);
      main.appendChild(text);
      main.addEventListener("click", () => switchFlow(flow));
      li.appendChild(main);
      const dot = el("span", "flow-status-dot is-" + (flow.last_status || "none"));
      dot.title = flow.last_message || "";
      li.appendChild(dot);
      const sw = el("label", "flow-switch is-small");
      sw.title = flow.enabled ? tr("Active, click to pause") : tr("Paused, click to activate");
      const box = el("input");
      box.type = "checkbox";
      box.checked = flow.enabled;
      if (isDraft(flow)) {
        box.disabled = true;
        sw.title = tr("Draft, still open: {reason}", { reason: flow.issue });
      }
      box.addEventListener("change", async () => {
        try {
          await request("/" + flow.id + "/enable", { method: "POST", body: { enabled: box.checked } });
          flow.enabled = box.checked;
          if (S.flow && S.flow.id === flow.id) {
            S.flow.enabled = box.checked;
            $("flow-enabled").checked = box.checked;
          }
          toast(box.checked ? tr("Flow activated") : tr("Flow paused"));
        } catch (e) {
          box.checked = !box.checked;
          toast(e.message, "error");
        }
      });
      sw.appendChild(box);
      sw.appendChild(el("span", "flow-switch-track"));
      li.appendChild(sw);
      list.appendChild(li);
    });
  }

  const ask = window.tonkagoAI.confirm;

  async function confirmDiscard() {
    return !S.dirty || ask(tr("Discard unsaved changes?"), { title: tr("Switch flow"), confirm_label: tr("Discard"), danger: true });
  }

  async function switchFlow(flow) {
    if (await confirmDiscard()) openFlow(flow);
  }

  function openFlow(flow) {
    S.flow = clone(flow);
    if (!S.flow.graph) S.flow.graph = { nodes: [], connections: [] };
    S.flow.graph.connections = S.flow.graph.connections || [];
    S.flow.graph.nodes.forEach((n) => { n.params = n.params || {}; });
    S.undo = [];
    S.redo = [];
    S.selected = null;
    S.run = null;
    setDirty(false);
    $("flow-name").value = S.flow.name || "";
    $("flow-enabled").checked = !!S.flow.enabled;
    renderFlowList();
    render();
    requestAnimationFrame(fitView);
    loadRuns();
    history.replaceState(null, "", S.flow.id ? "#flow-" + S.flow.id : location.pathname);
  }

  // Every new flow gets its own webhook address: a copied one would keep
  // answering after the original was renewed.
  function startFlow(name, graphData, description) {
    const graph = clone(graphData);
    (graph.nodes || []).forEach((n) => {
      if (n.type === "trigger.webhook") n.params = Object.assign({}, n.params, { webhook_token: randomToken() });
    });
    openFlow({ id: 0, name: name || tr("New Flow"), description: description || "", enabled: false, graph });
    setDirty(true);
  }

  // newFlow reports whether the flow was opened (false: the user keeps
  // the unsaved one).
  async function newFlow(name, graphData, description) {
    if (!(await confirmDiscard())) return false;
    startFlow(name, graphData, description);
    return true;
  }

  async function saveFlow() {
    if (!S.flow) return;
    S.flow.name = $("flow-name").value.trim();
    S.flow.enabled = $("flow-enabled").checked;
    if (!S.flow.name) {
      toast(tr("Please enter a name."), "error");
      $("flow-name").focus();
      return;
    }
    const send = () => request("/save", {
      method: "POST",
      body: { id: S.flow.id, name: S.flow.name, description: S.flow.description || "", enabled: S.flow.enabled, graph: S.flow.graph },
    });
    try {
      let saved;
      try {
        saved = await send();
      } catch (e) {
        // 422: active, but not complete. Nothing is lost: it can be kept
        // as a paused draft.
        if (e.status !== 422) throw e;
        const ok = await ask(tr("The flow cannot be active yet. Still open: {reason}\n\nSave it as a paused draft?", { reason: e.message }),
          { title: tr("Flow incomplete"), confirm_label: tr("Save as draft") });
        if (!ok) return;
        S.flow.enabled = false;
        $("flow-enabled").checked = false;
        saved = await send();
      }
      S.flow.id = saved.id;
      S.flow.issue = saved.issue || "";
      S.flow.owner_id = saved.owner_id;
      S.flow.next_run_at = saved.next_run_at;
      setDirty(false);
      toast(isDraft(S.flow) ? tr("Saved as draft, still open: {reason}", { reason: S.flow.issue }) : tr("Saved"));
      await loadFlows();
      renderFlowList();
      history.replaceState(null, "", "#flow-" + saved.id);
      renderDraftBadge();
      renderInspector();
    } catch (e) {
      toast(e.message, "error");
    }
  }

  async function deleteFlow() {
    if (!S.flow) return;
    if (!S.flow.id) {
      S.flow = null;
      setDirty(false);
      render();
      return;
    }
    const id = S.flow.id;
    const ok = await ask(tr("Delete the flow “{name}” permanently? Its run history is deleted too.", { name: S.flow.name }),
      { title: tr("Delete flow"), confirm_label: tr("Delete"), danger: true });
    if (!ok) return;
    try {
      await request("/" + id + "/delete", { method: "POST", body: {} });
      S.flow = null;
      setDirty(false);
      toast(tr("Flow deleted"));
      await loadFlows();
      render();
    } catch (e) {
      toast(e.message, "error");
    }
  }

  async function duplicateFlow() {
    if (!S.flow) return;
    if (!S.flow.id || S.dirty) {
      newFlow(S.flow.name + " (" + tr("Copy") + ")", S.flow.graph, S.flow.description);
      return;
    }
    try {
      const copy = await request("/" + S.flow.id + "/duplicate", { method: "POST", body: {} });
      await loadFlows(copy.id);
      toast(tr("Copy created (paused)"));
    } catch (e) {
      toast(e.message, "error");
    }
  }

  function exportFlow() {
    if (!S.flow) return;
    const data = { tonkago_flow: 2, name: S.flow.name, description: S.flow.description || "", graph: S.flow.graph };
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
    const link = document.createElement("a");
    link.href = URL.createObjectURL(blob);
    link.download = (S.flow.name || "flow").replace(/[^a-z0-9äöüß_-]+/gi, "-").toLowerCase() + ".json";
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  }

  function importFlow(file) {
    const reader = new FileReader();
    reader.onload = async () => {
      try {
        const data = JSON.parse(reader.result);
        if (!data.graph || !Array.isArray(data.graph.nodes)) throw new Error(tr("Not a flow file."));
        if (await newFlow((data.name || tr("Import")) + " (" + tr("Import") + ")", data.graph, data.description)) toast(tr("Imported, check and save"));
      } catch (e) {
        toast(tr("Import failed: {reason}", { reason: e.message }), "error");
      }
    };
    reader.readAsText(file);
  }

  // ------------------------------------------------------------- render

  function render() {
    app.classList.toggle("has-no-flow", !S.flow);
    const hasFlow = !!S.flow;
    $("flow-empty").hidden = hasFlow;
    viewport.hidden = !hasFlow;
    renderDraftBadge();
    ["btn-save", "btn-test", "btn-more", "btn-toggle-inspector", "flow-name", "flow-enabled"].forEach((id) => { $(id).disabled = !hasFlow; });
    renderNodes();
    renderEdges();
    renderInspector();
    applyView();
  }

  function applyView() {
    viewport.style.transform = "translate(" + S.view.x + "px," + S.view.y + "px) scale(" + S.view.z + ")";
    $("zoom-level").textContent = Math.round(S.view.z * 100) + "%";
    stage.style.backgroundSize = (GRID * S.view.z) + "px " + (GRID * S.view.z) + "px";
    stage.style.backgroundPosition = S.view.x + "px " + S.view.y + "px";
  }

  function runStepsFor(id) {
    if (!S.run || !S.run.steps) return [];
    return S.run.steps.filter((s) => s.node === id);
  }

  function summarize(node, t) {
    const parts = [];
    for (const p of t.params) {
      const value = (node.params || {})[p.key];
      if (!value || p.type === "bool") continue;
      let shown = value;
      if (p.options && p.options.length) {
        const idx = p.options.indexOf(value);
        if (idx >= 0 && p.option_names) shown = p.option_names[idx];
      }
      if (p.key === "webhook_token") shown = tr("Token set");
      parts.push(p.label + ": " + shown);
      if (parts.length >= 2) break;
    }
    return parts.join(" · ");
  }

  function renderNodes() {
    nodesLayer.textContent = "";
    const g = graph();
    if (!g) return;
    g.nodes.forEach((node) => {
      const t = nodeType(node.type);
      const isTrigger = t.category === "trigger";
      const box = el("div", "flow-node cat-" + categoryColors[t.category] +
        (S.selected && S.selected.kind === "node" && S.selected.id === node.id ? " is-selected" : "") +
        (node.disabled ? " is-disabled" : "") + (isTrigger ? " is-trigger" : ""));
      box.dataset.id = node.id;
      box.style.left = node.x + "px";
      box.style.top = node.y + "px";
      box.style.width = NODE_WIDTH + "px";

      const head = el("div", "flow-node-head");
      head.appendChild(icon(t.icon));
      const titles = el("div", "flow-node-titles");
      titles.appendChild(el("strong", "", node.name || t.label));
      titles.appendChild(el("small", "", node.name ? t.label : node.id));
      head.appendChild(titles);
      const steps = runStepsFor(node.id);
      if (steps.length) {
        const last = steps[steps.length - 1];
        const badge = el("span", "flow-node-badge is-" + last.status);
        badge.appendChild(icon(last.status === "ok" ? "check" : last.status === "skipped" ? "redo" : "close"));
        if (steps.length > 1) badge.appendChild(el("span", "", "×" + steps.length));
        badge.title = (last.message || last.status) + (last.ms ? " (" + last.ms + " ms)" : "");
        head.appendChild(badge);
      }
      box.appendChild(head);

      const summary = summarize(node, t);
      if (summary || node.notes) {
        const body = el("div", "flow-node-body");
        if (summary) body.appendChild(el("div", "flow-node-summary", summary));
        if (node.notes) body.appendChild(el("div", "flow-node-notes", node.notes));
        box.appendChild(body);
      }

      if (!isTrigger) {
        const input = el("span", "flow-port flow-port-in");
        input.dataset.port = "in";
        input.title = tr("Input");
        box.appendChild(input);
      }
      const outs = el("div", "flow-node-outs");
      t.outputs.forEach((port) => {
        const row = el("div", "flow-out-row" + (port === "error" ? " is-error" : ""));
        let label = portLabels[port] !== undefined ? portLabels[port] : port;
        if (/^case\d$/.test(port)) label = (node.params && node.params[port]) || tr("Case {number}", { number: port.slice(4) });
        if (label) row.appendChild(el("span", "flow-out-label", label));
        const handle = el("span", "flow-port flow-port-out" + (port === "error" ? " is-error" : ""));
        handle.dataset.port = port;
        handle.title = label ? tr("Output “{name}”, drag to connect", { name: label }) : tr("Output, drag to connect");
        row.appendChild(handle);
        outs.appendChild(row);
      });
      box.appendChild(outs);
      nodesLayer.appendChild(box);
    });
  }

  function portPoint(nodeID, port) {
    const box = nodesLayer.querySelector('.flow-node[data-id="' + CSS.escape(nodeID) + '"]');
    if (!box) return null;
    const handle = port === "in" ? box.querySelector(".flow-port-in") : box.querySelector('.flow-port-out[data-port="' + CSS.escape(port) + '"]');
    if (!handle) return null;
    const node = findNode(nodeID);
    // Measured relative to the node box (screen pixels / zoom), so the
    // result holds whatever the node's inner layout is.
    const br = box.getBoundingClientRect();
    const hr = handle.getBoundingClientRect();
    return {
      x: node.x + (hr.left + hr.width / 2 - br.left) / S.view.z,
      y: node.y + (hr.top + hr.height / 2 - br.top) / S.view.z,
    };
  }

  function curve(a, b) {
    const dx = Math.max(60, Math.abs(b.x - a.x) / 2);
    return "M" + a.x + "," + a.y + " C" + (a.x + dx) + "," + a.y + " " + (b.x - dx) + "," + b.y + " " + b.x + "," + b.y;
  }

  function renderEdges() {
    edgesLayer.textContent = "";
    const g = graph();
    if (!g) return;
    g.connections.forEach((c, index) => {
      const a = portPoint(c.from, c.port || "main");
      const b = portPoint(c.to, "in");
      if (!a || !b) return;
      const selected = S.selected && S.selected.kind === "edge" && S.selected.index === index;
      const ran = S.run && runStepsFor(c.from).some((s) => (s.port || "").split(",").includes(c.port || "main")) && runStepsFor(c.to).length;
      const path = document.createElementNS(SVG, "path");
      path.setAttribute("d", curve(a, b));
      path.setAttribute("class", "flow-edge" + (selected ? " is-selected" : "") + ((c.port || "main") === "error" ? " is-error" : "") + (ran ? " is-ran" : ""));
      edgesLayer.appendChild(path);
      const hit = document.createElementNS(SVG, "path");
      hit.setAttribute("d", curve(a, b));
      hit.setAttribute("class", "flow-edge-hit");
      hit.dataset.index = String(index);
      edgesLayer.appendChild(hit);
      if (selected) {
        const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
        const del = el("button", "flow-edge-delete");
        del.type = "button";
        del.title = tr("Delete connection (Del)");
        del.appendChild(icon("close"));
        del.style.left = mid.x - 12 + "px";
        del.style.top = mid.y - 12 + "px";
        del.addEventListener("pointerdown", (e) => e.stopPropagation());
        del.addEventListener("click", () => removeEdge(index));
        nodesLayer.appendChild(del);
      }
    });
  }

  // ------------------------------------------------------- graph edits

  function stagePoint(clientX, clientY) {
    const rect = stage.getBoundingClientRect();
    return { x: (clientX - rect.left - S.view.x) / S.view.z, y: (clientY - rect.top - S.view.y) / S.view.z };
  }

  function snap(v) {
    return Math.round(v / GRID) * GRID;
  }

  async function addNode(type, x, y, connectFrom) {
    const g = graph();
    if (!g) return;
    const t = nodeType(type);
    if (t.category === "trigger" && g.nodes.some((n) => nodeType(n.type).category === "trigger")) {
      const ok = await ask(tr("A flow has exactly one trigger. Replace the current trigger?"), { title: tr("Replace trigger"), confirm_label: tr("Replace") });
      const old = g.nodes.find((n) => nodeType(n.type).category === "trigger");
      if (!ok || graph() !== g || !old) return;
      pushUndo();
      const replacement = { id: old.id, type: type, x: old.x, y: old.y, params: defaultParams(type) };
      g.nodes[g.nodes.indexOf(old)] = replacement;
      S.selected = { kind: "node", id: old.id };
      render();
      return;
    }
    pushUndo();
    const node = { id: newID(type), type: type, x: snap(x), y: snap(y), params: defaultParams(type) };
    g.nodes.push(node);
    if (connectFrom && canConnect(connectFrom.id, connectFrom.port, node.id)) {
      g.connections.push({ from: connectFrom.id, port: connectFrom.port === "main" ? "" : connectFrom.port, to: node.id });
    }
    S.selected = { kind: "node", id: node.id };
    render();
  }

  // ensureFlow opens a new, unsaved flow when none is open, so a
  // building block can be placed right away.
  function ensureFlow() {
    if (!S.flow) startFlow(tr("New Flow"), { nodes: [], connections: [] }, "");
  }

  function addNodeFromPalette(type) {
    ensureFlow();
    const g = graph();
    let from = null;
    let x = 80;
    let y = 200;
    if (S.selected && S.selected.kind === "node") {
      const base = findNode(S.selected.id);
      const t = nodeType(base.type);
      const port = t.outputs.find((p) => p !== "error");
      if (port) {
        from = { id: base.id, port: port };
        const siblings = g.connections.filter((c) => c.from === base.id).length;
        x = base.x + NODE_WIDTH + 60;
        y = base.y + siblings * 120;
      }
    } else if (g.nodes.length) {
      const maxX = Math.max.apply(null, g.nodes.map((n) => n.x));
      x = maxX + NODE_WIDTH + 60;
      y = g.nodes[g.nodes.length - 1].y;
    }
    addNode(type, x, y, from);
  }

  function reachable(from, target) {
    const g = graph();
    const seen = new Set();
    const stack = [from];
    while (stack.length) {
      const id = stack.pop();
      if (id === target) return true;
      if (seen.has(id)) continue;
      seen.add(id);
      g.connections.filter((c) => c.from === id).forEach((c) => stack.push(c.to));
    }
    return false;
  }

  function canConnect(from, port, to) {
    const g = graph();
    if (from === to) return false;
    const target = findNode(to);
    if (!target || nodeType(target.type).category === "trigger") return false;
    const p = port === "main" ? "" : port;
    if (g.connections.some((c) => c.from === from && (c.port || "") === p && c.to === to)) return false;
    return !reachable(to, from); // no cycles
  }

  function connect(from, port, to) {
    if (!canConnect(from, port, to)) {
      toast(tr("This connection is not possible (loop, trigger or duplicate)."), "error");
      return;
    }
    pushUndo();
    graph().connections.push({ from: from, port: port === "main" ? "" : port, to: to });
    renderEdges();
  }

  function removeEdge(index) {
    pushUndo();
    graph().connections.splice(index, 1);
    S.selected = null;
    render();
  }

  function removeNode(id) {
    const g = graph();
    const node = findNode(id);
    if (!node) return;
    pushUndo();
    g.nodes = g.nodes.filter((n) => n.id !== id);
    g.connections = g.connections.filter((c) => c.from !== id && c.to !== id);
    S.selected = null;
    render();
  }

  function duplicateNode(id) {
    const node = findNode(id);
    if (!node || nodeType(node.type).category === "trigger") return;
    pushUndo();
    const copy = clone(node);
    copy.id = newID(node.type);
    copy.x = node.x + 40;
    copy.y = node.y + 60;
    graph().nodes.push(copy);
    S.selected = { kind: "node", id: copy.id };
    render();
  }

  function autoLayout() {
    const g = graph();
    if (!g || !g.nodes.length) return;
    pushUndo();
    const trigger = g.nodes.find((n) => nodeType(n.type).category === "trigger");
    const level = {};
    if (trigger) {
      level[trigger.id] = 0;
      const queue = [trigger.id];
      let guard = 0;
      while (queue.length && guard++ < 5000) {
        const id = queue.shift();
        g.connections.filter((c) => c.from === id).forEach((c) => {
          if (level[c.to] === undefined || level[c.to] < level[id] + 1) {
            level[c.to] = level[id] + 1;
            queue.push(c.to);
          }
        });
      }
    }
    const rows = {};
    g.nodes.forEach((n) => {
      const l = level[n.id] !== undefined ? level[n.id] : 0;
      rows[l] = (rows[l] || 0) + 1;
      n.x = 80 + l * (NODE_WIDTH + 80);
      n.y = 60 + (rows[l] - 1) * 160;
    });
    render();
    fitView();
  }

  function fitView() {
    const g = graph();
    if (!g || !g.nodes.length) return;
    const boxes = Array.from(nodesLayer.querySelectorAll(".flow-node"));
    let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
    boxes.forEach((box) => {
      const n = findNode(box.dataset.id);
      minX = Math.min(minX, n.x);
      minY = Math.min(minY, n.y);
      maxX = Math.max(maxX, n.x + box.offsetWidth);
      maxY = Math.max(maxY, n.y + box.offsetHeight);
    });
    const rect = stage.getBoundingClientRect();
    const pad = 60;
    const z = Math.min(1.2, Math.max(0.25, Math.min((rect.width - pad * 2) / (maxX - minX), (rect.height - pad * 2) / (maxY - minY))));
    S.view.z = z;
    S.view.x = (rect.width - (maxX - minX) * z) / 2 - minX * z;
    S.view.y = (rect.height - (maxY - minY) * z) / 2 - minY * z;
    applyView();
  }

  function zoomAt(factor, clientX, clientY) {
    const rect = stage.getBoundingClientRect();
    const cx = clientX === undefined ? rect.width / 2 : clientX - rect.left;
    const cy = clientY === undefined ? rect.height / 2 : clientY - rect.top;
    const z = Math.min(2, Math.max(0.2, S.view.z * factor));
    S.view.x = cx - (cx - S.view.x) * (z / S.view.z);
    S.view.y = cy - (cy - S.view.y) * (z / S.view.z);
    S.view.z = z;
    applyView();
  }

  // ------------------------------------------------- canvas interaction

  let drag = null; // {mode: pan|node|connect, ...}
  let tempPath = null;

  // Controls lying on the canvas (quick add, zoom) handle their own
  // clicks: the canvas must not close them or capture the pointer.
  function onOverlay(e) {
    return !!e.target.closest(".flow-quickadd, .flow-zoom");
  }

  stage.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || !S.flow || onOverlay(e)) return;
    hideQuickAdd();
    const port = e.target.closest(".flow-port-out");
    const nodeBox = e.target.closest(".flow-node");
    const hit = e.target.closest(".flow-edge-hit");
    if (port && nodeBox) {
      e.preventDefault();
      const from = { id: nodeBox.dataset.id, port: port.dataset.port };
      const start = portPoint(from.id, from.port);
      drag = { mode: "connect", from: from, start: start };
      tempPath = document.createElementNS(SVG, "path");
      tempPath.setAttribute("class", "flow-edge is-temp");
      edgesLayer.appendChild(tempPath);
      stage.setPointerCapture(e.pointerId);
      return;
    }
    if (nodeBox) {
      if (e.target.closest(".flow-port-in")) return;
      const node = findNode(nodeBox.dataset.id);
      drag = { mode: "node", id: node.id, startX: e.clientX, startY: e.clientY, x: node.x, y: node.y, moved: false, box: nodeBox };
      if (!S.selected || S.selected.kind !== "node" || S.selected.id !== node.id) {
        S.selected = { kind: "node", id: node.id };
        nodesLayer.querySelectorAll(".flow-node.is-selected").forEach((b) => b.classList.remove("is-selected"));
        nodeBox.classList.add("is-selected");
        renderEdges();
        renderInspector();
      }
      stage.setPointerCapture(e.pointerId);
      return;
    }
    if (hit) {
      S.selected = { kind: "edge", index: Number(hit.dataset.index) };
      render();
      return;
    }
    drag = { mode: "pan", startX: e.clientX, startY: e.clientY, x: S.view.x, y: S.view.y, moved: false };
    stage.classList.add("is-panning");
    stage.setPointerCapture(e.pointerId);
  });

  stage.addEventListener("pointermove", (e) => {
    if (!drag) return;
    if (drag.mode === "pan") {
      drag.moved = drag.moved || Math.abs(e.clientX - drag.startX) + Math.abs(e.clientY - drag.startY) > 3;
      S.view.x = drag.x + e.clientX - drag.startX;
      S.view.y = drag.y + e.clientY - drag.startY;
      applyView();
    } else if (drag.mode === "node") {
      const dx = (e.clientX - drag.startX) / S.view.z;
      const dy = (e.clientY - drag.startY) / S.view.z;
      if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 3) return;
      if (!drag.moved) {
        pushUndo();
        drag.moved = true;
      }
      const node = findNode(drag.id);
      node.x = snap(drag.x + dx);
      node.y = snap(drag.y + dy);
      drag.box.style.left = node.x + "px";
      drag.box.style.top = node.y + "px";
      renderEdges();
    } else if (drag.mode === "connect") {
      const p = stagePoint(e.clientX, e.clientY);
      tempPath.setAttribute("d", curve(drag.start, p));
      nodesLayer.querySelectorAll(".flow-node.is-drop-target").forEach((b) => b.classList.remove("is-drop-target"));
      const over = document.elementFromPoint(e.clientX, e.clientY);
      const target = over && over.closest(".flow-node");
      if (target && target.dataset.id !== drag.from.id) target.classList.add("is-drop-target");
    }
  });

  stage.addEventListener("pointerup", (e) => {
    if (!drag) return;
    const current = drag;
    drag = null;
    stage.classList.remove("is-panning");
    if (current.mode === "pan" && !current.moved) {
      S.selected = null;
      render();
    } else if (current.mode === "node" && current.moved) {
      renderInspector();
    } else if (current.mode === "connect") {
      if (tempPath) tempPath.remove();
      tempPath = null;
      nodesLayer.querySelectorAll(".flow-node.is-drop-target").forEach((b) => b.classList.remove("is-drop-target"));
      const over = document.elementFromPoint(e.clientX, e.clientY);
      const target = over && over.closest(".flow-node");
      if (target && target.dataset.id !== current.from.id) {
        connect(current.from.id, current.from.port, target.dataset.id);
      } else if (!target) {
        showQuickAdd(e.clientX, e.clientY, current.from);
      }
    }
  });

  stage.addEventListener("wheel", (e) => {
    if (!S.flow || onOverlay(e)) return;
    e.preventDefault();
    if (e.ctrlKey || e.metaKey) {
      zoomAt(Math.exp(-e.deltaY * 0.0015), e.clientX, e.clientY);
    } else {
      S.view.x -= e.deltaX;
      S.view.y -= e.deltaY;
      applyView();
    }
  }, { passive: false });

  stage.addEventListener("dblclick", (e) => {
    if (!S.flow || onOverlay(e) || e.target.closest(".flow-node")) return;
    showQuickAdd(e.clientX, e.clientY, null);
  });

  function draggedType(e) {
    const types = Array.from(e.dataTransfer.types || []);
    return types.indexOf(DRAG_TYPE) >= 0 || types.indexOf("text/plain") >= 0;
  }

  stage.addEventListener("dragover", (e) => {
    if (!draggedType(e)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
    stage.classList.add("is-drop");
  });

  stage.addEventListener("dragleave", (e) => {
    if (!stage.contains(e.relatedTarget)) stage.classList.remove("is-drop");
  });

  stage.addEventListener("drop", (e) => {
    stage.classList.remove("is-drop");
    let type = e.dataTransfer.getData(DRAG_TYPE);
    if (!type) {
      const text = e.dataTransfer.getData("text/plain") || "";
      if (text.indexOf(DRAG_PREFIX) === 0) type = text.slice(DRAG_PREFIX.length);
    }
    if (!type || !S.types[type]) return;
    e.preventDefault();
    ensureFlow();
    const p = stagePoint(e.clientX, e.clientY);
    addNode(type, p.x - NODE_WIDTH / 2, p.y - 30, null);
  });

  // Quick add: drop a connection on empty space or double-click.
  let quickContext = null;
  function showQuickAdd(clientX, clientY, from) {
    const box = $("quick-add");
    const rect = stage.getBoundingClientRect();
    quickContext = { point: stagePoint(clientX, clientY), from: from };
    box.style.left = Math.min(clientX - rect.left, rect.width - 300) + "px";
    box.style.top = Math.min(clientY - rect.top, rect.height - 320) + "px";
    box.hidden = false;
    $("quick-add-search").value = "";
    renderQuickAdd();
    $("quick-add-search").focus();
  }

  function hideQuickAdd() {
    $("quick-add").hidden = true;
    quickContext = null;
  }

  function renderQuickAdd() {
    const list = $("quick-add-list");
    const query = $("quick-add-search").value.trim().toLowerCase();
    list.textContent = "";
    S.catalog.nodes
      .filter((t) => (!quickContext || !quickContext.from || t.category !== "trigger") &&
        (!query || (t.label + " " + t.description).toLowerCase().includes(query)))
      .slice(0, 40)
      .forEach((t) => {
        const item = el("button", "flow-quickadd-item cat-" + categoryColors[t.category]);
        item.type = "button";
        item.appendChild(icon(t.icon));
        item.appendChild(el("span", "", t.label));
        item.addEventListener("click", () => {
          const ctx = quickContext;
          hideQuickAdd();
          if (ctx) addNode(t.type, ctx.point.x, ctx.point.y - 30, ctx.from);
        });
        list.appendChild(item);
      });
  }

  $("quick-add-search").addEventListener("input", renderQuickAdd);
  $("quick-add-search").addEventListener("keydown", (e) => {
    if (e.key === "Escape") hideQuickAdd();
    if (e.key === "Enter") {
      const first = $("quick-add-list").querySelector("button");
      if (first) first.click();
    }
  });

  // ----------------------------------------------------------- keyboard

  document.addEventListener("keydown", (e) => {
    const typing = e.target.closest("input, textarea, select, [contenteditable]");
    const mod = e.ctrlKey || e.metaKey;
    if (mod && e.key.toLowerCase() === "s") {
      e.preventDefault();
      saveFlow();
      return;
    }
    if (mod && e.key === "Enter") {
      e.preventDefault();
      openTestDialog();
      return;
    }
    if (typing || !S.flow) return;
    if (mod && e.key.toLowerCase() === "z") {
      e.preventDefault();
      if (e.shiftKey) redo(); else undo();
    } else if (mod && e.key.toLowerCase() === "y") {
      e.preventDefault();
      redo();
    } else if (mod && e.key.toLowerCase() === "d" && S.selected && S.selected.kind === "node") {
      e.preventDefault();
      duplicateNode(S.selected.id);
    } else if ((e.key === "Delete" || e.key === "Backspace") && S.selected) {
      e.preventDefault();
      if (S.selected.kind === "node") removeNode(S.selected.id);
      else removeEdge(S.selected.index);
    } else if (e.key === "Escape") {
      hideQuickAdd();
      S.selected = null;
      render();
    } else if (e.key === "f" || e.key === "F") {
      fitView();
    } else if (e.key === "+" || e.key === "=") {
      zoomAt(1.2);
    } else if (e.key === "-") {
      zoomAt(1 / 1.2);
    } else if (e.key === "Tab" && !e.shiftKey) {
      e.preventDefault();
      setSideTab("palette");
      $("palette-search").focus();
    }
  });

  // ---------------------------------------------------------- inspector

  function field(labelText, control, help) {
    const wrap = el("div", "studio-field");
    const label = el("label", "", labelText);
    if (control.id) label.htmlFor = control.id;
    wrap.appendChild(label);
    wrap.appendChild(control);
    if (help) wrap.appendChild(el("small", "hint", help));
    return wrap;
  }

  let fieldCounter = 0;
  function uid() {
    fieldCounter++;
    return "fx-" + fieldCounter;
  }

  function renderInspector() {
    inspector.textContent = "";
    if (!S.flow) {
      return;
    }
    if (S.selected && S.selected.kind === "node") {
      const node = findNode(S.selected.id);
      if (node) {
        renderNodeInspector(node);
        return;
      }
    }
    if (S.selected && S.selected.kind === "edge") {
      const c = graph().connections[S.selected.index];
      if (c) {
        inspector.appendChild(el("h3", "", tr("Connection")));
        const from = findNode(c.from);
        const to = findNode(c.to);
        inspector.appendChild(el("p", "", (from ? from.name || nodeType(from.type).label : c.from) +
          (c.port ? " (" + (portLabels[c.port] || c.port) + ")" : "") + " → " + (to ? to.name || nodeType(to.type).label : c.to)));
        const del = el("button", "danger is-small", tr("Delete connection"));
        del.type = "button";
        del.addEventListener("click", () => removeEdge(S.selected.index));
        inspector.appendChild(del);
        return;
      }
    }
    renderFlowInspector();
  }

  function renderFlowInspector() {
    inspector.appendChild(el("h3", "", tr("Flow")));
    if (isDraft(S.flow)) inspector.appendChild(el("p", "hint flow-issue", tr("Draft, cannot be activated yet. Still open: {reason}", { reason: S.flow.issue })));
    const desc = el("textarea");
    desc.id = uid();
    desc.rows = 3;
    desc.value = S.flow.description || "";
    desc.placeholder = tr("What is this flow for?");
    desc.addEventListener("input", () => { S.flow.description = desc.value; setDirty(true); });
    inspector.appendChild(field(tr("Description"), desc));

    const facts = el("dl", "flow-facts");
    const add = (k, v) => {
      if (!v) return;
      facts.appendChild(el("dt", "", k));
      facts.appendChild(el("dd", "", v));
    };
    add(tr("ID"), S.flow.id ? String(S.flow.id) : tr("not saved yet"));
    add(tr("Last run"), S.flow.last_run_at ? formatTime(S.flow.last_run_at) + " – " + statusLabel(S.flow.last_status) : "");
    add(tr("Message"), S.flow.last_message || "");
    add(tr("Next run"), S.flow.next_run_at ? formatTime(S.flow.next_run_at) : "");
    add(tr("Nodes"), String(graph().nodes.length));
    inspector.appendChild(facts);

    const help = el("div", "flow-help");
    help.appendChild(el("h4", "", tr("How to use")));
    [
      tr("Drag nodes from the sidebar onto the canvas or click them."),
      tr("Drag from the dot on the right of a node to the next node to connect them. Releasing on empty space opens the quick selection."),
      tr("Double-click the canvas: add a node. Mouse wheel: move, Ctrl + mouse wheel: zoom."),
      tr("Del deletes, Ctrl+D duplicates, Ctrl+Z/Y undo/redo, F shows everything, Ctrl+S saves, Ctrl+Enter tests."),
      tr("Expressions such as {{trigger.object.data.title}} or {{nodes.ID.text}} connect the data of the steps."),
    ].forEach((line) => help.appendChild(el("p", "hint", line)));
    inspector.appendChild(help);
    const security = el("p", "hint flow-security");
    security.textContent = tr("Triggered runs use the rights of the person who last saved the flow; test and manual runs use yours. User accounts, passwords and roles are blocked for automations.");
    inspector.appendChild(security);
  }

  function upstreamNodes(id) {
    const g = graph();
    const result = [];
    const seen = new Set();
    let loop = false;
    const stack = [id];
    while (stack.length) {
      const current = stack.pop();
      g.connections.filter((c) => c.to === current).forEach((c) => {
        if (c.port === "each") loop = true;
        if (!seen.has(c.from)) {
          seen.add(c.from);
          result.push(findNode(c.from));
          stack.push(c.from);
        }
      });
    }
    return { nodes: result.filter(Boolean), loop: loop };
  }

  function variablesFor(node) {
    const vars = [];
    const up = upstreamNodes(node.id);
    up.nodes.forEach((n) => {
      const t = nodeType(n.type);
      const prefix = t.category === "trigger" ? "trigger." : "nodes." + n.id + ".";
      (t.produces || []).forEach((key) => vars.push({ expr: prefix + key, label: (n.name || t.label) + " → " + key }));
      if (t.category === "trigger" && n.type === "trigger.element") {
        vars.push({ expr: "trigger.object.data.FIELD", label: tr("Trigger → object field (replace FIELD)") });
      }
    });
    graph().nodes.filter((n) => n.type === "logic.set").forEach((n) => {
      (n.params.assignments || "").split("\n").forEach((line) => {
        const name = line.split("=")[0].trim();
        if (name) vars.push({ expr: "vars." + name, label: tr("Variable {name}", { name: name }) });
      });
    });
    if (up.loop) {
      vars.push({ expr: "item", label: tr("Current item of the loop") });
      vars.push({ expr: "index", label: tr("Position in the loop (from 0)") });
    }
    [["now.date", tr("Today ({date})", { date: "2026-12-18" })], ["now.de", tr("Today ({date})", { date: "18.12.2026" })], ["now.time", tr("Time")], ["now.iso", tr("ISO timestamp")], ["now.unix", tr("Unix time")], ["flow.name", tr("Name of the flow")]]
      .forEach((v) => vars.push({ expr: v[0], label: v[1] }));
    return vars;
  }

  function insertAtCursor(control, text) {
    const start = control.selectionStart || control.value.length;
    const end = control.selectionEnd || control.value.length;
    control.value = control.value.slice(0, start) + text + control.value.slice(end);
    control.focus();
    control.selectionStart = control.selectionEnd = start + text.length;
    control.dispatchEvent(new Event("input", { bubbles: true }));
  }

  function variableButton(node, control) {
    const wrap = el("div", "flow-var-picker");
    const btn = el("button", "flow-var-btn is-small");
    btn.type = "button";
    btn.title = tr("Insert data from previous steps");
    btn.appendChild(icon("data_object"));
    btn.appendChild(el("span", "", tr("Variable")));
    const menu = el("div", "flow-var-menu");
    menu.hidden = true;
    btn.addEventListener("click", () => {
      menu.textContent = "";
      const search = el("input");
      search.type = "search";
      search.placeholder = tr("filter…");
      menu.appendChild(search);
      const list = el("div", "flow-var-list");
      menu.appendChild(list);
      const vars = variablesFor(node);
      const draw = () => {
        list.textContent = "";
        const q = search.value.toLowerCase();
        vars.filter((v) => !q || (v.expr + v.label).toLowerCase().includes(q)).forEach((v) => {
          const item = el("button", "flow-var-item");
          item.type = "button";
          item.appendChild(el("code", "", "{{" + v.expr + "}}"));
          item.appendChild(el("small", "", v.label));
          item.addEventListener("click", () => {
            menu.hidden = true;
            insertAtCursor(control, "{{" + v.expr + "}}");
          });
          list.appendChild(item);
        });
        if (!list.children.length) list.appendChild(el("p", "hint", tr("No data from previous steps, connect them first.")));
      };
      search.addEventListener("input", draw);
      draw();
      menu.hidden = !menu.hidden;
      if (!menu.hidden) search.focus();
    });
    wrap.appendChild(btn);
    wrap.appendChild(menu);
    return wrap;
  }

  function checkJSON(value) {
    if (!value.trim()) return "";
    const probe = value.replace(/\{\{[^}]*\}\}/g, "0");
    try {
      JSON.parse(probe);
      return "";
    } catch (e) {
      return tr("Check JSON: {reason}", { reason: e.message });
    }
  }

  function renderParam(node, p) {
    const value = (node.params || {})[p.key];
    const set = (v) => {
      if (v === "" || v === undefined) delete node.params[p.key];
      else node.params[p.key] = v;
      setDirty(true);
      refreshNode(node);
    };
    let control;
    const id = uid();
    switch (p.type) {
      case "select": {
        control = el("select");
        p.options.forEach((opt, i) => {
          const o = el("option", "", (p.option_names && p.option_names[i]) || opt || "—");
          o.value = opt;
          control.appendChild(o);
        });
        control.value = value !== undefined ? value : (p.default || "");
        control.addEventListener("change", () => { pushUndoOnce(node); set(control.value); });
        break;
      }
      case "bool": {
        const label = el("label", "checkbox");
        const box = el("input");
        box.type = "checkbox";
        box.id = id;
        box.checked = (value !== undefined ? value : p.default) === "true";
        box.addEventListener("change", () => { pushUndoOnce(node); set(box.checked ? "true" : "false"); });
        label.appendChild(box);
        label.appendChild(document.createTextNode(" " + p.label));
        const wrap = el("div", "studio-field");
        wrap.appendChild(label);
        if (p.help) wrap.appendChild(el("small", "hint", p.help));
        return wrap;
      }
      case "class":
      case "language": {
        const options = p.type === "class" ? S.catalog.classes : S.catalog.languages;
        control = el("input");
        control.type = "text";
        const listID = id + "-list";
        control.setAttribute("list", listID);
        const datalist = el("datalist");
        datalist.id = listID;
        options.forEach((o) => {
          const opt = el("option");
          opt.value = o.key;
          opt.label = o.name;
          datalist.appendChild(opt);
        });
        control.value = value || "";
        control.placeholder = p.placeholder || (p.type === "class" ? tr("Choose class") : tr("Choose language"));
        control.addEventListener("input", () => set(control.value));
        control.addEventListener("focus", () => pushUndoOnce(node));
        control.id = id;
        const wrap = field(p.label + (p.required ? " *" : ""), control, p.help);
        wrap.appendChild(datalist);
        return wrap;
      }
      case "textarea":
      case "json":
      case "code": {
        control = el("textarea", p.type === "textarea" ? "" : "flow-code");
        control.rows = p.type === "textarea" ? 4 : 6;
        control.value = value || "";
        control.placeholder = p.placeholder || "";
        control.spellcheck = p.type === "textarea";
        break;
      }
      case "number": {
        control = el("input");
        control.type = "text";
        control.inputMode = "numeric";
        control.value = value || "";
        control.placeholder = p.default || p.placeholder || "";
        break;
      }
      default: {
        control = el("input");
        control.type = "text";
        control.value = value || "";
        control.placeholder = p.placeholder || "";
      }
    }
    control.id = id;
    if (p.type !== "select") {
      let warn = null;
      control.addEventListener("focus", () => pushUndoOnce(node));
      control.addEventListener("input", () => {
        set(control.value);
        if (p.type === "json" && warn) warn.textContent = checkJSON(control.value);
      });
      const wrap = field(p.label + (p.required ? " *" : ""), control, p.help);
      if (p.type === "json") {
        warn = el("small", "flow-warn", checkJSON(control.value));
        wrap.appendChild(warn);
      }
      if (p.type !== "number" && p.key !== "webhook_token") wrap.appendChild(variableButton(node, control));
      return wrap;
    }
    return field(p.label + (p.required ? " *" : ""), control, p.help);
  }

  // One undo entry per focused field edit (not per keystroke).
  let undoArmed = null;
  function pushUndoOnce(node) {
    if (undoArmed === node.id + ":" + (document.activeElement && document.activeElement.id)) return;
    undoArmed = node.id + ":" + (document.activeElement && document.activeElement.id);
    pushUndo();
  }

  function refreshNode(node) {
    // Re-render the canvas node (summary, case labels) without losing
    // the inspector focus.
    renderNodes();
    renderEdges();
  }

  function renderNodeInspector(node) {
    const t = nodeType(node.type);
    const head = el("div", "flow-inspector-head cat-" + categoryColors[t.category]);
    head.appendChild(icon(t.icon));
    const titles = el("div", "");
    titles.appendChild(el("strong", "", t.label));
    titles.appendChild(el("small", "", node.id));
    head.appendChild(titles);
    inspector.appendChild(head);
    inspector.appendChild(el("p", "hint", t.description));

    const name = el("input");
    name.type = "text";
    name.id = uid();
    name.value = node.name || "";
    name.placeholder = t.label;
    name.maxLength = 120;
    name.addEventListener("focus", () => pushUndoOnce(node));
    name.addEventListener("input", () => { node.name = name.value; setDirty(true); refreshNode(node); });
    inspector.appendChild(field(tr("Name"), name));

    if (node.type === "trigger.webhook") inspector.appendChild(webhookBox(node));

    t.params.forEach((p) => inspector.appendChild(renderParam(node, p)));

    const notes = el("textarea");
    notes.id = uid();
    notes.rows = 2;
    notes.value = node.notes || "";
    notes.placeholder = tr("Note (shown on the node)");
    notes.addEventListener("focus", () => pushUndoOnce(node));
    notes.addEventListener("input", () => { node.notes = notes.value; setDirty(true); refreshNode(node); });
    inspector.appendChild(field(tr("Note"), notes));

    if (t.category !== "trigger") {
      const opts = el("div", "flow-node-options");
      [["continue_on_error", tr("Continue on error"), tr("Without a connected error output the flow still continues through the normal output.")],
        ["disabled", tr("Disabled (skip)"), tr("The node is skipped; the run continues through the first output.")]].forEach((o) => {
        const label = el("label", "checkbox");
        label.title = o[2];
        const box = el("input");
        box.type = "checkbox";
        box.checked = !!node[o[0]];
        box.addEventListener("change", () => {
          pushUndo();
          node[o[0]] = box.checked;
          refreshNode(node);
        });
        label.appendChild(box);
        label.appendChild(document.createTextNode(" " + o[1]));
        opts.appendChild(label);
      });
      inspector.appendChild(opts);
    }

    const actions = el("div", "plugin-actions");
    if (t.category !== "trigger") {
      const dup = el("button", "is-small", tr("Duplicate"));
      dup.type = "button";
      dup.addEventListener("click", () => duplicateNode(node.id));
      actions.appendChild(dup);
    }
    const del = el("button", "danger is-small", tr("Delete"));
    del.type = "button";
    del.addEventListener("click", () => removeNode(node.id));
    actions.appendChild(del);
    inspector.appendChild(actions);

    const steps = runStepsFor(node.id);
    if (steps.length) {
      const box = el("div", "flow-output");
      box.appendChild(el("h4", "", tr("Result of the displayed run")));
      steps.slice(-5).forEach((s) => {
        const row = el("div", "flow-output-step is-" + s.status);
        row.appendChild(el("strong", "", statusLabel(s.status) + (s.index !== undefined && s.index !== null ? " · " + tr("Item {index}", { index: s.index }) : "") + (s.ms ? " · " + s.ms + " ms" : "")));
        if (s.message) row.appendChild(el("p", "", s.message));
        if (s.output !== undefined && s.output !== null) row.appendChild(el("pre", "flow-code", JSON.stringify(s.output, null, 2)));
        box.appendChild(row);
      });
      inspector.appendChild(box);
    }
  }

  function webhookBox(node) {
    const box = el("div", "flow-webhook");
    const url = location.origin + (app.dataset.webhookBase || "/b/ai/webhook/") + (node.params.webhook_token || "");
    box.appendChild(el("small", "hint", tr("Request (POST, JSON body):")));
    const code = el("code", "flow-webhook-url", url);
    box.appendChild(code);
    const actions = el("div", "plugin-actions");
    const copy = el("button", "is-small", tr("Copy URL"));
    copy.type = "button";
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(url);
        toast(tr("URL copied"));
      } catch (e) {
        toast(tr("Copying is not possible"), "error");
      }
    });
    const renew = el("button", "is-small", tr("New token"));
    renew.type = "button";
    renew.addEventListener("click", async () => {
      const ok = await ask(tr("Generate a new token? The old URL stops working after saving."), { title: tr("Webhook token"), confirm_label: tr("Generate new") });
      if (!ok || findNode(node.id) !== node) return;
      pushUndo();
      node.params.webhook_token = randomToken();
      renderInspector();
    });
    actions.appendChild(copy);
    actions.appendChild(renew);
    box.appendChild(actions);
    return box;
  }

  // --------------------------------------------------------------- runs

  function statusLabel(status) {
    return { ok: tr("Success"), error: tr("Error"), warning: tr("with warnings"), running: tr("running"), skipped: tr("skipped") }[status] || status || "–";
  }

  function formatTime(value) {
    const d = new Date(value);
    if (isNaN(d)) return value;
    return d.toLocaleString(window.aiLocale, { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }

  const modeLabels = { manual: tr("Test/manual"), event: tr("Event"), schedule: tr("Schedule"), webhook: tr("Webhook") };

  async function loadRuns() {
    const list = $("runs-list");
    list.textContent = "";
    $("runs-summary").textContent = "";
    if (!S.flow || !S.flow.id) {
      S.runs = [];
      list.appendChild(el("li", "hint", tr("No runs yet (save the flow or start a test run).")));
      return;
    }
    try {
      S.runs = await request("/" + S.flow.id + "/runs");
    } catch (e) {
      list.appendChild(el("li", "hint", e.message));
      return;
    }
    const errors = S.runs.filter((r) => r.status === "error").length;
    $("runs-summary").textContent = S.runs.length ? tr("Runs: {count}", { count: S.runs.length }) + (errors ? ", " + tr("with errors: {count}", { count: errors }) : "") : "";
    if (!S.runs.length) list.appendChild(el("li", "hint", tr("No runs yet.")));
    S.runs.forEach((run) => {
      const li = el("li", "flow-run-item is-" + run.status + (S.run && S.run.id === run.id ? " is-active" : ""));
      const btn = el("button", "");
      btn.type = "button";
      btn.appendChild(el("span", "flow-status-dot is-" + run.status));
      const text = el("span", "flow-run-text");
      text.appendChild(el("strong", "", formatTime(run.started_at) + " · " + (modeLabels[run.mode] || run.mode)));
      text.appendChild(el("small", "", statusLabel(run.status) + (run.message ? " – " + run.message : "")));
      btn.appendChild(text);
      btn.addEventListener("click", () => showRun(run));
      li.appendChild(btn);
      list.appendChild(li);
    });
  }

  function showRun(run) {
    S.run = run;
    $("btn-clear-run").hidden = false;
    openRuns(true);
    const detail = $("run-detail");
    detail.textContent = "";
    const head = el("div", "flow-run-head is-" + run.status);
    head.appendChild(el("strong", "", statusLabel(run.status)));
    head.appendChild(el("span", "", run.message || ""));
    detail.appendChild(head);
    const table = el("table", "flow-run-steps");
    const tbody = el("tbody");
    (run.steps || []).forEach((s) => {
      const row = el("tr", "is-" + s.status);
      const node = findNode(s.node);
      row.appendChild(el("td", "", statusLabel(s.status)));
      row.appendChild(el("td", "", (node && node.name) || nodeType(s.type).label));
      row.appendChild(el("td", "", s.index !== undefined && s.index !== null ? "#" + s.index : ""));
      row.appendChild(el("td", "", s.ms ? s.ms + " ms" : ""));
      row.appendChild(el("td", "", s.message || ""));
      row.addEventListener("click", () => {
        if (findNode(s.node)) {
          S.selected = { kind: "node", id: s.node };
          render();
        }
      });
      tbody.appendChild(row);
    });
    table.appendChild(tbody);
    detail.appendChild(table);
    if (run.trigger && Object.keys(run.trigger).length) {
      const details = el("details", "");
      details.appendChild(el("summary", "", tr("Trigger data")));
      details.appendChild(el("pre", "flow-code", JSON.stringify(run.trigger, null, 2)));
      detail.appendChild(details);
    }
    Array.from($("runs-list").children).forEach((li) => li.classList.remove("is-active"));
    render();
  }

  function openRuns(open) {
    $("runs-body").hidden = !open;
    $("flow-runs").classList.toggle("is-open", open);
    $("btn-toggle-runs").firstChild.textContent = open ? "expand_more" : "expand_less";
  }

  // ---------------------------------------------------------- test run

  function openTestDialog() {
    if (!S.flow) return;
    const trigger = graph().nodes.find((n) => nodeType(n.type).category === "trigger");
    const isElement = trigger && trigger.type === "trigger.element";
    $("test-element-field").hidden = !isElement;
    $("test-payload-field").hidden = isElement;
    if (isElement) {
      const kind = { object: tr("Object"), document: tr("Page"), asset: tr("Asset") }[trigger.params.kind] || trigger.params.kind;
      $("test-hint").textContent = tr("The test run simulates the event with an existing element ({kind}) and runs the current state with your rights. Actions are real.", { kind: kind });
    } else {
      $("test-hint").textContent = tr("The test run uses the current state with your rights, including unsaved changes. Actions are real (content is saved, mails are sent).");
    }
    $("dlg-test").showModal();
  }

  $("form-test").addEventListener("submit", async (e) => {
    if (e.submitter && e.submitter.value !== "run") return;
    e.preventDefault();
    const trigger = graph().nodes.find((n) => nodeType(n.type).category === "trigger");
    const body = { graph: S.flow.graph, name: $("flow-name").value };
    if (trigger && trigger.type === "trigger.element") {
      const id = parseInt($("test-element-id").value, 10);
      if (!id) {
        toast(tr("Please enter an element ID."), "error");
        return;
      }
      body.element = { kind: trigger.params.kind, id: id };
    } else {
      const raw = $("test-payload").value.trim();
      try {
        body.payload = raw ? JSON.parse(raw) : null;
      } catch (err) {
        toast(tr("The test data is not valid JSON."), "error");
        return;
      }
    }
    $("dlg-test").close();
    const btn = $("btn-test");
    btn.disabled = true;
    btn.classList.add("is-busy");
    try {
      const result = await request(S.flow.id ? "/" + S.flow.id + "/run" : "/run", { method: "POST", body: body });
      toast(tr("Test run: {status}", { status: statusLabel(result.status) }) + (result.message ? " – " + result.message : ""), result.status === "error" ? "error" : "info");
      await loadRuns();
      showRun({ id: result.run_id, status: result.status, message: result.message, steps: result.steps, started_at: new Date().toISOString(), mode: "manual" });
    } catch (err) {
      toast(err.message, "error");
    } finally {
      btn.disabled = false;
      btn.classList.remove("is-busy");
    }
  });

  // -------------------------------------------------------- new / AI

  function openNewDialog() {
    const grid = $("template-grid");
    grid.textContent = "";
    const ai = el("button", "flow-template is-ai");
    ai.type = "button";
    ai.appendChild(icon("auto_awesome"));
    ai.appendChild(el("strong", "", tr("Design with AI")));
    ai.appendChild(el("small", "", tr("Describe the process in your own words.")));
    ai.addEventListener("click", () => {
      $("dlg-new").close();
      openAIDialog();
    });
    grid.appendChild(ai);
    S.catalog.templates.forEach((tpl) => {
      const card = el("button", "flow-template");
      card.type = "button";
      card.appendChild(icon(tpl.icon || "bolt"));
      card.appendChild(el("strong", "", tpl.name));
      card.appendChild(el("small", "", tpl.description));
      card.addEventListener("click", async () => {
        $("dlg-new").close();
        const g = clone(tpl.graph);
        g.connections = g.connections || [];
        g.nodes.forEach((n) => { n.params = n.params || {}; });
        const opened = await newFlow(tpl.key === "blank" ? tr("New Flow") : tpl.name, g, tpl.key === "blank" ? "" : tpl.description);
        if (!opened) return;
        if (tpl.key !== "blank") toast(tr("Template loaded: fill in the required fields marked in red and save."));
        setSideTab("palette");
      });
      grid.appendChild(card);
    });
    $("dlg-new").showModal();
  }

  function openAIDialog() {
    $("ai-status").hidden = true;
    $("dlg-ai").showModal();
    $("ai-prompt").focus();
  }

  $("form-ai").addEventListener("submit", async (e) => {
    if (e.submitter && e.submitter.value !== "go") return;
    e.preventDefault();
    const prompt = $("ai-prompt").value.trim();
    if (!prompt) return;
    const status = $("ai-status");
    status.hidden = false;
    status.textContent = tr("The AI is designing the flow …");
    $("btn-ai-go").disabled = true;
    try {
      const draft = await request("/ai-draft", { method: "POST", body: { prompt: prompt } });
      $("dlg-ai").close();
      if (!(await newFlow(draft.name, draft.graph, draft.description))) return;
      toast(draft.warning ? tr("Draft loaded, please check: {warning}", { warning: draft.warning }) : tr("Draft loaded: check, test and save."), draft.warning ? "error" : "info");
    } catch (err) {
      status.textContent = err.message;
    } finally {
      $("btn-ai-go").disabled = false;
    }
  });

  // ----------------------------------------------------- chrome / wiring

  function setSideTab(tab) {
    document.querySelectorAll(".flow-side [data-tab]").forEach((b) => {
      b.classList.toggle("document-subnav-item-active", b.dataset.tab === tab);
      b.setAttribute("aria-selected", String(b.dataset.tab === tab));
    });
    document.querySelectorAll(".flow-side-panel").forEach((p) => { p.hidden = p.dataset.panel !== tab; });
  }

  document.querySelectorAll(".flow-side [data-tab]").forEach((b) => b.addEventListener("click", () => setSideTab(b.dataset.tab)));
  $("flow-search").addEventListener("input", renderFlowList);
  $("palette-search").addEventListener("input", renderPalette);
  $("btn-new-flow").addEventListener("click", openNewDialog);
  app.querySelector('[data-action="new"]').addEventListener("click", openNewDialog);
  $("btn-save").addEventListener("click", saveFlow);
  $("btn-test").addEventListener("click", openTestDialog);
  $("btn-ai-draft").addEventListener("click", openAIDialog);
  $("flow-name").addEventListener("input", () => { if (S.flow) { S.flow.name = $("flow-name").value; setDirty(true); } });
  $("flow-enabled").addEventListener("change", () => { if (S.flow) { S.flow.enabled = $("flow-enabled").checked; setDirty(true); } });
  $("btn-more").addEventListener("click", (e) => {
    e.stopPropagation();
    $("more-menu").hidden = !$("more-menu").hidden;
  });
  document.addEventListener("click", (e) => {
    if (!e.target.closest(".flow-menu")) $("more-menu").hidden = true;
    if (!e.target.closest(".flow-var-picker")) document.querySelectorAll(".flow-var-menu").forEach((m) => { m.hidden = true; });
    if (!e.target.closest("#quick-add") && !e.target.closest(".flow-stage")) hideQuickAdd();
  });
  $("more-menu").addEventListener("click", (e) => {
    const btn = e.target.closest("button[data-action]");
    if (!btn) return;
    $("more-menu").hidden = true;
    ({ layout: autoLayout, duplicate: duplicateFlow, export: exportFlow, import: () => $("import-file").click(), delete: deleteFlow })[btn.dataset.action]();
  });
  $("import-file").addEventListener("change", (e) => {
    if (e.target.files[0]) importFlow(e.target.files[0]);
    e.target.value = "";
  });
  app.querySelectorAll("[data-zoom]").forEach((b) => b.addEventListener("click", () => {
    const action = b.dataset.zoom;
    if (action === "in") zoomAt(1.2);
    else if (action === "out") zoomAt(1 / 1.2);
    else if (action === "fit") fitView();
    else if (action === "full") {
      if (document.fullscreenElement) document.exitFullscreen();
      else if (app.requestFullscreen) app.requestFullscreen();
    }
  }));
  $("btn-toggle-side").addEventListener("click", () => {
    S.sideHidden = !S.sideHidden;
    app.classList.toggle("is-side-hidden", S.sideHidden);
    $("btn-toggle-side").firstChild.textContent = S.sideHidden ? "left_panel_open" : "left_panel_close";
  });
  $("btn-toggle-inspector").addEventListener("click", () => {
    S.inspectorHidden = !S.inspectorHidden;
    app.classList.toggle("is-inspector-hidden", S.inspectorHidden);
    $("btn-toggle-inspector").firstChild.textContent = S.inspectorHidden ? "right_panel_open" : "right_panel_close";
  });
  $("btn-toggle-runs").addEventListener("click", () => openRuns($("runs-body").hidden));
  $("btn-reload-runs").addEventListener("click", loadRuns);
  $("btn-clear-run").addEventListener("click", () => {
    S.run = null;
    $("btn-clear-run").hidden = true;
    $("run-detail").textContent = "";
    render();
  });
  window.addEventListener("beforeunload", (e) => {
    if (S.dirty) {
      e.preventDefault();
      e.returnValue = "";
    }
  });

  // The editor fills the frame: wide page, height down to the bottom.
  document.body.classList.add("flow-wide");
  function fitHeight() {
    const top = app.getBoundingClientRect().top;
    app.style.height = Math.max(520, window.innerHeight - top - 12) + "px";
  }
  window.addEventListener("resize", fitHeight);
  document.addEventListener("fullscreenchange", () => {
    app.style.height = document.fullscreenElement ? "100vh" : "";
    if (!document.fullscreenElement) fitHeight();
    renderEdges();
  });

  (async function init() {
    fitHeight();
    render();
    try {
      await loadCatalog();
      const match = /^#flow-(\d+)$/.exec(location.hash);
      await loadFlows(match ? Number(match[1]) : 0);
      if (!S.flow && S.flows.length && !match) openFlow(S.flows[0]);
    } catch (e) {
      toast(tr("Loading failed: {reason}", { reason: e.message }), "error");
    }
  })();
})();
