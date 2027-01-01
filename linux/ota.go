package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	AppVersion            = "1.1.0"
	AppVersionCode        = 2
	DefaultOTAManifestURL = "https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/manifest.json"
	DefaultOTAAPIFallback = "https://api.github.com/repos/eeonmnagod/pypulse-analytics-ai/contents/ota/manifest.json?ref=releases"
)

type OTAPlatformAsset struct {
	Version     string `json:"version"`
	VersionCode int    `json:"versionCode"`
	FileName    string `json:"fileName"`
	URL         string `json:"url"`
	SizeBytes   int64  `json:"sizeBytes"`
	SHA256      string `json:"sha256"`
	Notes       string `json:"notes"`
}

type OTAManifest struct {
	SchemaVersion int                         `json:"schemaVersion"`
	Channel       string                      `json:"channel"`
	UpdatedAt     string                      `json:"updatedAt"`
	Platforms     map[string]OTAPlatformAsset `json:"platforms"`
}

type OTAConfig struct {
	AutoCheck    bool   `json:"autoCheck"`
	AutoDownload bool   `json:"autoDownload"`
	ManifestURL  string `json:"manifestUrl"`
}

type OTAStatus struct {
	State              string            `json:"state"` // idle, checking, up_to_date, available, downloading, ready, applying, error
	PlatformKey        string            `json:"platformKey"`
	InstallMode        string            `json:"installMode"`
	CurrentVersion     string            `json:"currentVersion"`
	CurrentVersionCode int               `json:"currentVersionCode"`
	Latest             *OTAPlatformAsset `json:"latest,omitempty"`
	DownloadedBytes    int64             `json:"downloadedBytes"`
	TotalBytes         int64             `json:"totalBytes"`
	Percent            int               `json:"percent"`
	VerifiedPath       string            `json:"verifiedPath,omitempty"`
	LastChecked        string            `json:"lastChecked,omitempty"`
	ManualCommand      string            `json:"manualCommand,omitempty"`
	Message            string            `json:"message,omitempty"`
	Error              string            `json:"error,omitempty"`
}

func defaultOTAConfig() OTAConfig {
	return OTAConfig{
		AutoCheck:    true,
		AutoDownload: false,
		ManifestURL:  DefaultOTAManifestURL,
	}
}

func detectLinuxInstallMode(installDir string) (platformKey string, mode string) {
	if strings.HasPrefix(installDir, "/opt/pypulse-analytics-ai") || !isDirWritable(installDir) {
		return "linux_deb", "debian_deb"
	}
	return "linux_tar", "portable_tar"
}

func (s *AppServer) otaConfigPath() string {
	return filepath.Join(s.dataDir, "ota_config.json")
}

func (s *AppServer) otaUpdatesDir() string {
	return filepath.Join(s.dataDir, "updates")
}

func (s *AppServer) initOTA() {
	cfg := defaultOTAConfig()
	if data, err := os.ReadFile(s.otaConfigPath()); err == nil {
		_ = json.Unmarshal(data, &cfg)
		if strings.TrimSpace(cfg.ManifestURL) == "" {
			cfg.ManifestURL = DefaultOTAManifestURL
		}
	}
	platKey, mode := detectLinuxInstallMode(s.installDir)
	s.mu.Lock()
	s.otaConfig = cfg
	s.otaStatus = OTAStatus{
		State:              "idle",
		PlatformKey:        platKey,
		InstallMode:        mode,
		CurrentVersion:     AppVersion,
		CurrentVersionCode: AppVersionCode,
	}
	s.mu.Unlock()
}

func (s *AppServer) saveOTAConfigLocked() error {
	b, err := json.MarshalIndent(s.otaConfig, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.otaConfigPath(), b, 0o644)
}

func fetchOTAManifest(ctx context.Context, manifestURL string) (*OTAManifest, error) {
	urlWithBust := manifestURL
	sep := "?"
	if strings.Contains(urlWithBust, "?") {
		sep = "&"
	}
	urlWithBust = fmt.Sprintf("%s%st=%d", urlWithBust, sep, time.Now().Unix())

	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlWithBust, nil)
	if err == nil {
		req.Header.Set("Cache-Control", "no-cache")
		req.Header.Set("User-Agent", "PyPulseAnalyticsAI/"+AppVersion)
		if resp, doErr := client.Do(req); doErr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var m OTAManifest
				if decErr := json.NewDecoder(resp.Body).Decode(&m); decErr == nil && m.Platforms != nil {
					return &m, nil
				}
			}
		}
	}

	if manifestURL != DefaultOTAManifestURL {
		return nil, errors.New("failed to fetch OTA manifest from custom URL")
	}
	apiReq, err := http.NewRequestWithContext(ctx, http.MethodGet, DefaultOTAAPIFallback, nil)
	if err != nil {
		return nil, err
	}
	apiReq.Header.Set("Accept", "application/vnd.github+json")
	apiReq.Header.Set("User-Agent", "PyPulseAnalyticsAI/"+AppVersion)
	apiResp, err := client.Do(apiReq)
	if err != nil {
		return nil, fmt.Errorf("failed to reach GitHub OTA endpoint: %w", err)
	}
	defer apiResp.Body.Close()
	if apiResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub OTA API returned HTTP %d", apiResp.StatusCode)
	}
	var ghFile struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := json.NewDecoder(apiResp.Body).Decode(&ghFile); err != nil {
		return nil, err
	}
	cleaned := strings.ReplaceAll(ghFile.Content, "\n", "")
	rawBytes, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, err
	}
	var m OTAManifest
	if err := json.Unmarshal(rawBytes, &m); err != nil {
		return nil, err
	}
	if m.Platforms == nil {
		return nil, errors.New("invalid OTA manifest: missing platforms")
	}
	return &m, nil
}

func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s *AppServer) CheckForOTAUpdate(ctx context.Context) (*OTAStatus, error) {
	s.mu.Lock()
	manifestURL := s.otaConfig.ManifestURL
	if manifestURL == "" {
		manifestURL = DefaultOTAManifestURL
	}
	autoDownload := s.otaConfig.AutoDownload
	platKey := s.otaStatus.PlatformKey
	s.otaStatus.State = "checking"
	s.otaStatus.Error = ""
	s.otaStatus.Message = ""
	s.mu.Unlock()

	manifest, err := fetchOTAManifest(ctx, manifestURL)
	if err != nil {
		s.mu.Lock()
		s.otaStatus.State = "error"
		s.otaStatus.Error = err.Error()
		s.otaStatus.LastChecked = time.Now().UTC().Format(time.RFC3339)
		st := s.otaStatus
		s.mu.Unlock()
		return &st, err
	}

	asset, ok := manifest.Platforms[platKey]
	if !ok {
		err := fmt.Errorf("manifest has no entry for platform %q", platKey)
		s.mu.Lock()
		s.otaStatus.State = "error"
		s.otaStatus.Error = err.Error()
		s.otaStatus.LastChecked = time.Now().UTC().Format(time.RFC3339)
		st := s.otaStatus
		s.mu.Unlock()
		return &st, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	shouldAutoDL := false
	s.mu.Lock()
	s.otaStatus.LastChecked = now
	assetCopy := asset
	s.otaStatus.Latest = &assetCopy
	s.otaStatus.Error = ""
	if asset.VersionCode > AppVersionCode {
		s.otaStatus.State = "available"
		s.otaStatus.Message = fmt.Sprintf("Update v%s is available (current: v%s).", asset.Version, AppVersion)
		if autoDownload {
			shouldAutoDL = true
		}
	} else {
		s.otaStatus.State = "up_to_date"
		s.otaStatus.Message = fmt.Sprintf("You are running the latest version (v%s).", AppVersion)
	}
	st := s.otaStatus
	s.mu.Unlock()

	if shouldAutoDL {
		_ = s.startOTADownload()
	}
	return &st, nil
}

func (s *AppServer) startOTADownload() error {
	s.mu.Lock()
	if s.otaStatus.State == "downloading" {
		s.mu.Unlock()
		return errors.New("an OTA update download is already in progress")
	}
	if s.otaStatus.Latest == nil {
		s.mu.Unlock()
		return errors.New("check for updates first")
	}
	asset := *s.otaStatus.Latest
	ctx, cancel := context.WithCancel(context.Background())
	s.otaCancel = cancel
	s.otaStatus.State = "downloading"
	s.otaStatus.DownloadedBytes = 0
	s.otaStatus.TotalBytes = asset.SizeBytes
	s.otaStatus.Percent = 0
	s.otaStatus.Error = ""
	s.otaStatus.VerifiedPath = ""
	s.otaStatus.ManualCommand = ""
	s.mu.Unlock()

	go s.runOTADownload(ctx, asset)
	return nil
}

func (s *AppServer) runOTADownload(ctx context.Context, asset OTAPlatformAsset) {
	updatesDir := s.otaUpdatesDir()
	if err := os.MkdirAll(updatesDir, 0o755); err != nil {
		s.failOTA(err.Error())
		return
	}
	cleanName, err := sanitizeFileName(asset.FileName)
	if err != nil {
		s.failOTA(err.Error())
		return
	}
	finalPath := filepath.Join(updatesDir, cleanName)
	partPath := finalPath + ".part"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		s.failOTA(err.Error())
		return
	}
	req.Header.Set("User-Agent", "PyPulseAnalyticsAI/"+AppVersion)

	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		s.failOTA(err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		s.failOTA(fmt.Sprintf("OTA download failed with HTTP %d", resp.StatusCode))
		return
	}

	out, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		s.failOTA(err.Error())
		return
	}

	total := resp.ContentLength
	if total <= 0 {
		total = asset.SizeBytes
	}
	buf := make([]byte, 64*1024)
	var downloaded int64
	lastUpdate := time.Now()
	hasher := sha256.New()

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				out.Close()
				s.failOTA(wErr.Error())
				return
			}
			_, _ = hasher.Write(buf[:n])
			downloaded += int64(n)
			if time.Since(lastUpdate) > 150*time.Millisecond {
				pct := 0
				if total > 0 {
					pct = int((downloaded * 100) / total)
				}
				s.mu.Lock()
				s.otaStatus.DownloadedBytes = downloaded
				s.otaStatus.TotalBytes = total
				s.otaStatus.Percent = pct
				s.mu.Unlock()
				lastUpdate = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			out.Close()
			if errors.Is(ctx.Err(), context.Canceled) {
				s.mu.Lock()
				s.otaStatus.State = "available"
				s.otaStatus.Message = "Download cancelled."
				s.mu.Unlock()
			} else {
				s.failOTA(readErr.Error())
			}
			return
		}
	}
	out.Close()

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if asset.SHA256 != "" && !strings.EqualFold(gotSHA, strings.TrimSpace(asset.SHA256)) {
		_ = os.Remove(partPath)
		s.failOTA(fmt.Sprintf("SHA-256 mismatch: expected %s, got %s", asset.SHA256, gotSHA))
		return
	}

	if err := os.Rename(partPath, finalPath); err != nil {
		s.failOTA(err.Error())
		return
	}

	manualCmd := ""
	if s.otaStatus.PlatformKey == "linux_deb" {
		manualCmd = fmt.Sprintf("sudo dpkg -i %q", finalPath)
	}

	s.mu.Lock()
	s.otaStatus.State = "ready"
	s.otaStatus.DownloadedBytes = downloaded
	s.otaStatus.TotalBytes = downloaded
	s.otaStatus.Percent = 100
	s.otaStatus.VerifiedPath = finalPath
	s.otaStatus.ManualCommand = manualCmd
	s.otaStatus.Message = fmt.Sprintf("v%s downloaded and SHA-256 verified. Ready to install.", asset.Version)
	s.otaStatus.Error = ""
	s.mu.Unlock()
}

func (s *AppServer) failOTA(msg string) {
	s.mu.Lock()
	s.otaStatus.State = "error"
	s.otaStatus.Error = msg
	s.mu.Unlock()
}

func (s *AppServer) applyOTAUpdate() (map[string]any, error) {
	s.mu.Lock()
	verifiedPath := s.otaStatus.VerifiedPath
	latest := s.otaStatus.Latest
	platKey := s.otaStatus.PlatformKey
	s.mu.Unlock()

	if verifiedPath == "" || latest == nil {
		return nil, errors.New("no verified update package is ready to install")
	}
	if _, err := os.Stat(verifiedPath); err != nil {
		return nil, fmt.Errorf("update package missing: %w", err)
	}
	if latest.SHA256 != "" {
		gotSHA, err := computeFileSHA256(verifiedPath)
		if err != nil || !strings.EqualFold(gotSHA, strings.TrimSpace(latest.SHA256)) {
			return nil, errors.New("integrity verification failed before install")
		}
	}

	if platKey == "linux_deb" {
		manualCmd := fmt.Sprintf("sudo dpkg -i %q", verifiedPath)
		if pkexec, err := exec.LookPath("pkexec"); err == nil && (os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "") {
			cmd := exec.Command(pkexec, "dpkg", "-i", verifiedPath)
			if err := cmd.Start(); err == nil {
				s.mu.Lock()
				s.otaStatus.State = "applying"
				s.otaStatus.ManualCommand = manualCmd
				s.otaStatus.Message = "Approve the system password prompt to finish installing the .deb, then relaunch PyPulse Analytics AI."
				s.mu.Unlock()
				return map[string]any{
					"ok":            true,
					"restarting":    false,
					"manualCommand": manualCmd,
					"message":       "Approve the pkexec password prompt to install the update, then relaunch the app.",
				}, nil
			}
		}
		return map[string]any{
			"ok":            true,
			"restarting":    false,
			"manualCommand": manualCmd,
			"message":       "Run this command in a terminal to complete the .deb upgrade, then relaunch the app.",
		}, nil
	}

	// Portable Linux tarball in-place atomic update (preserves models/, workspace/, outputs/, venv/)
	stageDir := filepath.Join(s.dataDir, "updates", "extracted")
	_ = os.RemoveAll(stageDir)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return nil, err
	}
	tarCmd := exec.Command("tar", "-xzf", verifiedPath, "-C", stageDir,
		"pypulse-analytics-ai", "engine", "runtime/python_runner.py", "setup_runtime.sh", "icon.svg", "pypulse-analytics-ai.desktop")
	if out, err := tarCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("failed to extract portable update: %v %s", err, string(out))
	}

	newBin := filepath.Join(stageDir, "pypulse-analytics-ai")
	exeTarget := filepath.Join(s.installDir, "pypulse-analytics-ai")
	if err := os.Rename(newBin, exeTarget); err != nil {
		return nil, fmt.Errorf("failed replacing binary: %w", err)
	}
	_ = os.Chmod(exeTarget, 0o755)

	newLlama := filepath.Join(stageDir, "engine", "llama", "llama-server")
	if _, err := os.Stat(newLlama); err == nil {
		destLlamaDir := filepath.Join(s.installDir, "engine", "llama")
		_ = os.MkdirAll(destLlamaDir, 0o755)
		destLlama := filepath.Join(destLlamaDir, "llama-server")
		if err := os.Rename(newLlama, destLlama); err == nil {
			_ = os.Chmod(destLlama, 0o755)
		}
	}

	for _, rel := range []string{"runtime/python_runner.py", "setup_runtime.sh", "icon.svg", "pypulse-analytics-ai.desktop"} {
		src := filepath.Join(stageDir, rel)
		dst := filepath.Join(s.installDir, rel)
		if data, rErr := os.ReadFile(src); rErr == nil {
			_ = os.MkdirAll(filepath.Dir(dst), 0o755)
			perm := os.FileMode(0o644)
			if strings.HasSuffix(rel, ".sh") {
				perm = 0o755
			}
			_ = os.WriteFile(dst, data, perm)
		}
	}
	_ = os.RemoveAll(stageDir)

	s.mu.Lock()
	s.otaStatus.State = "applying"
	s.otaStatus.Message = "Update installed. Restarting PyPulse Analytics AI..."
	s.mu.Unlock()

	restartCmd := exec.Command("sh", "-c", fmt.Sprintf("sleep 1; exec %q --no-browser", exeTarget))
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		restartCmd = exec.Command("sh", "-c", fmt.Sprintf("sleep 1; exec %q", exeTarget))
	}
	_ = restartCmd.Start()

	go func() {
		time.Sleep(300 * time.Millisecond)
		s.StopLlama()
		s.shutdownOnce.Do(func() { close(s.shutdownCh) })
	}()

	return map[string]any{
		"ok":         true,
		"restarting": true,
		"message":    "Portable update installed and restarting...",
	}, nil
}

func (s *AppServer) handleOTAStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st := s.otaStatus
	cfg := s.otaConfig
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": st,
		"config": cfg,
	})
}

func (s *AppServer) handleOTAConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.mu.Lock()
		cfg := s.otaConfig
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, cfg)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET or POST required"})
		return
	}
	var req OTAConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.ManifestURL) == "" {
		req.ManifestURL = DefaultOTAManifestURL
	}
	s.mu.Lock()
	s.otaConfig = req
	err := s.saveOTAConfigLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": req})
}

func (s *AppServer) handleOTACheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	st, err := s.CheckForOTAUpdate(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error(), "status": st})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *AppServer) handleOTADownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	if err := s.startOTADownload(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *AppServer) handleOTACancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cancel := s.otaCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *AppServer) handleOTAApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	res, err := s.applyOTAUpdate()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *AppServer) startAutoOTACheck() {
	go func() {
		time.Sleep(3 * time.Second)
		s.mu.Lock()
		enabled := s.otaConfig.AutoCheck
		s.mu.Unlock()
		if !enabled {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := s.CheckForOTAUpdate(ctx); err != nil {
			log.Printf("OTA startup check failed: %v", err)
		}
	}()
}
