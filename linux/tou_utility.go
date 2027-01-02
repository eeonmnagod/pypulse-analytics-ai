package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type TOUSlot struct {
	Name  string `json:"name"`
	Start string `json:"start"`
	End   string `json:"end"`
}

type TOUConfig struct {
	Slots []TOUSlot `json:"slots"`
}

func defaultTOUSlots() []TOUSlot {
	return []TOUSlot{
		{Name: "Peak", Start: "06:00", End: "10:00"},
		{Name: "Normal", Start: "10:00", End: "18:00"},
		{Name: "Peak", Start: "18:00", End: "22:00"},
		{Name: "Off-Peak", Start: "22:00", End: "06:00"},
	}
}

func (s *AppServer) touConfigPath() string {
	return filepath.Join(s.stateDir(), "tou_config.json")
}

func (s *AppServer) loadTOUConfig() TOUConfig {
	cfg := TOUConfig{Slots: defaultTOUSlots()}
	if b, err := os.ReadFile(s.touConfigPath()); err == nil {
		var loaded TOUConfig
		if json.Unmarshal(b, &loaded) == nil && len(loaded.Slots) > 0 {
			cfg = loaded
		}
	}
	return cfg
}

func (s *AppServer) saveTOUConfig(cfg TOUConfig) error {
	if len(cfg.Slots) == 0 {
		cfg.Slots = defaultTOUSlots()
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.touConfigPath(), b, 0o644)
}

func (s *AppServer) handleTOUConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.loadTOUConfig())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET or POST required"})
		return
	}
	var req TOUConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.saveTOUConfig(req); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": s.loadTOUConfig()})
}

func buildSandboxTOUScript(fileNames []string, masterName, msn, feederCode, dateFrom, dateTo string, usePrimary, includeSecondary bool, slots []TOUSlot) string {
	filesJSON, _ := json.Marshal(fileNames)
	slotsJSON, _ := json.MarshalIndent(slots, "", "  ")
	fmExpr := "None"
	if masterName != "" {
		b, _ := json.Marshal(masterName)
		fmExpr = string(b)
	}
	msnJSON, _ := json.Marshal(msn)
	fcJSON, _ := json.Marshal(feederCode)
	dfJSON, _ := json.Marshal(dateFrom)
	dtJSON, _ := json.Marshal(dateTo)
	if msn == "" {
		msnJSON = []byte("None")
	}
	if feederCode == "" {
		fcJSON = []byte("None")
	}
	if dateFrom == "" {
		dfJSON = []byte("None")
	}
	if dateTo == "" {
		dtJSON = []byte("None")
	}
	up := "True"
	if !usePrimary {
		up = "False"
	}
	inc := "False"
	if includeSecondary {
		inc = "True"
	}
	return fmt.Sprintf(`import json
from utility_analytics import analyze_load_survey

FILES = %s
FEEDER_MASTER = %s
TOU_SLOTS = %s

report = analyze_load_survey(
    file_paths=FILES,
    feeder_master_path=FEEDER_MASTER,
    msn=%s,
    feeder_code=%s,
    date_from=%s,
    date_to=%s,
    tou_slots=TOU_SLOTS,
    use_primary=%s,
    include_secondary=%s,
    output_dir=OUTPUT_DIR,
)

print("=== Feeder Load Profile & TOU Report ===")
print(f"Feeder: {report['feederCode']} | MSN: {report['msn']} | Interval: {report['intervalMinutes']} min ({report['readingMode']})")
print("KPIs:", json.dumps(report["kpis"], indent=2))
print("\nTOU Breakdown:")
for s in report["touSummary"]:
    print(f"  {s['slot']:<9} kWh={s['kwh']:>10.2f} ({s['kwhSharePercent']:>5.1f}%%) | Avg kW={s['avgKw']} | Max kW={s['maxKw']} | PF={s['avgPf']}")
print("\nAlerts:")
for a in report["alerts"]:
    print(f"  [{a['severity'].upper()}] {a['message']}")
print("\nSaved Excel:", report["xlsxPath"])
print("Saved JSON :", report["jsonPath"])
`, string(filesJSON), fmExpr, string(slotsJSON), string(msnJSON), string(fcJSON), string(dfJSON), string(dtJSON), up, inc)
}

func (s *AppServer) runTOUReport(
	ctx context.Context,
	filePaths []string,
	masterPath string,
	msn string,
	feederCode string,
	dateFrom string,
	dateTo string,
	slots []TOUSlot,
	usePrimary bool,
	includeSecondary bool,
	colOverrides map[string]string,
	workspaceDisplayNames []string,
) (map[string]any, error) {
	if s.pythonBin == "" {
		return nil, errors.New("python runtime not found")
	}
	if len(filePaths) == 0 {
		return nil, errors.New("select at least one dataset file")
	}
	if len(slots) == 0 {
		slots = s.loadTOUConfig().Slots
	}

	runID := "tou_" + randomID()
	runOutDir := filepath.Join(s.outputsDir, runID)
	if err := os.MkdirAll(runOutDir, 0o755); err != nil {
		return nil, err
	}
	tmpCfg := filepath.Join(runOutDir, "tou_slots.json")
	cfgBytes, _ := json.Marshal(TOUConfig{Slots: slots})
	_ = os.WriteFile(tmpCfg, cfgBytes, 0o644)

	args := []string{s.activeUtilityAnalyticsPath(), "tou-report", "--files"}
	args = append(args, filePaths...)
	args = append(args, "--tou-config", tmpCfg, "--output-dir", runOutDir)
	if masterPath != "" {
		args = append(args, "--master", masterPath)
	}
	if strings.TrimSpace(msn) != "" {
		args = append(args, "--msn", strings.TrimSpace(msn))
	}
	if strings.TrimSpace(feederCode) != "" {
		args = append(args, "--feeder-code", strings.TrimSpace(feederCode))
	}
	if strings.TrimSpace(dateFrom) != "" {
		args = append(args, "--date-from", strings.TrimSpace(dateFrom))
	}
	if strings.TrimSpace(dateTo) != "" {
		args = append(args, "--date-to", strings.TrimSpace(dateTo))
	}
	if !usePrimary {
		args = append(args, "--secondary-only")
	}
	if includeSecondary {
		args = append(args, "--include-secondary")
	}
	if len(colOverrides) > 0 {
		b, _ := json.Marshal(colOverrides)
		args = append(args, "--col-overrides", string(b))
	}

	cmd := exec.CommandContext(ctx, s.pythonBin, args...)
	configureHiddenCmd(cmd)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}

	var report map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &report); err != nil {
		return nil, fmt.Errorf("invalid TOU report output: %w", err)
	}

	toURL := func(p string) string {
		if p == "" {
			return ""
		}
		return "/outputs/" + runID + "/" + filepath.Base(p)
	}
	if xp, ok := report["xlsxPath"].(string); ok && xp != "" {
		report["xlsxUrl"] = toURL(xp)
	}
	if jp, ok := report["jsonPath"].(string); ok && jp != "" {
		report["jsonUrl"] = toURL(jp)
	}
	if rawCharts, ok := report["charts"].([]any); ok {
		var urls []string
		for _, c := range rawCharts {
			if cs, ok := c.(string); ok && cs != "" {
				urls = append(urls, toURL(cs))
			}
		}
		report["chartUrls"] = urls
	}
	displayNames := workspaceDisplayNames
	if len(displayNames) == 0 {
		for _, p := range filePaths {
			displayNames = append(displayNames, filepath.Base(p))
		}
	}
	masterName := ""
	if masterPath != "" {
		masterName = filepath.Base(masterPath)
	}
	report["runId"] = runID
	report["sandboxCode"] = buildSandboxTOUScript(displayNames, masterName, msn, feederCode, dateFrom, dateTo, usePrimary, includeSecondary, slots)
	return report, nil
}

func (s *AppServer) handleTOUReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Files            []string          `json:"files"`
		MasterFile       string            `json:"masterFile"`
		MSN              string            `json:"msn"`
		FeederCode       string            `json:"feederCode"`
		DateFrom         string            `json:"dateFrom"`
		DateTo           string            `json:"dateTo"`
		UsePrimary       *bool             `json:"usePrimary"`
		IncludeSecondary bool              `json:"includeSecondary"`
		TOUSlots         []TOUSlot         `json:"touSlots"`
		ColOverrides     map[string]string `json:"colOverrides"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var filePaths []string
	var displayNames []string
	for _, fn := range req.Files {
		clean, err := sanitizeFileName(fn)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		p := filepath.Join(s.workspaceDir, clean)
		if _, err := os.Stat(p); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "dataset not found: " + clean})
			return
		}
		filePaths = append(filePaths, p)
		displayNames = append(displayNames, clean)
	}
	masterPath := ""
	if strings.TrimSpace(req.MasterFile) != "" {
		cleanM, err := sanitizeFileName(req.MasterFile)
		if err == nil {
			mp := filepath.Join(s.workspaceDir, cleanM)
			if _, stErr := os.Stat(mp); stErr == nil {
				masterPath = mp
			}
		}
	}
	usePrimary := true
	if req.UsePrimary != nil {
		usePrimary = *req.UsePrimary
	}
	report, err := s.runTOUReport(r.Context(), filePaths, masterPath, req.MSN, req.FeederCode, req.DateFrom, req.DateTo, req.TOUSlots, usePrimary, req.IncludeSecondary, req.ColOverrides, displayNames)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}
