const state = {
  datasets: [],
  selectedDatasets: new Set(),
  datasetsInitialized: false,
  messages: [],
  catalog: [],
  ollamaModels: [],
  charts: [],
  abortController: null,
};

const el = (id) => document.getElementById(id);

function formatBytes(n) {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let idx = 0;
  let val = n;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

function escapeHtml(text) {
  return String(text)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
}

async function refreshHealth() {
  try {
    const res = await fetch("/api/health");
    const data = await res.json();
    const eng = data.engine || {};
    const pill = el("enginePill");
    const text = el("engineStatusText");
    pill.className = "status-pill";
    const mode = el("engineMode").value;

    if (mode === "ollama") {
      const m = el("ollamaSelect").value;
      pill.classList.add(m ? "status-ready" : "status-stopped");
      text.textContent = m ? `Ollama: ${m}` : "Ollama (select model)";
    } else if (mode === "custom") {
      pill.classList.add("status-ready");
      text.textContent = "Custom Endpoint";
    } else {
      if (eng.status === "ready") {
        pill.classList.add("status-ready");
        text.textContent = `Local Ready: ${eng.activeModel}`;
      } else if (eng.status === "starting") {
        pill.classList.add("status-starting");
        text.textContent = `Loading ${eng.activeModel}...`;
      } else if (eng.status === "error") {
        pill.classList.add("status-error");
        text.textContent = "Engine Error";
      } else {
        pill.classList.add("status-stopped");
        text.textContent = "No Model Loaded (Open Model Hub)";
      }
    }
  } catch (err) {
    console.error(err);
  }
}

async function refreshModels() {
  const res = await fetch("/api/models");
  const data = await res.json();
  state.catalog = data.catalog || [];
  state.ollamaModels = data.ollamaModels || [];

  const ggufSel = el("ggufSelect");
  const prevGguf = ggufSel.value;
  ggufSel.innerHTML = "";
  const installed = state.catalog.filter((m) => m.installed);
  if (installed.length === 0) {
    ggufSel.innerHTML = '<option value="">No GGUF downloaded yet</option>';
  } else {
    for (const m of installed) {
      const opt = document.createElement("option");
      opt.value = m.fileName;
      opt.textContent = m.name;
      if (m.fileName === data.activeModel || m.fileName === prevGguf) opt.selected = true;
      ggufSel.appendChild(opt);
    }
  }

  const olSel = el("ollamaSelect");
  const prevOl = olSel.value;
  olSel.innerHTML = "";
  if (state.ollamaModels.length === 0) {
    olSel.innerHTML = '<option value="">Ollama not detected on :11434</option>';
  } else {
    for (const name of state.ollamaModels) {
      const opt = document.createElement("option");
      opt.value = name;
      opt.textContent = name;
      if (name === prevOl) opt.selected = true;
      olSel.appendChild(opt);
    }
  }

  renderCatalogModal(data.download);
}

function renderCatalogModal(dl) {
  const wrap = el("downloadProgressWrap");
  if (dl && dl.active) {
    wrap.classList.remove("hidden");
    el("dlTitle").textContent = `Downloading ${dl.fileName}...`;
    el("dlBar").style.width = `${dl.percent || 0}%`;
    el("dlStats").textContent = `${dl.percent || 0}% (${formatBytes(dl.downloaded)} / ${formatBytes(dl.total)})`;
  } else {
    wrap.classList.add("hidden");
  }

  const list = el("modelCatalogList");
  list.innerHTML = "";
  for (const m of state.catalog) {
    const item = document.createElement("div");
    item.className = "catalog-item";
    const badge = m.recommended ? '<span class="badge">Recommended</span>' : "";
    const actionBtn = m.installed
      ? `<button class="btn btn-primary btn-sm" data-load-file="${escapeHtml(m.fileName)}">Load Model</button>`
      : `<button class="btn btn-secondary btn-sm" data-dl-id="${escapeHtml(m.id)}">Download (${escapeHtml(m.sizeLabel)})</button>`;

    item.innerHTML = `
      <div class="catalog-meta">
        <h4>${escapeHtml(m.name)}${badge}</h4>
        <p>${escapeHtml(m.description)} &bull; <strong>${escapeHtml(m.minRam)}</strong></p>
      </div>
      <div>${actionBtn}</div>
    `;
    list.appendChild(item);
  }

  list.querySelectorAll("[data-dl-id]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const id = btn.getAttribute("data-dl-id");
      await fetch("/api/models/download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ modelId: id }),
      });
      refreshModels();
    });
  });

  list.querySelectorAll("[data-load-file]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const fn = btn.getAttribute("data-load-file");
      el("engineMode").value = "llama_cpp";
      updateEngineSelectorVisibility();
      el("modelHubModal").classList.add("hidden");
      await loadLocalModel(fn);
    });
  });
}

async function loadLocalModel(fileName) {
  if (!fileName) return;
  el("enginePill").className = "status-pill status-starting";
  el("engineStatusText").textContent = `Loading ${fileName}...`;
  const res = await fetch("/api/engine/start", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ fileName, ctxSize: 8192 }),
  });
  const data = await res.json();
  if (!res.ok) {
    alert(`Failed to start model: ${data.error || "Unknown error"}`);
  }
  await refreshModels();
  await refreshHealth();
}

async function refreshDatasets() {
  const res = await fetch("/api/datasets");
  const data = await res.json();
  state.datasets = data.datasets || [];
  const validNames = new Set(state.datasets.map((d) => d.name));
  for (const existing of [...state.selectedDatasets]) {
    if (!validNames.has(existing)) state.selectedDatasets.delete(existing);
  }
  if (!state.datasetsInitialized && state.selectedDatasets.size === 0 && state.datasets.length > 0) {
    state.selectedDatasets.add(state.datasets[0].name);
  }
  state.datasetsInitialized = true;

  const list = el("datasetList");
  list.innerHTML = "";
  for (const ds of state.datasets) {
    const row = document.createElement("div");
    row.className = "dataset-item";
    const checked = state.selectedDatasets.has(ds.name) ? "checked" : "";
    row.innerHTML = `
      <div class="dataset-left">
        <input type="checkbox" ${checked} data-ds-check="${escapeHtml(ds.name)}" />
        <span class="dataset-name" data-ds-inspect="${escapeHtml(ds.name)}" title="Inspect schema">${escapeHtml(ds.name)}</span>
      </div>
      <div class="row-gap">
        <span class="dataset-size">${formatBytes(ds.sizeBytes)}</span>
        <button class="btn btn-xs btn-ghost" data-ds-del="${escapeHtml(ds.name)}" title="Delete dataset">&times;</button>
      </div>
    `;
    list.appendChild(row);
  }

  list.querySelectorAll("[data-ds-check]").forEach((cb) => {
    cb.addEventListener("change", () => {
      const name = cb.getAttribute("data-ds-check");
      if (cb.checked) state.selectedDatasets.add(name);
      else state.selectedDatasets.delete(name);
      updateActiveDatasetBadge();
    });
  });

  list.querySelectorAll("[data-ds-inspect]").forEach((sp) => {
    sp.addEventListener("click", () => inspectDataset(sp.getAttribute("data-ds-inspect")));
  });

  list.querySelectorAll("[data-ds-del]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const name = btn.getAttribute("data-ds-del");
      if (!confirm(`Remove dataset "${name}" from workspace?`)) return;
      const dRes = await fetch(`/api/datasets?name=${encodeURIComponent(name)}`, { method: "DELETE" });
      if (dRes.ok) {
        state.selectedDatasets.delete(name);
        await refreshDatasets();
      }
    });
  });
  updateActiveDatasetBadge();
}

function updateActiveDatasetBadge() {
  const arr = [...state.selectedDatasets];
  el("activeDatasetsBadge").textContent = arr.length
    ? `Context: ${arr.join(", ")}`
    : "No dataset selected";
}

async function inspectDataset(name) {
  activateTab("schema");
  el("schemaPreview").innerHTML = `<div class="muted-note">Inspecting ${escapeHtml(name)}...</div>`;
  const res = await fetch(`/api/datasets/inspect?name=${encodeURIComponent(name)}`);
  const info = await res.json();
  if (!info.ok) {
    el("schemaPreview").innerHTML = `<div class="muted-note">Failed: ${escapeHtml(info.error || "Unknown error")}</div>`;
    return;
  }
  const metaNotes = [];
  if (info.sheetName) metaNotes.push(`sheet: <code>${escapeHtml(info.sheetName)}</code>`);
  if (info.headerRow > 0) metaNotes.push(`auto-detected header row ${info.headerRow + 1} (skipped ${info.headerRow} metadata row(s))`);
  const metaHtml = metaNotes.length ? `<div class="muted-note" style="margin-top:4px;">${metaNotes.join(" &bull; ")}</div>` : "";
  const colsHtml = (info.columns || [])
    .map((c) => `<tr><td><strong>${escapeHtml(c.name)}</strong></td><td>${escapeHtml(c.dtype)}</td><td>${c.nulls}</td><td>${escapeHtml((c.samples || []).join(", "))}</td></tr>`)
    .join("");
  const previewHeaders = (info.previewHeaders || []).map((h) => `<th>${escapeHtml(h)}</th>`).join("");
  const previewRows = (info.previewRows || [])
    .map((r) => `<tr>${r.map((v) => `<td>${escapeHtml(v)}</td>`).join("")}</tr>`)
    .join("");

  el("schemaPreview").innerHTML = `
    <div><strong>${escapeHtml(info.fileName)}</strong> — ${info.rows} rows &times; ${info.cols} columns</div>
    ${metaHtml}
    <table><thead><tr><th>Column</th><th>Type</th><th>Nulls</th><th>Samples</th></tr></thead><tbody>${colsHtml}</tbody></table>
    <div style="margin-top:10px;"><strong>Sample Rows</strong></div>
    <div style="overflow-x:auto;"><table><thead><tr>${previewHeaders}</tr></thead><tbody>${previewRows}</tbody></table></div>
  `;
}

async function uploadDatasetFile(file) {
  const fd = new FormData();
  fd.append("file", file);
  const res = await fetch("/api/datasets", { method: "POST", body: fd });
  const data = await res.json();
  if (data.ok) {
    state.selectedDatasets.add(data.name);
    await refreshDatasets();
    await inspectDataset(data.name);
  } else {
    alert(data.error || "Upload failed");
  }
}

function activateTab(tabName) {
  document.querySelectorAll(".tab-btn").forEach((b) => b.classList.toggle("active", b.dataset.tab === tabName));
  document.querySelectorAll(".tab-panel").forEach((p) => p.classList.toggle("active", p.id === `tab-${tabName}`));
}

function renderExecutionResult(res) {
  const out = [];
  out.push(`[Exit Code: ${res.exitCode}] (${res.durationMs} ms)\n`);
  if (res.stdout) out.push(res.stdout);
  if (res.stderr) out.push(`\n--- STDERR ---\n${res.stderr}`);
  el("consoleOutput").textContent = out.join("");

  if (res.charts && res.charts.length > 0) {
    state.charts = res.charts;
    el("chartCount").textContent = String(res.charts.length);
    const gallery = el("chartsGallery");
    gallery.classList.remove("empty-hint");
    gallery.innerHTML = "";
    for (const url of res.charts) {
      const card = document.createElement("div");
      card.className = "chart-card";
      card.innerHTML = `
        <img src="${url}" alt="Generated Plot" />
        <div class="chart-actions">
          <a class="btn btn-xs btn-secondary" href="${url}" download>Download PNG</a>
        </div>
      `;
      gallery.appendChild(card);
    }
    activateTab("charts");
  } else {
    activateTab("console");
  }
}

async function runPythonCode(code) {
  el("codeEditor").value = code;
  el("consoleOutput").textContent = "Running Python script...";
  activateTab("console");
  const res = await fetch("/api/execute", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code }),
  });
  const data = await res.json();
  renderExecutionResult(data);
  return data;
}

function renderAssistantContent(container, text, codeBlocks = []) {
  const thinkMatches = [...String(text).matchAll(/<think>([\s\S]*?)<\/think>/g)];
  const visibleText = String(text).replace(/<think>[\s\S]*?<\/think>/g, "").trim();
  const parts = visibleText.split(/```(?:python|py)?\s*\n[\s\S]*?```/g);
  const matches = [...visibleText.matchAll(/```(?:python|py)?\s*\n([\s\S]*?)```/g)];
  let html = "";
  if (thinkMatches.length > 0) {
    const tBody = thinkMatches.map((m) => m[1].trim()).join("\n\n");
    html += `<details class="think-details"><summary>Model reasoning (${tBody.length} chars)</summary><pre>${escapeHtml(tBody)}</pre></details>`;
  }
  for (let i = 0; i < parts.length; i++) {
    html += `<div>${escapeHtml(parts[i]).replaceAll("\n", "<br/>")}</div>`;
    if (i < matches.length) {
      const code = matches[i][1].trim();
      html += `
        <div class="code-card">
          <div class="code-card-head">
            <span>python</span>
            <div class="row-gap">
              <button class="btn btn-xs btn-primary" data-run-code="${i}">Run</button>
              <button class="btn btn-xs btn-secondary" data-edit-code="${i}">Edit</button>
            </div>
          </div>
          <pre>${escapeHtml(code)}</pre>
        </div>
      `;
    }
  }
  container.innerHTML = html;
  container.querySelectorAll("[data-run-code]").forEach((b) => {
    const idx = Number(b.getAttribute("data-run-code"));
    b.addEventListener("click", () => runPythonCode(matches[idx][1].trim()));
  });
  container.querySelectorAll("[data-edit-code]").forEach((b) => {
    const idx = Number(b.getAttribute("data-edit-code"));
    b.addEventListener("click", () => {
      el("codeEditor").value = matches[idx][1].trim();
    });
  });
}

async function sendMessage() {
  const prompt = el("promptInput").value.trim();
  if (!prompt) return;
  el("promptInput").value = "";

  const chat = el("chatMessages");
  const userDiv = document.createElement("div");
  userDiv.className = "msg msg-user";
  userDiv.textContent = prompt;
  chat.appendChild(userDiv);

  const userMsgIdx = state.messages.length;
  state.messages.push({ role: "user", content: prompt });
  let turnAssistantIdx = -1;

  let assistantDiv = document.createElement("div");
  assistantDiv.className = "msg msg-assistant";
  assistantDiv.textContent = "Thinking...";
  chat.appendChild(assistantDiv);
  chat.scrollTop = chat.scrollHeight;

  el("sendBtn").classList.add("hidden");
  el("stopBtn").classList.remove("hidden");
  state.abortController = new AbortController();

  const engineMode = el("engineMode").value;
  const modelName = engineMode === "ollama"
    ? el("ollamaSelect").value
    : engineMode === "custom"
      ? el("customModelInput").value
      : el("ggufSelect").value;

  let currentText = "";
  try {
    const res = await fetch("/api/chat", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: state.abortController.signal,
      body: JSON.stringify({
        messages: state.messages,
        selectedDatasets: [...state.selectedDatasets],
        engineMode,
        customUrl: el("customUrlInput").value,
        modelName,
        autoRun: el("autoRunToggle").checked,
        autoFix: el("autoFixToggle").checked,
      }),
    });

    if (!res.ok) {
      const errData = await res.json();
      state.messages.splice(userMsgIdx, 1);
      assistantDiv.innerHTML = `<span style="color:#f87171;">${escapeHtml(errData.error || "Request failed")}</span>`;
      return;
    }

    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    let eventName = "message";

    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split("\n");
      buffer = lines.pop();

      for (const rawLine of lines) {
        const line = rawLine.trimEnd();
        if (line.startsWith("event:")) {
          eventName = line.slice(6).trim();
        } else if (line.startsWith("data:")) {
          const payload = JSON.parse(line.slice(5).trim());
          if (eventName === "meta") {
            const tb = el("thinkingModeBadge");
            if (tb) {
              if (payload.thinkingMode === "thinking") {
                tb.textContent = "Qwen3: Thinking";
                tb.classList.remove("hidden");
              } else if (payload.thinkingMode === "fast") {
                tb.textContent = "Qwen3: Fast (/no_think)";
                tb.classList.remove("hidden");
              } else {
                tb.classList.add("hidden");
              }
            }
          } else if (eventName === "token") {
            currentText += payload.token;
            assistantDiv.textContent = currentText;
            chat.scrollTop = chat.scrollHeight;
          } else if (eventName === "assistant_done") {
            renderAssistantContent(assistantDiv, payload.content, payload.codeBlocks || []);
            if (turnAssistantIdx === -1) {
              turnAssistantIdx = state.messages.length;
              state.messages.push({ role: "assistant", content: payload.content });
            } else {
              state.messages[turnAssistantIdx] = { role: "assistant", content: payload.content };
            }
          } else if (eventName === "execution") {
            el("codeEditor").value = payload.code;
            renderExecutionResult(payload.result);
            const execDiv = document.createElement("div");
            execDiv.className = `msg msg-exec ${payload.result.exitCode !== 0 ? "err" : ""}`;
            const hint = payload.result.exitCode !== 0 && (payload.result.stderr || "").includes("KeyError")
              ? " &bull; See Console for exact column names"
              : "";
            execDiv.innerHTML = `<strong>Sandbox Run #${payload.attempt}</strong> (exit ${payload.result.exitCode}, ${payload.result.durationMs}ms, ${(payload.result.charts || []).length} chart(s))${hint}`;
            chat.appendChild(execDiv);
            chat.scrollTop = chat.scrollHeight;
          } else if (eventName === "fix_start") {
            currentText = "";
            assistantDiv = document.createElement("div");
            assistantDiv.className = "msg msg-assistant";
            assistantDiv.textContent = `Auto-fixing traceback (attempt ${payload.attempt})...`;
            chat.appendChild(assistantDiv);
          } else if (eventName === "error") {
            assistantDiv.innerHTML = `<span style="color:#f87171;">${escapeHtml(payload.error)}</span>`;
          }
        }
      }
    }
  } catch (err) {
    if (err.name !== "AbortError") {
      assistantDiv.innerHTML = `<span style="color:#f87171;">${escapeHtml(err.message)}</span>`;
    }
  } finally {
    el("sendBtn").classList.remove("hidden");
    el("stopBtn").classList.add("hidden");
    state.abortController = null;
  }
}

function updateEngineSelectorVisibility() {
  const m = el("engineMode").value;
  el("llamaSelectorWrap").classList.toggle("hidden", m !== "llama_cpp");
  el("ollamaSelectorWrap").classList.toggle("hidden", m !== "ollama");
  el("customUrlWrap").classList.toggle("hidden", m !== "custom");
  refreshHealth();
}

function initEvents() {
  el("engineMode").addEventListener("change", updateEngineSelectorVisibility);
  el("ollamaSelect").addEventListener("change", refreshHealth);
  el("loadGgufBtn").addEventListener("click", () => loadLocalModel(el("ggufSelect").value));
  el("openModelHubBtn").addEventListener("click", async () => {
    await refreshModels();
    el("modelHubModal").classList.remove("hidden");
  });
  el("closeModelHubBtn").addEventListener("click", () => el("modelHubModal").classList.add("hidden"));
  el("cancelDlBtn").addEventListener("click", () => fetch("/api/models/download/cancel", { method: "POST" }));
  el("shutdownBtn").addEventListener("click", async () => {
    await fetch("/api/shutdown", { method: "POST" });
    document.body.innerHTML = '<div style="padding:40px;font-family:sans-serif;">PyPulse Analytics AI server stopped. You may close this window.</div>';
  });

  el("datasetUploadInput").addEventListener("change", (e) => {
    if (e.target.files[0]) uploadDatasetFile(e.target.files[0]);
  });

  const dz = el("datasetDropZone");
  dz.addEventListener("dragover", (e) => { e.preventDefault(); dz.classList.add("drag-over"); });
  dz.addEventListener("dragleave", () => dz.classList.remove("drag-over"));
  dz.addEventListener("drop", (e) => {
    e.preventDefault();
    dz.classList.remove("drag-over");
    if (e.dataTransfer.files[0]) uploadDatasetFile(e.dataTransfer.files[0]);
  });

  document.querySelectorAll(".starter-btn").forEach((b) => {
    b.addEventListener("click", () => {
      el("promptInput").value = b.dataset.prompt;
      sendMessage();
    });
  });

  el("sendBtn").addEventListener("click", sendMessage);
  el("stopBtn").addEventListener("click", () => state.abortController?.abort());
  const newChatBtn = el("newChatBtn");
  if (newChatBtn) {
    newChatBtn.addEventListener("click", () => {
      state.abortController?.abort();
      state.messages = [];
      el("chatMessages").innerHTML = '<div class="msg msg-system"><strong>New chat started.</strong> Conversation history cleared — select your dataset(s) on the left and enter a prompt.</div>';
    });
  }
  el("promptInput").addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) sendMessage();
  });

  el("runEditorBtn").addEventListener("click", () => runPythonCode(el("codeEditor").value));
  el("downloadPyBtn").addEventListener("click", () => {
    const blob = new Blob([el("codeEditor").value], { type: "text/x-python" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = "analytics_script.py";
    a.click();
  });

  document.querySelectorAll(".tab-btn").forEach((b) => {
    b.addEventListener("click", () => activateTab(b.dataset.tab));
  });
}

(async function boot() {
  initEvents();
  await refreshDatasets();
  await refreshModels();
  await refreshHealth();
  setInterval(() => {
    refreshHealth();
    if (!el("modelHubModal").classList.contains("hidden")) {
      refreshModels();
    }
  }, 2000);
})();
