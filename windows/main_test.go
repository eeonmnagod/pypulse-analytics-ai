package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractPythonBlocks(t *testing.T) {
	md := "Here is analysis:\n```python\nimport pandas as pd\nprint(1 + 1)\n```\nAnd plot:\n```py\nimport matplotlib.pyplot as plt\nplt.plot([1,2],[3,4])\nplt.show()\n```"
	blocks := ExtractPythonBlocks(md)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	if !strings.Contains(blocks[0], "import pandas as pd") {
		t.Fatalf("unexpected first block: %s", blocks[0])
	}
	if !strings.Contains(blocks[1], "plt.show()") {
		t.Fatalf("unexpected second block: %s", blocks[1])
	}
}

func TestSanitizeFileName(t *testing.T) {
	if _, err := sanitizeFileName(".."); err == nil {
		t.Fatal("expected error for ..")
	}
	got, err := sanitizeFileName("/tmp/foo/sales.csv")
	if err != nil || got != "sales.csv" {
		t.Fatalf("unexpected sanitize result: %q, %v", got, err)
	}
}

func TestServerDatasetAndSandboxExecution(t *testing.T) {
	tmp := t.TempDir()
	srv, err := NewAppServer(tmp)
	if err != nil {
		t.Fatalf("NewAppServer failed: %v", err)
	}

	router := srv.Router()

	// 1. Health endpoint
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status %d", rec.Code)
	}

	// 2. Datasets seeded
	req = httptest.NewRequest(http.MethodGet, "/api/datasets", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("datasets status %d", rec.Code)
	}
	var dsResp struct {
		Datasets []struct {
			Name string `json:"name"`
		} `json:"datasets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dsResp); err != nil {
		t.Fatalf("decode datasets: %v", err)
	}
	if len(dsResp.Datasets) < 3 {
		t.Fatalf("expected seeded sample datasets, got %d", len(dsResp.Datasets))
	}

	// 3. Execute Python script using CSV module (works even if pandas isn't installed in test host python)
	code := "import csv\nwith open('retail_sales.csv') as f:\n    rows = list(csv.reader(f))\nprint('ROWS:', len(rows) - 1)\n"
	body, _ := json.Marshal(map[string]string{"code": code})
	req = httptest.NewRequest(http.MethodPost, "/api/execute", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("execute status %d", rec.Code)
	}
	var execResp ExecResult
	if err := json.Unmarshal(rec.Body.Bytes(), &execResp); err != nil {
		t.Fatalf("decode exec: %v", err)
	}
	if execResp.ExitCode != 0 || !strings.Contains(execResp.Stdout, "ROWS: 48") {
		t.Fatalf("unexpected execution output: exit=%d stdout=%q stderr=%q", execResp.ExitCode, execResp.Stdout, execResp.Stderr)
	}

	// 4. Streaming agent loop against mock OpenAI-compatible server with auto-run + auto-fix
	turn := 0
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "text/event-stream")
		content := "```python\nraise ValueError('bad column')\n```"
		if turn > 1 {
			content = "Fixed:\n```python\nprint('FIXED_OK')\n```"
		}
		chunk, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"delta": map[string]string{"content": content}},
			},
		})
		_, _ = w.Write([]byte("data: " + string(chunk) + "\n\ndata: [DONE]\n\n"))
	}))
	defer mockLLM.Close()

	chatBody, _ := json.Marshal(map[string]any{
		"messages":         []ChatMsg{{Role: "user", Content: "test fix"}},
		"selectedDatasets": []string{},
		"engineMode":       "custom",
		"customUrl":        mockLLM.URL,
		"autoRun":          true,
		"autoFix":          true,
	})
	req = httptest.NewRequest(http.MethodPost, "/api/chat", bytes.NewReader(chatBody))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("chat status %d: %s", rec.Code, rec.Body.String())
	}
	sseText := rec.Body.String()
	if !strings.Contains(sseText, "fix_start") || !strings.Contains(sseText, "FIXED_OK") {
		t.Fatalf("expected auto-fix loop to execute and succeed, got:\n%s", sseText)
	}

	// 5. Verify prompt builder respects empty selection and advertises load_dataset()
	emptyPrompt := srv.buildSystemPrompt([]string{})
	if strings.Contains(emptyPrompt, "retail_sales.csv") || !strings.Contains(emptyPrompt, "No datasets are currently selected") {
		t.Fatalf("expected empty dataset selection not to dump workspace files, got:\n%s", emptyPrompt)
	}
	if !strings.Contains(emptyPrompt, "load_dataset(") {
		t.Fatalf("expected load_dataset() instruction in system prompt, got:\n%s", emptyPrompt)
	}
}
