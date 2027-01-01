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
	OTAPlatformKey        = "windows"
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

func (s *AppServer) otaConfigPath() string {
	return filepath.Join(s.baseDir, "ota_config.json")
}

func (s *AppServer) otaUpdatesDir() string {
	return filepath.Join(s.baseDir, "updates")
}

func (s *AppServer) initOTA() {
	cfg := defaultOTAConfig()
	if data, err := os.ReadFile(s.otaConfigPath()); err == nil {
		_ = json.Unmarshal(data, &cfg)
		if strings.TrimSpace(cfg.ManifestURL) == "" {
			cfg.ManifestURL = DefaultOTAManifestURL
		}
	}
	s.mu.Lock()
	s.otaConfig = cfg
	s.otaStatus = OTAStatus{
		State:              "idle",
		PlatformKey:        OTAPlatformKey,
		InstallMode:        "windows_nsis",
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

	// Fallback to GitHub Contents API only when using default GitHub manifest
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

	asset, ok := manifest.Platforms[OTAPlatformKey]
	if !ok {
		err := fmt.Errorf("manifest has no entry for platform %q", OTAPlatformKey)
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
		s.startOTADownload()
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

	s.mu.Lock()
	s.otaStatus.State = "ready"
	s.otaStatus.DownloadedBytes = downloaded
	s.otaStatus.TotalBytes = downloaded
	s.otaStatus.Percent = 100
	s.otaStatus.VerifiedPath = finalPath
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

	s.mu.Lock()
	s.otaStatus.State = "applying"
	s.otaStatus.Message = "Launching silent Windows installer and restarting..."
	s.mu.Unlock()

	exePath := filepath.Join(s.baseDir, "DataAnalyticsAI.exe")
	batPath := filepath.Join(os.TempDir(), fmt.Sprintf("pypulse_ota_%d.bat", time.Now().Unix()))
	// NSIS requires /D= to be unquoted and the final argument on the line.
	batContent := fmt.Sprintf("@echo off\r\nping -n 3 127.0.0.1 >nul\r\n\"%s\" /S /D=%s\r\nstart \"\" \"%s\"\r\ndel \"%%~f0\"\r\n",
		verifiedPath, s.baseDir, exePath)
	if err := os.WriteFile(batPath, []byte(batContent), 0o644); err != nil {
		s.failOTA(err.Error())
		return nil, err
	}

	cmd := exec.Command("cmd", "/c", batPath)
	configureHiddenCmd(cmd)
	if err := cmd.Start(); err != nil {
		s.failOTA(err.Error())
		return nil, err
	}

	go func() {
		time.Sleep(300 * time.Millisecond)
		s.StopLlama()
		s.shutdownOnce.Do(func() { close(s.shutdownCh) })
	}()

	return map[string]any{
		"ok":         true,
		"restarting": true,
		"message":    "Installing update and restarting PyPulse Analytics AI...",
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
