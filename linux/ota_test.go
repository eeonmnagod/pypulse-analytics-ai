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

func TestDetectLinuxInstallMode(t *testing.T) {
	plat, mode := detectLinuxInstallMode("/opt/pypulse-analytics-ai")
	if plat != "linux_deb" || mode != "debian_deb" {
		t.Fatalf("expected linux_deb/debian_deb, got %s/%s", plat, mode)
	}
	tmp := t.TempDir()
	plat2, mode2 := detectLinuxInstallMode(tmp)
	if plat2 != "linux_tar" || mode2 != "portable_tar" {
		t.Fatalf("expected linux_tar/portable_tar, got %s/%s", plat2, mode2)
	}
}

func TestLinuxOTACheckDownloadAndSHA256(t *testing.T) {
	payload := []byte("fake-linux-tarball-content-for-ota-test")
	sum := sha256.Sum256(payload)
	goodSHA := hex.EncodeToString(sum[:])

	var manifest OTAManifest
	fileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			_ = json.NewEncoder(w).Encode(manifest)
		case "/app.tar.gz":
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
			"linux_tar": {
				Version:     "9.9.9",
				VersionCode: AppVersionCode + 10,
				FileName:    "PyPulseAnalyticsAI-Linux-x64.tar.gz",
				URL:         fileSrv.URL + "/app.tar.gz",
				SizeBytes:   int64(len(payload)),
				SHA256:      goodSHA,
				Notes:       "Linux OTA test release",
			},
		},
	}

	installDir := t.TempDir()
	dataDir := t.TempDir()
	srv, err := NewAppServer(installDir, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	router := srv.Router()

	cfgBody, _ := json.Marshal(OTAConfig{
		AutoCheck:    false,
		AutoDownload: false,
		ManifestURL:  fileSrv.URL + "/manifest.json",
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ota/config", bytes.NewReader(cfgBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("config POST status %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ota/check", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("check status %d: %s", rec.Code, rec.Body.String())
	}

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
			return
		}
		if st.State == "error" {
			t.Fatalf("unexpected download error: %s", st.Error)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting for OTA download ready state")
}
