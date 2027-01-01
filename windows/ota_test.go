package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestOTACheckDownloadAndSHA256(t *testing.T) {
	payload := []byte("fake-windows-installer-content-for-ota-test")
	sum := sha256.Sum256(payload)
	goodSHA := hex.EncodeToString(sum[:])

	var manifest OTAManifest
	fileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(manifest)
		case "/installer.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fileSrv.Close()

	manifest = OTAManifest{
		SchemaVersion: 1,
		Channel:       "stable",
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
		Platforms: map[string]OTAPlatformAsset{
			"windows": {
				Version:     "9.9.9",
				VersionCode: AppVersionCode + 10,
				FileName:    "DataAnalyticsAI-Windows-Setup.exe",
				URL:         fileSrv.URL + "/installer.exe",
				SizeBytes:   int64(len(payload)),
				SHA256:      goodSHA,
				Notes:       "Test release",
			},
		},
	}

	tmp := t.TempDir()
	srv, err := NewAppServer(tmp)
	if err != nil {
		t.Fatal(err)
	}
	router := srv.Router()

	// Save custom manifest URL
	cfgBody, _ := json.Marshal(OTAConfig{
		AutoCheck:    false,
		AutoDownload: false,
		ManifestURL:  fileSrv.URL + "/manifest.json",
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ota/config", bytes.NewReader(cfgBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("config POST status %d: %s", rec.Code, rec.Body.String())
	}

	// Check detects available update
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ota/check", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("check status %d: %s", rec.Code, rec.Body.String())
	}
	var chkResp struct {
		Status OTAStatus `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &chkResp); err != nil {
		t.Fatal(err)
	}
	if chkResp.Status.State != "available" || chkResp.Status.Latest == nil {
		t.Fatalf("expected available update, got %+v", chkResp.Status)
	}

	// Trigger download and verify SHA-256 success -> ready
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ota/download", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("download status %d: %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		st := srv.otaStatus
		srv.mu.Unlock()
		if st.State == "ready" {
			gotBytes, rErr := os.ReadFile(st.VerifiedPath)
			if rErr != nil || !bytes.Equal(gotBytes, payload) {
				t.Fatalf("verified file mismatch: err=%v len=%d", rErr, len(gotBytes))
			}
			break
		}
		if st.State == "error" {
			t.Fatalf("unexpected download error: %s", st.Error)
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Tampered SHA-256 must fail verification
	manifest.Platforms["windows"] = OTAPlatformAsset{
		Version:     "9.9.10",
		VersionCode: AppVersionCode + 11,
		FileName:    "bad.exe",
		URL:         fileSrv.URL + "/installer.exe",
		SizeBytes:   int64(len(payload)),
		SHA256:      "0000000000000000000000000000000000000000000000000000000000000000",
	}
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/ota/check", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/ota/download", nil))
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		st := srv.otaStatus
		srv.mu.Unlock()
		if st.State == "error" {
			return
		}
		if st.State == "ready" {
			t.Fatal("expected SHA-256 mismatch to reject download")
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting for SHA-256 mismatch error")
}
