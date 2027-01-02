(function () {
  const byId = (id) => document.getElementById(id);

  function esc(text) {
    return String(text ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;");
  }

  let touSlots = [];
  let drivePollTimer = null;

  function renderTouSlots() {
    const body = byId("touSlotsBody");
    if (!body) return;
    body.innerHTML = "";
    touSlots.forEach((slot, idx) => {
      const tr = document.createElement("tr");
      tr.innerHTML = `
        <td>
          <select class="input input-xs" data-slot-name="${idx}">
            <option value="Peak" ${slot.name === "Peak" ? "selected" : ""}>Peak</option>
            <option value="Normal" ${slot.name === "Normal" ? "selected" : ""}>Normal</option>
            <option value="Off-Peak" ${slot.name === "Off-Peak" ? "selected" : ""}>Off-Peak</option>
          </select>
        </td>
        <td><input class="input input-xs" type="time" data-slot-start="${idx}" value="${esc(slot.start)}" /></td>
        <td><input class="input input-xs" type="time" data-slot-end="${idx}" value="${esc(slot.end)}" /></td>
        <td><button class="btn btn-xs btn-ghost" data-slot-del="${idx}">&times;</button></td>
      `;
      body.appendChild(tr);
    });
    body.querySelectorAll("[data-slot-name]").forEach((s) =>
      s.addEventListener("change", () => { touSlots[Number(s.dataset.slotName)].name = s.value; })
    );
    body.querySelectorAll("[data-slot-start]").forEach((s) =>
      s.addEventListener("change", () => { touSlots[Number(s.dataset.slotStart)].start = s.value; })
    );
    body.querySelectorAll("[data-slot-end]").forEach((s) =>
      s.addEventListener("change", () => { touSlots[Number(s.dataset.slotEnd)].end = s.value; })
    );
    body.querySelectorAll("[data-slot-del]").forEach((b) =>
      b.addEventListener("click", () => {
        if (touSlots.length <= 1) return;
        touSlots.splice(Number(b.dataset.slotDel), 1);
        renderTouSlots();
      })
    );
  }

  async function loadTouConfig() {
    try {
      const res = await fetch("/api/tou/config");
      const cfg = await res.json();
      touSlots = Array.isArray(cfg.slots) && cfg.slots.length ? cfg.slots : [
        { name: "Peak", start: "06:00", end: "10:00" },
        { name: "Normal", start: "10:00", end: "18:00" },
        { name: "Peak", start: "18:00", end: "22:00" },
        { name: "Off-Peak", start: "22:00", end: "06:00" },
      ];
      renderTouSlots();
    } catch (err) {
      console.error("TOU config load failed:", err);
    }
  }

  async function populateDatasetPickers() {
    const res = await fetch("/api/datasets");
    const data = await res.json();
    const list = data.datasets || [];
    const dsSel = byId("touDatasetSelect");
    const fmSel = byId("touMasterSelect");
    if (!dsSel || !fmSel) return;
    dsSel.innerHTML = "";
    fmSel.innerHTML = '<option value="">(None — MF = 1.0)</option>';
    for (const d of list) {
      const o1 = document.createElement("option");
      o1.value = d.name;
      o1.textContent = d.name;
      if (typeof state !== "undefined" && state.selectedDatasets && state.selectedDatasets.has(d.name)) {
        o1.selected = true;
      }
      dsSel.appendChild(o1);

      const o2 = document.createElement("option");
      o2.value = d.name;
      o2.textContent = d.name;
      if (d.name.toLowerCase().includes("feeder master")) {
        o2.selected = true;
      }
      fmSel.appendChild(o2);
    }
  }

  function renderReportIntoUI(report, targetSummaryEl) {
    if (!report || !report.ok) {
      if (targetSummaryEl) {
        targetSummaryEl.innerHTML = `<div style="color:#f87171;">${esc(report?.error || "Report failed")}</div>`;
      }
      return;
    }
    const fm = report.feederMaster || {};
    const k = report.kpis || {};
    const modeLabel = report.usePrimary ? "Primary (× Mf)" : "Secondary Raw";
    const alertsHtml = (report.alerts || []).map((a) => {
      const col = a.severity === "critical" ? "#f87171" : (a.severity === "warning" ? "#fbbf24" : "#93c5fd");
      return `<div style="color:${col};font-size:12px;margin-top:3px;">[${esc(a.severity.toUpperCase())}] ${esc(a.message)}</div>`;
    }).join("");
    const touRows = (report.touSummary || []).map((t) =>
      `<tr><td>${esc(t.slot)}</td><td>${t.intervals}</td><td>${t.kwh}</td><td>${t.kwhSharePercent}%</td><td>${t.avgKw ?? "-"}</td><td>${t.maxKw ?? "-"}</td><td>${t.avgPf ?? "-"}</td></tr>`
    ).join("");
    const links = [];
    if (report.xlsxUrl) links.push(`<a class="btn btn-primary btn-xs" href="${esc(report.xlsxUrl)}" download>Download Excel (.xlsx)</a>`);
    if (report.jsonUrl) links.push(`<a class="btn btn-secondary btn-xs" href="${esc(report.jsonUrl)}" download>Download JSON</a>`);

    const summaryHtml = `
      <div class="report-card">
        <div class="row-between" style="flex-wrap:wrap;gap:6px;">
          <div>
            <strong>Feeder ${esc(report.feederCode || "-")}</strong> ${fm.feederName ? `— ${esc(fm.feederName)}` : ""}
            <div class="muted-note">MSN: ${esc(report.msn || "-")} &bull; SS: ${esc(fm.substationName || "-")} &bull; ${esc(modeLabel)} &bull; MF=${report.scaling?.mf ?? 1}</div>
          </div>
          <div class="row-gap">${links.join("")}</div>
        </div>
        <div class="kpi-grid">
          <div class="kpi-box"><span>Total kWh</span><strong>${k.totalKwh ?? "-"}</strong></div>
          <div class="kpi-box"><span>Avg kW</span><strong>${k.avgKw ?? "-"}</strong></div>
          <div class="kpi-box"><span>Peak MD (kW)</span><strong>${k.peakKw ?? "-"}</strong></div>
          <div class="kpi-box"><span>Load Factor</span><strong>${k.loadFactorPercent ?? "-"}%</strong></div>
          <div class="kpi-box"><span>Avg PF</span><strong>${k.avgPowerFactor ?? "-"}</strong></div>
          <div class="kpi-box"><span>Coverage</span><strong>${k.coveragePercent ?? "-"}%</strong></div>
        </div>
        <table class="mini-table">
          <thead><tr><th>Slot</th><th>Int.</th><th>kWh</th><th>Share</th><th>Avg kW</th><th>Max kW</th><th>PF</th></tr></thead>
          <tbody>${touRows}</tbody>
        </table>
        ${alertsHtml ? `<div style="margin-top:6px;">${alertsHtml}</div>` : ""}
      </div>
    `;
    if (targetSummaryEl) targetSummaryEl.innerHTML = summaryHtml;

    // Load editable code into sandbox editor & render charts + console summary
    if (report.sandboxCode && byId("codeEditor")) {
      byId("codeEditor").value = report.sandboxCode;
    }
    if (typeof renderExecutionResult === "function") {
      renderExecutionResult({
        exitCode: 0,
        durationMs: 0,
        stdout: [
          `=== Feeder Load Profile & TOU Report ===`,
          `Feeder: ${report.feederCode || "-"} (${fm.feederName || "-"}) | MSN: ${report.msn || "-"}`,
          `Scaling: ${modeLabel} | MF=${report.scaling?.mf ?? 1}, i-mf=${report.scaling?.iMf ?? 1}, v-mf=${report.scaling?.vMf ?? 1}`,
          `Range: ${report.dateRange?.start || ""} to ${report.dateRange?.end || ""} (${report.intervalMinutes} min, ${report.readingMode})`,
          `Total kWh=${k.totalKwh}, Total kVAh=${k.totalKvah}, Avg kW=${k.avgKw}, Peak MD=${k.peakKw} kW (${k.peakKwTime}), LF=${k.loadFactorPercent}%, PF=${k.avgPowerFactor}`,
          report.xlsxUrl ? `Excel: ${report.xlsxUrl}` : "",
          report.jsonUrl ? `JSON : ${report.jsonUrl}` : "",
        ].filter(Boolean).join("\n"),
        stderr: "",
        charts: report.chartUrls || [],
      });
    }
    if (typeof refreshDatasets === "function") refreshDatasets();
  }

  async function refreshDriveStatus() {
    try {
      const res = await fetch("/api/drive/status");
      if (!res.ok) return;
      const d = await res.json();
      const badge = byId("driveAuthBadge");
      const statusText = byId("driveAuthStatusText");
      const signInBtn = byId("driveSignInBtn");
      const signOutBtn = byId("driveSignOutBtn");
      const syncBtn = byId("driveSyncMasterBtn");
      const runBtn = byId("driveRunReportBtn");

      if (byId("driveClientId") && !byId("driveClientId").dataset.touched) {
        byId("driveClientId").value = d.config?.clientId || "";
      }
      if (byId("driveFolderId") && !byId("driveFolderId").dataset.touched) {
        byId("driveFolderId").value = d.config?.folderId || "1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj";
      }
      if (byId("driveSecretHint")) {
        byId("driveSecretHint").textContent = d.config?.hasClientSecret ? "(saved — leave blank to keep)" : "(optional)";
      }
      if (d.signedIn) {
        if (badge) { badge.textContent = "Connected"; badge.style.color = "#4ade80"; }
        if (statusText) statusText.textContent = `Signed in as ${d.email || d.displayName || "Google account"}`;
        if (signInBtn) signInBtn.classList.add("hidden");
        if (signOutBtn) signOutBtn.classList.remove("hidden");
        if (syncBtn) syncBtn.disabled = false;
        if (runBtn) runBtn.disabled = false;
      } else if (d.authPending) {
        if (badge) { badge.textContent = "Waiting..."; badge.style.color = "#fbbf24"; }
        if (statusText) {
          statusText.innerHTML = d.authUrl
            ? `Complete sign-in in your browser. <a href="${esc(d.authUrl)}" target="_blank" style="color:#60a5fa;">Open link manually</a>`
            : "Waiting for Google sign-in in browser...";
        }
        if (signInBtn) signInBtn.classList.remove("hidden");
        if (signOutBtn) signOutBtn.classList.add("hidden");
        if (syncBtn) syncBtn.disabled = true;
        if (runBtn) runBtn.disabled = true;
      } else {
        if (badge) { badge.textContent = "Signed out"; badge.style.color = ""; }
        if (statusText) statusText.textContent = d.authError ? `Error: ${d.authError}` : "Configure Desktop OAuth Client ID and sign in to access Drive.";
        if (signInBtn) signInBtn.classList.remove("hidden");
        if (signOutBtn) signOutBtn.classList.add("hidden");
        if (syncBtn) syncBtn.disabled = true;
        if (runBtn) runBtn.disabled = true;
      }

      const mm = d.masterMeta;
      if (byId("driveMasterInfo")) {
        byId("driveMasterInfo").textContent = mm
          ? `Indexed: ${mm.totalFeeders} feeders (${mm.officeName || "Circle"}) • ${mm.sourceFile} • ${mm.reportDownloadDateTime || mm.syncedAt}`
          : "No Feeder Master index cached yet. Click 'Sync Feeder Master' after signing in.";
      }
    } catch (err) {
      console.error("Drive status error:", err);
    }
  }

  async function searchMasterIndex(q) {
    const resBox = byId("driveSearchMatches");
    if (!resBox) return;
    try {
      const res = await fetch(`/api/drive/search-master?q=${encodeURIComponent(q)}`);
      const data = await res.json();
      const matches = data.matches || [];
      if (!data.hasIndex) {
        resBox.innerHTML = '<div class="muted-note">Sync Feeder Master first for instant Feeder Code autocomplete.</div>';
        return;
      }
      if (!matches.length) {
        resBox.innerHTML = '<div class="muted-note">No local Feeder Master match (Drive search will still check MSN directly).</div>';
        return;
      }
      resBox.innerHTML = matches.slice(0, 8).map((m) => `
        <button class="match-row" data-pick-query="${esc(m.feederCode || m.msn)}">
          <strong>${esc(m.feederCode || "-")}</strong> &bull; ${esc(m.msn || "-")} — ${esc(m.feederName || "")}
          <span class="muted-note">(${esc(m.substationName || "")}, MF=${m.mf})</span>
        </button>
      `).join("");
      resBox.querySelectorAll("[data-pick-query]").forEach((b) =>
        b.addEventListener("click", () => {
          byId("driveQueryInput").value = b.dataset.pickQuery;
        })
      );
    } catch (err) {
      console.error(err);
    }
  }

  async function refreshHotPatchToast() {
    try {
      const res = await fetch("/api/hotpatch/status");
      if (!res.ok) return;
      const st = await res.json();
      const toast = byId("hotpatchToast");
      if (!toast) return;
      if (st.reloadRequired) {
        byId("hotpatchToastMsg").textContent = st.message || `Hot-patch #${st.stagedPatchVersion} ready.`;
        toast.classList.remove("hidden");
      } else {
        toast.classList.add("hidden");
      }
      if (byId("hotpatchVerInfo")) {
        byId("hotpatchVerInfo").textContent = st.appliedPatchVersion > 0
          ? `Hot-patch #${st.appliedPatchVersion} active (${st.state})`
          : `Baseline embedded (${st.state})`;
      }
    } catch (err) {
      console.error("Hotpatch status error:", err);
    }
  }

  function initUtilityUI() {
    // TOU Modal
    const openTou = byId("openTouBtn");
    if (openTou) {
      openTou.addEventListener("click", async () => {
        await loadTouConfig();
        await populateDatasetPickers();
        byId("touModal").classList.remove("hidden");
      });
    }
    byId("closeTouBtn")?.addEventListener("click", () => byId("touModal").classList.add("hidden"));
    byId("addTouSlotBtn")?.addEventListener("click", () => {
      touSlots.push({ name: "Normal", start: "10:00", end: "18:00" });
      renderTouSlots();
    });
    byId("resetTouSlotsBtn")?.addEventListener("click", () => {
      touSlots = [
        { name: "Peak", start: "06:00", end: "10:00" },
        { name: "Normal", start: "10:00", end: "18:00" },
        { name: "Peak", start: "18:00", end: "22:00" },
        { name: "Off-Peak", start: "22:00", end: "06:00" },
      ];
      renderTouSlots();
    });
    byId("saveTouCfgBtn")?.addEventListener("click", async () => {
      const res = await fetch("/api/tou/config", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ slots: touSlots }),
      });
      byId("touCfgSaved").textContent = res.ok ? "Saved Indian TOD slots" : "Save error";
      setTimeout(() => { if (byId("touCfgSaved")) byId("touCfgSaved").textContent = ""; }, 2000);
    });
    byId("runTouReportBtn")?.addEventListener("click", async () => {
      const ds = byId("touDatasetSelect")?.value;
      const outEl = byId("touReportSummary");
      if (!ds) { outEl.textContent = "Select a dataset first."; return; }
      outEl.innerHTML = '<div class="muted-note">Computing Load Profile & TOU report...</div>';
      const payload = {
        files: [ds],
        masterFile: byId("touMasterSelect")?.value || "",
        msn: byId("touMsnFilter")?.value.trim() || "",
        feederCode: byId("touFeederFilter")?.value.trim() || "",
        dateFrom: byId("touDateFrom")?.value || "",
        dateTo: byId("touDateTo")?.value || "",
        usePrimary: Boolean(byId("touUsePrimary")?.checked),
        includeSecondary: Boolean(byId("touIncludeSecondary")?.checked),
        touSlots,
      };
      const res = await fetch("/api/tou/report", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      const data = await res.json();
      renderReportIntoUI(data, outEl);
    });

    // Google Drive Modal
    const openDrive = byId("openDriveBtn");
    if (openDrive) {
      openDrive.addEventListener("click", async () => {
        await refreshDriveStatus();
        byId("driveModal").classList.remove("hidden");
        if (!drivePollTimer) {
          drivePollTimer = setInterval(refreshDriveStatus, 2500);
        }
      });
    }
    byId("closeDriveBtn")?.addEventListener("click", () => {
      byId("driveModal").classList.add("hidden");
      if (drivePollTimer) { clearInterval(drivePollTimer); drivePollTimer = null; }
    });
    byId("driveClientId")?.addEventListener("input", (e) => { e.target.dataset.touched = "1"; });
    byId("driveFolderId")?.addEventListener("input", (e) => { e.target.dataset.touched = "1"; });
    byId("driveSaveCfgBtn")?.addEventListener("click", async () => {
      const secretVal = byId("driveClientSecret")?.value || "";
      const res = await fetch("/api/drive/config", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          clientId: byId("driveClientId")?.value.trim() || "",
          clientSecret: secretVal,
          keepSecret: secretVal === "",
          folderId: byId("driveFolderId")?.value.trim() || "",
        }),
      });
      byId("driveCfgSaved").textContent = res.ok ? "Saved" : "Error";
      if (byId("driveClientSecret")) byId("driveClientSecret").value = "";
      await refreshDriveStatus();
      setTimeout(() => { if (byId("driveCfgSaved")) byId("driveCfgSaved").textContent = ""; }, 2000);
    });
    byId("driveSignInBtn")?.addEventListener("click", async () => {
      const res = await fetch("/api/drive/auth/start", { method: "POST" });
      const data = await res.json();
      if (!res.ok) alert(data.error || "Could not start Google sign-in");
      await refreshDriveStatus();
    });
    byId("driveSignOutBtn")?.addEventListener("click", async () => {
      await fetch("/api/drive/auth/logout", { method: "POST" });
      await refreshDriveStatus();
    });
    byId("driveSyncMasterBtn")?.addEventListener("click", async () => {
      byId("driveMasterInfo").textContent = "Downloading & indexing Feeder Master from Drive...";
      const res = await fetch("/api/drive/sync-master", { method: "POST" });
      const data = await res.json();
      if (!res.ok) {
        byId("driveMasterInfo").textContent = `Sync failed: ${data.error || "Unknown error"}`;
        return;
      }
      await refreshDriveStatus();
      await searchMasterIndex(byId("driveQueryInput")?.value || "");
    });
    byId("driveQueryInput")?.addEventListener("input", (e) => searchMasterIndex(e.target.value));
    byId("driveRunReportBtn")?.addEventListener("click", async () => {
      const q = byId("driveQueryInput")?.value.trim();
      const outEl = byId("driveReportSummary");
      if (!q) { outEl.textContent = "Enter an MSN or Feeder Code."; return; }
      outEl.innerHTML = '<div class="muted-note">Searching Drive, downloading matching .xlsx file(s), and generating report...</div>';
      const res = await fetch("/api/drive/report", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          query: q,
          dateFrom: byId("driveDateFrom")?.value || "",
          dateTo: byId("driveDateTo")?.value || "",
          usePrimary: Boolean(byId("driveUsePrimary")?.checked),
          includeSecondary: Boolean(byId("driveIncludeSecondary")?.checked),
          touSlots,
        }),
      });
      const data = await res.json();
      renderReportIntoUI(data, outEl);
    });

    // Hot-patch toast
    byId("hotpatchReloadBtn")?.addEventListener("click", async () => {
      const res = await fetch("/api/hotpatch/apply", { method: "POST" });
      if (res.ok) {
        window.location.reload();
      } else {
        const d = await res.json().catch(() => ({}));
        alert(d.error || "Hot-patch apply failed");
      }
    });
    byId("hotpatchDismissBtn")?.addEventListener("click", () => {
      byId("hotpatchToast")?.classList.add("hidden");
    });
    byId("hotpatchRollbackBtn")?.addEventListener("click", async () => {
      await fetch("/api/hotpatch/rollback", { method: "POST" });
      window.location.reload();
    });

    loadTouConfig();
    refreshHotPatchToast();
    setInterval(refreshHotPatchToast, 5000);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initUtilityUI);
  } else {
    initUtilityUI();
  }
})();
