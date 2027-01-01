(function () {
  const byId = (id) => document.getElementById(id);

  function fmtSize(n) {
    if (!n) return "0 B";
    const units = ["B", "KB", "MB", "GB"];
    let i = 0;
    let v = n;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
  }

  let otaConfigLoaded = false;

  function renderOTA(status, config) {
    if (!status) return;
    const badge = byId("otaBadge");
    if (badge) {
      const hasUpdate = status.state === "available" || status.state === "ready" || status.state === "downloading";
      badge.classList.toggle("hidden", !hasUpdate);
      badge.textContent = status.state === "ready" ? "Ready" : (status.latest ? `v${status.latest.version}` : "New");
    }

    byId("otaCurVer").textContent = `v${status.currentVersion || "1.1.0"}`;
    byId("otaInstallMode").textContent = status.installMode || status.platformKey || "-";
    byId("otaStateBadge").textContent = status.state || "idle";

    const msgEl = byId("otaStatusMsg");
    if (status.error) {
      msgEl.style.color = "#f87171";
      msgEl.textContent = status.error;
    } else {
      msgEl.style.color = "";
      msgEl.textContent = status.message || "Ready to check GitHub for updates.";
    }

    byId("otaLastChecked").textContent = status.lastChecked ? `Last checked: ${status.lastChecked}` : "";

    const notesWrap = byId("otaNotesWrap");
    if (status.latest && status.latest.notes) {
      byId("otaNotesText").textContent = `v${status.latest.version}: ${status.latest.notes}`;
      notesWrap.classList.remove("hidden");
    } else {
      notesWrap.classList.add("hidden");
    }

    const manualWrap = byId("otaManualWrap");
    if (status.manualCommand) {
      byId("otaManualCmd").textContent = status.manualCommand;
      manualWrap.classList.remove("hidden");
    } else {
      manualWrap.classList.add("hidden");
    }

    const progWrap = byId("otaProgressWrap");
    if (status.state === "downloading") {
      progWrap.classList.remove("hidden");
      byId("otaDlTitle").textContent = `Downloading ${status.latest ? status.latest.fileName : "update"}...`;
      byId("otaDlBar").style.width = `${status.percent || 0}%`;
      byId("otaDlStats").textContent = `${status.percent || 0}% (${fmtSize(status.downloadedBytes)} / ${fmtSize(status.totalBytes)})`;
    } else {
      progWrap.classList.add("hidden");
    }

    byId("otaDownloadBtn").classList.toggle("hidden", status.state !== "available");
    byId("otaApplyBtn").classList.toggle("hidden", status.state !== "ready");
    byId("otaCheckBtn").disabled = status.state === "checking" || status.state === "downloading";

    if (config && !otaConfigLoaded) {
      byId("otaAutoCheck").checked = Boolean(config.autoCheck);
      byId("otaAutoDownload").checked = Boolean(config.autoDownload);
      byId("otaManifestUrl").value = config.manifestUrl || "";
      otaConfigLoaded = true;
    }
  }

  async function refreshOTAStatus() {
    try {
      const res = await fetch("/api/ota/status");
      if (!res.ok) return;
      const data = await res.json();
      renderOTA(data.status, data.config);
    } catch (err) {
      console.error("OTA status error:", err);
    }
  }

  function initOTA() {
    const openBtn = byId("openOtaBtn");
    if (!openBtn) return;

    openBtn.addEventListener("click", async () => {
      otaConfigLoaded = false;
      await refreshOTAStatus();
      byId("otaModal").classList.remove("hidden");
    });
    byId("closeOtaBtn").addEventListener("click", () => byId("otaModal").classList.add("hidden"));

    byId("otaCheckBtn").addEventListener("click", async () => {
      byId("otaStatusMsg").textContent = "Checking GitHub for updates...";
      const res = await fetch("/api/ota/check", { method: "POST" });
      const data = await res.json();
      renderOTA(data.status);
    });

    byId("otaDownloadBtn").addEventListener("click", async () => {
      await fetch("/api/ota/download", { method: "POST" });
      await refreshOTAStatus();
    });

    byId("otaCancelBtn").addEventListener("click", async () => {
      await fetch("/api/ota/cancel", { method: "POST" });
      await refreshOTAStatus();
    });

    byId("otaApplyBtn").addEventListener("click", async () => {
      const res = await fetch("/api/ota/apply", { method: "POST" });
      const data = await res.json();
      if (!res.ok) {
        alert(data.error || "Failed to apply update");
        return;
      }
      if (data.restarting) {
        document.body.innerHTML = `<div style="padding:40px;font-family:sans-serif;color:#e6edf3;background:#0d1117;min-height:100vh;"><h2>Updating PyPulse Analytics AI...</h2><p>${data.message || "Restarting shortly."}</p></div>`;
      } else {
        await refreshOTAStatus();
      }
    });

    byId("otaSaveCfgBtn").addEventListener("click", async () => {
      const payload = {
        autoCheck: byId("otaAutoCheck").checked,
        autoDownload: byId("otaAutoDownload").checked,
        manifestUrl: byId("otaManifestUrl").value.trim(),
      };
      const res = await fetch("/api/ota/config", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      byId("otaCfgSaved").textContent = res.ok ? "Saved" : "Error saving";
      setTimeout(() => { byId("otaCfgSaved").textContent = ""; }, 2000);
    });

    refreshOTAStatus();
    setInterval(() => {
      refreshOTAStatus();
    }, 3000);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initOTA);
  } else {
    initOTA();
  }
})();
