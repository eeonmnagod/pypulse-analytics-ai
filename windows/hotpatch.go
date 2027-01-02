package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultHotPatchManifestURL = "https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/hotpatch.json"
	DefaultHotPatchAPIFallback = "https://api.github.com/repos/eeonmnagod/pypulse-analytics-ai/contents/ota/hotpatch.json?ref=releases"
)

type HotPatchAsset struct {
	FileName  string `json:"fileName"`
	URL       string `json:"url"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
}

type HotPatchManifest struct {
	SchemaVersion        int                      `json:"schemaVersion"`
	AppVersion           string                   `json:"appVersion"`
	PatchVersion         int                      `json:"patchVersion"`
	MinBinaryVersionCode int                      `json:"minBinaryVersionCode"`
	UpdatedAt            string                   `json:"updatedAt"`
	Notes                string                   `json:"notes"`
	Platforms            map[string]HotPatchAsset `json:"platforms"`
}

type HotPatchStatus struct {
	State               string `json:"state"` // idle, checking, up_to_date, downloading, ready_to_reload, applied, rolled_back, error
	AppliedPatchVersion int    `json:"appliedPatchVersion"`
	StagedPatchVersion  int    `json:"stagedPatchVersion"`
	StagedNotes         string `json:"stagedNotes,omitempty"`
	Message             string `json:"message,omitempty"`
	Error               string `json:"error,omitempty"`
	ReloadRequired      bool   `json:"reloadRequired"`
	LastChecked         string `json:"lastChecked,omitempty"`
}

func (s *AppServer) hotpatchRoot() string {
	return filepath.Join(s.stateDir(), "hotpatch")
}

func (s *AppServer) hotpatchActiveDir() string {
	return filepath.Join(s.hotpatchRoot(), "active")
}

func (s *AppServer) hotpatchPrevDir() string {
	return filepath.Join(s.hotpatchRoot(), "prev")
}

func (s *AppServer) hotpatchStagingDir() string {
	return filepath.Join(s.hotpatchRoot(), "staging")
}

func (s *AppServer) hotpatchMetaPath() string {
	return filepath.Join(s.hotpatchRoot(), "state.json")
}

func (s *AppServer) activeRunnerPath() string {
	p := filepath.Join(s.hotpatchActiveDir(), "python_runner.py")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return s.runnerPath
}

func (s *AppServer) activeUtilityAnalyticsPath() string {
	p := filepath.Join(s.hotpatchActiveDir(), "utility_analytics.py")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return filepath.Join(filepath.Dir(s.runnerPath), "utility_analytics.py")
}

func (s *AppServer) initHotPatch() {
	_ = os.MkdirAll(s.hotpatchRoot(), 0o755)
	st := HotPatchStatus{State: "idle"}
	if b, err := os.ReadFile(s.hotpatchMetaPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	// Auto-rollback check: if active patch exists and Python syntax fails, revert to prev/baseline
	if st.AppliedPatchVersion > 0 {
		if err := s.verifyHotPatchPython(s.hotpatchActiveDir()); err != nil {
			log.Printf("Hot-patch health check failed (%v); rolling back...", err)
			_ = s.rollbackHotPatchLocked(&st, "Auto-rolled back broken hot-patch: "+err.Error())
		}
	}
	s.mu.Lock()
	s.hotpatch = st
	s.mu.Unlock()
}

func (s *AppServer) saveHotPatchStatusLocked() {
	b, _ := json.MarshalIndent(s.hotpatch, "", "  ")
	_ = os.WriteFile(s.hotpatchMetaPath(), b, 0o644)
}

func (s *AppServer) verifyHotPatchPython(dir string) error {
	if s.pythonBin == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".py") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		cmd := exec.Command(s.pythonBin, "-m", "py_compile", p)
		configureHiddenCmd(cmd)
		if out, cErr := cmd.CombinedOutput(); cErr != nil {
			return fmt.Errorf("py_compile failed for %s: %v %s", e.Name(), cErr, string(out))
		}
	}
	return nil
}

func (s *AppServer) fetchHotPatchManifest(ctx context.Context) (*HotPatchManifest, error) {
	urlWithBust := fmt.Sprintf("%s?t=%d", DefaultHotPatchManifestURL, time.Now().Unix())
	client := &http.Client{Timeout: 12 * time.Second}
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlWithBust, nil); err == nil {
		req.Header.Set("Cache-Control", "no-cache")
		req.Header.Set("User-Agent", "PyPulseAnalyticsAI/"+AppVersion)
		if resp, doErr := client.Do(req); doErr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var m HotPatchManifest
				if json.NewDecoder(resp.Body).Decode(&m) == nil && m.Platforms != nil {
					return &m, nil
				}
			}
		}
	}
	apiReq, err := http.NewRequestWithContext(ctx, http.MethodGet, DefaultHotPatchAPIFallback, nil)
	if err != nil {
		return nil, err
	}
	apiReq.Header.Set("Accept", "application/vnd.github+json")
	apiReq.Header.Set("User-Agent", "PyPulseAnalyticsAI/"+AppVersion)
	resp, err := client.Do(apiReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hotpatch API HTTP %d", resp.StatusCode)
	}
	var ghFile struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ghFile); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(ghFile.Content, "\n", ""))
	if err != nil {
		return nil, err
	}
	var m HotPatchManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func extractTarGzSafe(tarPath, destDir string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		target := filepath.Join(destDir, filepath.Clean(hdr.Name))
		if !strings.HasPrefix(target, cleanDest) {
			return fmt.Errorf("unsafe tar path: %s", hdr.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		out.Close()
	}
	return nil
}

func (s *AppServer) CheckAndStageHotPatch(ctx context.Context) (*HotPatchStatus, error) {
	s.mu.Lock()
	curVer := s.hotpatch.AppliedPatchVersion
	stagedVer := s.hotpatch.StagedPatchVersion
	s.hotpatch.State = "checking"
	s.hotpatch.Error = ""
	s.mu.Unlock()

	m, err := s.fetchHotPatchManifest(ctx)
	if err != nil {
		s.mu.Lock()
		s.hotpatch.State = "error"
		s.hotpatch.Error = err.Error()
		s.hotpatch.LastChecked = time.Now().UTC().Format(time.RFC3339)
		st := s.hotpatch
		s.mu.Unlock()
		return &st, err
	}
	asset, ok := m.Platforms["desktop"]
	if !ok {
		err := errors.New("hotpatch manifest missing desktop entry")
		s.mu.Lock()
		s.hotpatch.State = "error"
		s.hotpatch.Error = err.Error()
		st := s.hotpatch
		s.mu.Unlock()
		return &st, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if m.MinBinaryVersionCode > AppVersionCode || m.PatchVersion <= curVer {
		s.mu.Lock()
		s.hotpatch.State = "up_to_date"
		s.hotpatch.LastChecked = now
		s.hotpatch.Message = "UI & Python helpers are up to date."
		st := s.hotpatch
		s.mu.Unlock()
		return &st, nil
	}
	if m.PatchVersion == stagedVer && s.hotpatch.ReloadRequired {
		s.mu.Lock()
		s.hotpatch.State = "ready_to_reload"
		s.hotpatch.LastChecked = now
		st := s.hotpatch
		s.mu.Unlock()
		return &st, nil
	}

	s.mu.Lock()
	s.hotpatch.State = "downloading"
	s.hotpatch.LastChecked = now
	s.mu.Unlock()

	archivePath := filepath.Join(s.hotpatchRoot(), "hotpatch-desktop.tar.gz.part")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PyPulseAnalyticsAI/"+AppVersion)
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		s.failHotPatch(err.Error())
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("hotpatch download HTTP %d", resp.StatusCode)
		s.failHotPatch(err.Error())
		return nil, err
	}
	out, err := os.Create(archivePath)
	if err != nil {
		s.failHotPatch(err.Error())
		return nil, err
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hasher), resp.Body); err != nil {
		out.Close()
		_ = os.Remove(archivePath)
		s.failHotPatch(err.Error())
		return nil, err
	}
	out.Close()

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if asset.SHA256 != "" && !strings.EqualFold(gotSHA, strings.TrimSpace(asset.SHA256)) {
		_ = os.Remove(archivePath)
		err := fmt.Errorf("hotpatch SHA-256 mismatch: expected %s, got %s", asset.SHA256, gotSHA)
		s.failHotPatch(err.Error())
		return nil, err
	}

	stage := s.hotpatchStagingDir()
	_ = os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		s.failHotPatch(err.Error())
		return nil, err
	}
	if err := extractTarGzSafe(archivePath, stage); err != nil {
		_ = os.RemoveAll(stage)
		s.failHotPatch(err.Error())
		return nil, err
	}
	_ = os.Remove(archivePath)

	if err := s.verifyHotPatchPython(stage); err != nil {
		_ = os.RemoveAll(stage)
		s.failHotPatch("Hot-patch failed Python check: " + err.Error())
		return nil, err
	}

	s.mu.Lock()
	s.hotpatch.State = "ready_to_reload"
	s.hotpatch.StagedPatchVersion = m.PatchVersion
	s.hotpatch.StagedNotes = m.Notes
	s.hotpatch.ReloadRequired = true
	s.hotpatch.Message = fmt.Sprintf("Hot-patch #%d ready — click Reload to apply.", m.PatchVersion)
	s.hotpatch.Error = ""
	s.saveHotPatchStatusLocked()
	st := s.hotpatch
	s.mu.Unlock()
	return &st, nil
}

func (s *AppServer) failHotPatch(msg string) {
	s.mu.Lock()
	s.hotpatch.State = "error"
	s.hotpatch.Error = msg
	s.mu.Unlock()
}

func (s *AppServer) rollbackHotPatchLocked(st *HotPatchStatus, reason string) error {
	active := s.hotpatchActiveDir()
	prev := s.hotpatchPrevDir()
	_ = os.RemoveAll(active)
	if _, err := os.Stat(prev); err == nil {
		_ = os.Rename(prev, active)
	}
	st.AppliedPatchVersion = 0
	st.ReloadRequired = false
	st.State = "rolled_back"
	st.Message = reason
	b, _ := json.MarshalIndent(st, "", "  ")
	_ = os.WriteFile(s.hotpatchMetaPath(), b, 0o644)
	return nil
}

func (s *AppServer) handleHotPatchStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st := s.hotpatch
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *AppServer) handleHotPatchCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	st, err := s.CheckAndStageHotPatch(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error(), "status": st})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *AppServer) handleHotPatchApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	stage := s.hotpatchStagingDir()
	if _, err := os.Stat(stage); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no staged hot-patch found"})
		return
	}
	if err := s.verifyHotPatchPython(stage); err != nil {
		_ = os.RemoveAll(stage)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "staged hot-patch failed verification: " + err.Error()})
		return
	}
	active := s.hotpatchActiveDir()
	prev := s.hotpatchPrevDir()
	_ = os.RemoveAll(prev)
	if _, err := os.Stat(active); err == nil {
		_ = os.Rename(active, prev)
	}
	if err := os.Rename(stage, active); err != nil {
		if _, pErr := os.Stat(prev); pErr == nil {
			_ = os.Rename(prev, active)
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.mu.Lock()
	s.hotpatch.AppliedPatchVersion = s.hotpatch.StagedPatchVersion
	s.hotpatch.StagedPatchVersion = 0
	s.hotpatch.ReloadRequired = false
	s.hotpatch.State = "applied"
	s.hotpatch.Error = ""
	s.hotpatch.Message = fmt.Sprintf("Applied hot-patch #%d.", s.hotpatch.AppliedPatchVersion)
	s.saveHotPatchStatusLocked()
	st := s.hotpatch
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *AppServer) handleHotPatchRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	s.mu.Lock()
	_ = s.rollbackHotPatchLocked(&s.hotpatch, "Rolled back to baseline embedded UI & Python helpers.")
	st := s.hotpatch
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *AppServer) startAutoHotPatchCheck() {
	go func() {
		time.Sleep(4 * time.Second)
		s.mu.Lock()
		enabled := s.otaConfig.AutoCheck
		s.mu.Unlock()
		if !enabled {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if _, err := s.CheckAndStageHotPatch(ctx); err != nil {
			log.Printf("Hot-patch check skipped: %v", err)
		}
	}()
}

// webOverlayHandler serves hot-patched web assets first, falling back to embedded assets.
func (s *AppServer) webOverlayHandler(embeddedWeb fs.FS) http.Handler {
	embeddedServer := http.FileServer(http.FS(embeddedWeb))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), "/")
		if rel == "" || rel == "." {
			rel = "index.html"
		}
		patched := filepath.Join(s.hotpatchActiveDir(), "web", rel)
		if info, err := os.Stat(patched); err == nil && !info.IsDir() {
			http.ServeFile(w, r, patched)
			return
		}
		embeddedServer.ServeHTTP(w, r)
	})
}
