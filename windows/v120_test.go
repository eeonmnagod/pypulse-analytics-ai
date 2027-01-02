package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveThinkingModeAndStripThinkTags(t *testing.T) {
	if got := resolveThinkingMode("Qwen3-4B-Q4_K_M.gguf", false); got != "thinking" {
		t.Fatalf("expected thinking for Qwen3 4B desktop, got %q", got)
	}
	if got := resolveThinkingMode("Qwen3-1.7B-Q4_K_M.gguf", false); got != "fast" {
		t.Fatalf("expected fast for Qwen3 1.7B desktop, got %q", got)
	}
	if got := resolveThinkingMode("Qwen3-4B-Q4_K_M.gguf", true); got != "fast" {
		t.Fatalf("expected fast for Qwen3 4B mobile, got %q", got)
	}
	if got := resolveThinkingMode("qwen2.5-coder-3b-instruct-q4_k_m.gguf", false); got != "standard" {
		t.Fatalf("expected standard for Qwen2.5, got %q", got)
	}
	raw := "<think>\nprint('ignore me')\n```python\nx=1\n```\n</think>\nHere is the code:\n```python\nprint(42)\n```"
	blocks := ExtractPythonBlocks(raw)
	if len(blocks) != 1 || blocks[0] != "print(42)" {
		t.Fatalf("expected only post-think python block, got %#v", blocks)
	}
}

func TestDriveHelpersAndTOUConfig(t *testing.T) {
	if got := extractFolderID("https://drive.google.com/drive/folders/1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj?usp=drive_link"); got != "1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj" {
		t.Fatalf("unexpected folder id: %q", got)
	}
	if got := extractFolderID("1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj"); got != "1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj" {
		t.Fatalf("unexpected raw folder id: %q", got)
	}
	v, c, s, err := generatePKCE()
	if err != nil || len(v) < 20 || len(c) < 20 || len(s) < 10 {
		t.Fatalf("invalid PKCE output: err=%v v=%d c=%d s=%d", err, len(v), len(c), len(s))
	}

	tmp := t.TempDir()
	srv := &AppServer{
		baseDir:      tmp,
		workspaceDir: filepath.Join(tmp, "workspace"),
		outputsDir:   filepath.Join(tmp, "outputs"),
	}
	_ = os.MkdirAll(srv.workspaceDir, 0o755)
	_ = os.MkdirAll(srv.outputsDir, 0o755)

	// Verify .xls is excluded from /api/datasets while .xlsx is listed
	_ = os.WriteFile(filepath.Join(srv.workspaceDir, "legacy.xls"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(srv.workspaceDir, "modern.xlsx"), []byte("x"), 0o644)
	rr := httptest.NewRecorder()
	srv.handleDatasets(rr, httptest.NewRequest(http.MethodGet, "/api/datasets", nil))
	body := rr.Body.String()
	if strings.Contains(body, "legacy.xls") || !strings.Contains(body, "modern.xlsx") {
		t.Fatalf("unexpected dataset listing: %s", body)
	}

	// Verify TOU config persistence
	cfgJSON, _ := json.Marshal(TOUConfig{Slots: []TOUSlot{{Name: "Peak", Start: "17:00", End: "22:00"}}})
	rr2 := httptest.NewRecorder()
	srv.handleTOUConfig(rr2, httptest.NewRequest(http.MethodPost, "/api/tou/config", bytes.NewReader(cfgJSON)))
	if rr2.Code != http.StatusOK {
		t.Fatalf("TOU POST failed: %d %s", rr2.Code, rr2.Body.String())
	}
	loaded := srv.loadTOUConfig()
	if len(loaded.Slots) != 1 || loaded.Slots[0].Start != "17:00" {
		t.Fatalf("unexpected persisted TOU config: %+v", loaded)
	}
}
