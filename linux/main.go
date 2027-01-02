package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/* python_runner.py utility_analytics.py embed_data/*
var embeddedAssets embed.FS

func configureHiddenCmd(cmd *exec.Cmd) {}

type CatalogModel struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	FileName         string  `json:"fileName"`
	SizeLabel        string  `json:"sizeLabel"`
	MinRAM           string  `json:"minRam"`
	URL              string  `json:"url"`
	Description      string  `json:"description"`
	Recommended      bool    `json:"recommended"`
	SupportsThinking bool    `json:"supportsThinking,omitempty"`
	ParamSizeB       float64 `json:"paramSizeB,omitempty"`
}

var defaultCatalog = []CatalogModel{
	{
		ID:          "qwen2.5-coder-0.5b",
		Name:        "Qwen2.5-Coder 0.5B Instruct (Q4_K_M)",
		FileName:    "qwen2.5-coder-0.5b-instruct-q4_k_m.gguf",
		SizeLabel:   "~398 MB",
		MinRAM:      "4 GB RAM",
		URL:         "https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct-GGUF/resolve/main/qwen2.5-coder-0.5b-instruct-q4_k_m.gguf",
		Description: "Ultra-lightweight open-weights coding model for basic scripts and older hardware.",
		ParamSizeB:  0.5,
	},
	{
		ID:          "qwen2.5-coder-1.5b",
		Name:        "Qwen2.5-Coder 1.5B Instruct (Q4_K_M)",
		FileName:    "qwen2.5-coder-1.5b-instruct-q4_k_m.gguf",
		SizeLabel:   "~986 MB",
		MinRAM:      "8 GB RAM",
		URL:         "https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct-GGUF/resolve/main/qwen2.5-coder-1.5b-instruct-q4_k_m.gguf",
		Description: "Fast, compact open-weights model for pandas/numpy/matplotlib data analytics.",
		Recommended: true,
		ParamSizeB:  1.5,
	},
	{
		ID:          "qwen2.5-coder-3b",
		Name:        "Qwen2.5-Coder 3B Instruct (Q4_K_M)",
		FileName:    "qwen2.5-coder-3b-instruct-q4_k_m.gguf",
		SizeLabel:   "~1.93 GB",
		MinRAM:      "8-16 GB RAM",
		URL:         "https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct-GGUF/resolve/main/qwen2.5-coder-3b-instruct-q4_k_m.gguf",
		Description: "Balanced coding quality and speed for multi-step analytics & regressions.",
		ParamSizeB:  3.0,
	},
	{
		ID:          "qwen2.5-coder-7b",
		Name:        "Qwen2.5-Coder 7B Instruct (Q4_K_M)",
		FileName:    "qwen2.5-coder-7b-instruct-q4_k_m.gguf",
		SizeLabel:   "~4.68 GB",
		MinRAM:      "16 GB+ RAM",
		URL:         "https://huggingface.co/Qwen/Qwen2.5-Coder-7B-Instruct-GGUF/resolve/main/qwen2.5-coder-7b-instruct-q4_k_m.gguf",
		Description: "Strongest local open-weights coding model for complex ML pipelines & plots.",
		ParamSizeB:  7.0,
	},
	{
		ID:          "gemma-3-1b-it",
		Name:        "Gemma 3 1B IT (Q4_K_M)",
		FileName:    "google_gemma-3-1b-it-Q4_K_M.gguf",
		SizeLabel:   "~806 MB",
		MinRAM:      "4-6 GB RAM",
		URL:         "https://huggingface.co/bartowski/google_gemma-3-1b-it-GGUF/resolve/main/google_gemma-3-1b-it-Q4_K_M.gguf",
		Description: "Compact Google open-weights model for fast summaries & lightweight scripts.",
		ParamSizeB:  1.0,
	},
	{
		ID:               "qwen3-1.7b",
		Name:             "Qwen3 1.7B (Q4_K_M — Auto Fast Mode)",
		FileName:         "Qwen3-1.7B-Q4_K_M.gguf",
		SizeLabel:        "~1.11 GB",
		MinRAM:           "6-8 GB RAM",
		URL:              "https://huggingface.co/Qwen/Qwen3-1.7B-GGUF/resolve/main/Qwen3-1.7B-Q4_K_M.gguf",
		Description:      "Next-gen compact Qwen3; auto-runs in Fast (/no_think) mode on desktop & mobile.",
		SupportsThinking: true,
		ParamSizeB:       1.7,
	},
	{
		ID:               "qwen3-4b",
		Name:             "Qwen3 4B (Q4_K_M — Auto Thinking Mode)",
		FileName:         "Qwen3-4B-Q4_K_M.gguf",
		SizeLabel:        "~2.50 GB",
		MinRAM:           "8-16 GB RAM",
		URL:              "https://huggingface.co/Qwen/Qwen3-4B-GGUF/resolve/main/Qwen3-4B-Q4_K_M.gguf",
		Description:      "Reasoning-capable Qwen3 4B; auto-uses Thinking mode on desktop for complex analytics.",
		SupportsThinking: true,
		ParamSizeB:       4.0,
	},
	{
		ID:          "phi-4-mini",
		Name:        "Phi-4-mini Instruct (Q4_K_M)",
		FileName:    "microsoft_Phi-4-mini-instruct-Q4_K_M.gguf",
		SizeLabel:   "~2.49 GB",
		MinRAM:      "8 GB RAM",
		URL:         "https://huggingface.co/bartowski/microsoft_Phi-4-mini-instruct-GGUF/resolve/main/microsoft_Phi-4-mini-instruct-Q4_K_M.gguf",
		Description: "Compact Microsoft reasoning & math model strong on tabular/engineering formulas.",
		ParamSizeB:  3.8,
	},
	{
		ID:          "gemma-3-4b-it",
		Name:        "Gemma 3 4B IT (Q4_K_M)",
		FileName:    "google_gemma-3-4b-it-Q4_K_M.gguf",
		SizeLabel:   "~2.49 GB",
		MinRAM:      "8-16 GB RAM",
		URL:         "https://huggingface.co/bartowski/google_gemma-3-4b-it-GGUF/resolve/main/google_gemma-3-4b-it-Q4_K_M.gguf",
		Description: "Balanced Google open-weights model for reporting, Q&A, and Python analytics.",
		ParamSizeB:  4.0,
	},
}

type DownloadState struct {
	Active     bool   `json:"active"`
	ModelID    string `json:"modelId"`
	FileName   string `json:"fileName"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
}

type EngineState struct {
	Status          string   `json:"status"` // stopped, starting, ready, error
	EngineType      string   `json:"engineType"`
	ActiveModel     string   `json:"activeModel"`
	LlamaPort       int      `json:"llamaPort"`
	LlamaBinary     string   `json:"llamaBinary"`
	PythonBinary    string   `json:"pythonBinary"`
	DataDir         string   `json:"dataDir"`
	MissingPackages []string `json:"missingPackages"`
	Error           string   `json:"error,omitempty"`
}

type AppServer struct {
	installDir   string
	dataDir      string
	modelsDir    string
	workspaceDir string
	outputsDir   string
	runnerPath   string
	llamaBin     string
	pythonBin    string

	mu              sync.Mutex
	llamaCmd        *exec.Cmd
	llamaPort       int
	engineStatus    string
	activeModel     string
	engineError     string
	missingPackages []string
	dlState         DownloadState
	dlCancel        context.CancelFunc
	otaConfig       OTAConfig
	otaStatus       OTAStatus
	otaCancel       context.CancelFunc
	hotpatch        HotPatchStatus
	drive           DriveState
	httpClient      *http.Client
	shutdownCh      chan struct{}
	shutdownOnce    sync.Once
}

func (s *AppServer) stateDir() string {
	return s.dataDir
}

func isDirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	probe := filepath.Join(dir, ".pypulse_write_probe_"+randomID())
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(probe)
	return true
}

func ResolveDataDir(installDir string, override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if isDirWritable(installDir) {
		return installDir
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "pypulse-analytics-ai")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share", "pypulse-analytics-ai")
	}
	return filepath.Join(os.TempDir(), "pypulse-analytics-ai")
}

func NewAppServer(installDir string, dataDir string) (*AppServer, error) {
	if dataDir == "" {
		dataDir = installDir
	}
	modelsDir := filepath.Join(dataDir, "models")
	workspaceDir := filepath.Join(dataDir, "workspace")
	outputsDir := filepath.Join(dataDir, "outputs")
	runtimeDir := filepath.Join(dataDir, "runtime")
	for _, d := range []string{modelsDir, workspaceDir, outputsDir, runtimeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}

	runnerBytes, err := embeddedAssets.ReadFile("python_runner.py")
	if err != nil {
		return nil, err
	}
	runnerPath := filepath.Join(runtimeDir, "python_runner.py")
	if err := os.WriteFile(runnerPath, runnerBytes, 0o644); err != nil {
		return nil, err
	}
	if uaBytes, uaErr := embeddedAssets.ReadFile("utility_analytics.py"); uaErr == nil {
		_ = os.WriteFile(filepath.Join(runtimeDir, "utility_analytics.py"), uaBytes, 0o644)
	}

	// Seed sample datasets if not already present
	if entries, err := embeddedAssets.ReadDir("embed_data"); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			target := filepath.Join(workspaceDir, e.Name())
			if _, statErr := os.Stat(target); errors.Is(statErr, os.ErrNotExist) {
				if data, rErr := embeddedAssets.ReadFile("embed_data/" + e.Name()); rErr == nil {
					_ = os.WriteFile(target, data, 0o644)
				}
			}
		}
	}

	pythonBin := detectPythonBinary(installDir, dataDir)
	s := &AppServer{
		installDir:      installDir,
		dataDir:         dataDir,
		modelsDir:       modelsDir,
		workspaceDir:    workspaceDir,
		outputsDir:      outputsDir,
		runnerPath:      runnerPath,
		llamaBin:        detectLlamaBinary(installDir),
		pythonBin:       pythonBin,
		missingPackages: checkMissingPythonPackages(pythonBin),
		engineStatus:    "stopped",
		dlState:         DownloadState{Status: "idle"},
		httpClient:      &http.Client{Timeout: 5 * time.Second},
		shutdownCh:      make(chan struct{}),
	}
	s.initOTA()
	s.initHotPatch()
	s.initDrive()
	return s, nil
}

func detectLlamaBinary(installDir string) string {
	candidates := []string{
		filepath.Join(installDir, "engine", "llama", "llama-server"),
		"/opt/pypulse-analytics-ai/engine/llama/llama-server",
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("llama-server"); err == nil {
		return p
	}
	return ""
}

func detectPythonBinary(installDir string, dataDir string) string {
	candidates := []string{
		filepath.Join(dataDir, "venv", "bin", "python3"),
		filepath.Join(installDir, "runtime", "venv", "bin", "python3"),
		filepath.Join(installDir, "runtime", "python", "bin", "python3"),
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "pypulse-analytics-ai", "venv", "bin", "python3"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "share", "pypulse-analytics-ai", "venv", "bin", "python3"))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func checkMissingPythonPackages(pythonBin string) []string {
	required := []string{"numpy", "pandas", "matplotlib", "scipy", "sklearn", "openpyxl"}
	if pythonBin == "" {
		return required
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	script := `import importlib.util, json; pkgs=['numpy','pandas','matplotlib','scipy','sklearn','openpyxl']; print(json.dumps([p for p in pkgs if importlib.util.find_spec(p) is None]))`
	cmd := exec.CommandContext(ctx, pythonBin, "-c", script)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return required
	}
	var missing []string
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &missing); err != nil {
		return nil
	}
	return missing
}

func findFreePort(preferred int) (int, error) {
	if preferred > 0 {
		if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferred)); err == nil {
			ln.Close()
			return preferred, nil
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr := ln.Addr().(*net.TCPAddr)
	return addr.Port, nil
}

func sanitizeFileName(name string) (string, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\:*?"<>|`) {
		return "", fmt.Errorf("invalid filename: %q", name)
	}
	return base, nil
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var (
	pyFenceRe    = regexp.MustCompile("(?s)```(?:python|py)?\\s*\\n(.*?)```")
	thinkBlockRe = regexp.MustCompile("(?s)<think>.*?</think>")
	paramSizeRe  = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*b`)
)

func StripThinkingTags(text string) string {
	return strings.TrimSpace(thinkBlockRe.ReplaceAllString(text, ""))
}

func resolveThinkingMode(modelName string, isMobile bool) string {
	low := strings.ToLower(modelName)
	if !strings.Contains(low, "qwen3") {
		return "standard"
	}
	if isMobile {
		return "fast"
	}
	if m := paramSizeRe.FindStringSubmatch(low); len(m) > 1 {
		if sz, err := strconv.ParseFloat(m[1], 64); err == nil && sz >= 4.0 {
			return "thinking"
		}
	}
	return "fast"
}

func ExtractPythonBlocks(markdown string) []string {
	cleaned := StripThinkingTags(markdown)
	matches := pyFenceRe.FindAllStringSubmatch(cleaned, -1)
	var blocks []string
	for _, m := range matches {
		if len(m) > 1 {
			code := strings.TrimSpace(m[1])
			if code != "" {
				blocks = append(blocks, code)
			}
		}
	}
	return blocks
}

func (s *AppServer) StopLlama() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.llamaCmd != nil && s.llamaCmd.Process != nil {
		_ = s.llamaCmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func(p *os.Process) {
			_, _ = p.Wait()
			close(done)
		}(s.llamaCmd.Process)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = s.llamaCmd.Process.Kill()
			<-done
		}
	}
	s.llamaCmd = nil
	s.llamaPort = 0
	s.engineStatus = "stopped"
	s.activeModel = ""
}

func (s *AppServer) StartLlama(modelFile string, ctxSize int, threads int) error {
	cleanName, err := sanitizeFileName(modelFile)
	if err != nil {
		return err
	}
	modelPath := filepath.Join(s.modelsDir, cleanName)
	if _, err := os.Stat(modelPath); err != nil {
		return fmt.Errorf("model file not found: %s", cleanName)
	}
	if s.llamaBin == "" {
		return errors.New("llama-server binary not found in engine/llama or PATH")
	}

	s.StopLlama()

	port, err := findFreePort(0)
	if err != nil {
		return err
	}
	if ctxSize <= 0 {
		ctxSize = 8192
	}
	if threads <= 0 {
		threads = max(2, runtime.NumCPU()-1)
	}

	cmd := exec.Command(
		s.llamaBin,
		"-m", modelPath,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"-c", strconv.Itoa(ctxSize),
		"--threads", strconv.Itoa(threads),
	)
	llamaDir := filepath.Dir(s.llamaBin)
	cmd.Dir = llamaDir
	env := os.Environ()
	if existingLD := os.Getenv("LD_LIBRARY_PATH"); existingLD != "" {
		env = append(env, "LD_LIBRARY_PATH="+llamaDir+":"+existingLD)
	} else {
		env = append(env, "LD_LIBRARY_PATH="+llamaDir)
	}
	cmd.Env = env

	logFile, _ := os.OpenFile(filepath.Join(s.dataDir, "llama-server.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}

	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		s.mu.Lock()
		s.engineStatus = "error"
		s.engineError = err.Error()
		s.mu.Unlock()
		return err
	}

	s.mu.Lock()
	s.llamaCmd = cmd
	s.llamaPort = port
	s.engineStatus = "starting"
	s.activeModel = cleanName
	s.engineError = ""
	s.mu.Unlock()

	go func(c *exec.Cmd, lf *os.File) {
		waitErr := c.Wait()
		if lf != nil {
			lf.Close()
		}
		s.mu.Lock()
		if s.llamaCmd == c {
			s.llamaCmd = nil
			s.llamaPort = 0
			if s.engineStatus != "stopped" {
				s.engineStatus = "stopped"
				if waitErr != nil {
					s.engineError = fmt.Sprintf("llama-server exited: %v", waitErr)
				}
			}
		}
		s.mu.Unlock()
	}(cmd, logFile)

	healthURL := fmt.Sprintf("http://127.0.0.1:%d/health", port)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		stillSame := s.llamaCmd == cmd
		s.mu.Unlock()
		if !stillSame {
			return errors.New("llama-server terminated during startup (check llama-server.log)")
		}
		resp, err := s.httpClient.Get(healthURL)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				s.mu.Lock()
				s.engineStatus = "ready"
				s.mu.Unlock()
				return nil
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	return errors.New("timed out waiting for llama-server /health")
}

func (s *AppServer) inspectDataset(name string) (map[string]any, error) {
	clean, err := sanitizeFileName(name)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(s.workspaceDir, clean)
	if _, err := os.Stat(target); err != nil {
		return nil, err
	}
	if s.pythonBin == "" {
		return nil, errors.New("python runtime not found")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.pythonBin, s.activeRunnerPath(), "--inspect", target)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("inspect failed: %v %s", err, errBuf.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		return nil, fmt.Errorf("invalid inspect json: %w", err)
	}
	return parsed, nil
}

type ExecResult struct {
	RunID      string   `json:"runId"`
	ExitCode   int      `json:"exitCode"`
	Stdout     string   `json:"stdout"`
	Stderr     string   `json:"stderr"`
	Charts     []string `json:"charts"`
	DurationMs int64    `json:"durationMs"`
}

func (s *AppServer) executePython(code string) ExecResult {
	start := time.Now()
	runID := "run_" + randomID()
	runOutDir := filepath.Join(s.outputsDir, runID)
	_ = os.MkdirAll(runOutDir, 0o755)

	if s.pythonBin == "" {
		return ExecResult{
			RunID:    runID,
			ExitCode: 1,
			Stderr:   "Python 3 runtime was not found. Install python3 or run pypulse-setup-python.",
		}
	}

	scriptPath := filepath.Join(runOutDir, "analysis.py")
	if err := os.WriteFile(scriptPath, []byte(code), 0o644); err != nil {
		return ExecResult{RunID: runID, ExitCode: 1, Stderr: err.Error()}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.pythonBin, s.activeRunnerPath(), "--exec", scriptPath, s.workspaceDir, runOutDir)
	cmd.Env = append(os.Environ(), "PYPULSE_HOTPATCH_DIR="+s.hotpatchActiveDir())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		exitCode = 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			stderr.WriteString("\nExecution timed out after 60 seconds.")
		} else {
			stderr.WriteString("\n" + err.Error())
		}
	}

	var charts []string
	if files, rErr := os.ReadDir(runOutDir); rErr == nil {
		for _, f := range files {
			if !f.IsDir() && strings.HasSuffix(strings.ToLower(f.Name()), ".png") {
				charts = append(charts, fmt.Sprintf("/outputs/%s/%s", runID, f.Name()))
			}
		}
		sort.Strings(charts)
	}

	return ExecResult{
		RunID:      runID,
		ExitCode:   exitCode,
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		Charts:     charts,
		DurationMs: time.Since(start).Milliseconds(),
	}
}

func (s *AppServer) formatSchemaSummary(datasetNames []string) string {
	var sb strings.Builder
	if len(datasetNames) == 0 {
		return "No datasets are currently selected. You can still generate synthetic data or pure numpy/scipy/matplotlib computing scripts.\n"
	}
	sb.WriteString("Selected Datasets in Workspace:\n")
	for _, name := range datasetNames {
		info, err := s.inspectDataset(name)
		if err != nil {
			sb.WriteString(fmt.Sprintf("- %s (schema unavailable: %v)\n", name, err))
			continue
		}
		rows, _ := info["rows"]
		cols, _ := info["cols"]
		hdrRow, _ := info["headerRow"]
		sheetName, _ := info["sheetName"].(string)
		metaParts := []string{fmt.Sprintf("%v rows x %v cols", rows, cols)}
		if hdrNum, ok := hdrRow.(float64); ok && hdrNum > 0 {
			metaParts = append(metaParts, fmt.Sprintf("headerRow=%d (metadata rows above skipped automatically by load_dataset)", int(hdrNum)))
		}
		if sheetName != "" {
			metaParts = append(metaParts, fmt.Sprintf("sheet=%q", sheetName))
		}
		sb.WriteString(fmt.Sprintf("- %s (%s)\n", name, strings.Join(metaParts, ", ")))
		sb.WriteString(fmt.Sprintf("  Load with: df = load_dataset(%q)\n", name))
		if colList, ok := info["columns"].([]any); ok && len(colList) > 0 {
			var exactNames []string
			var details []string
			for _, rawCol := range colList {
				cm, ok := rawCol.(map[string]any)
				if !ok {
					continue
				}
				cName, _ := cm["name"].(string)
				cType, _ := cm["dtype"].(string)
				exactNames = append(exactNames, fmt.Sprintf("%q", cName))
				sampleStr := ""
				if samps, ok := cm["samples"].([]any); ok && len(samps) > 0 {
					sampleStr = fmt.Sprintf(", ex=%q", fmt.Sprintf("%v", samps[0]))
				}
				details = append(details, fmt.Sprintf("%q (%s%s)", cName, cType, sampleStr))
			}
			sb.WriteString(fmt.Sprintf("  Exact columns (case-sensitive): [%s]\n", strings.Join(exactNames, ", ")))
			sb.WriteString(fmt.Sprintf("  Details: %s\n", strings.Join(details, "; ")))
		}
	}
	return sb.String()
}

func (s *AppServer) buildSystemPrompt(datasetNames []string) string {
	var sb strings.Builder
	sb.WriteString("You are PyPulse Analytics AI, an expert offline Python Data Analytics & Scientific Computing coding agent running locally on Linux.\n")
	sb.WriteString("Your job is to write clean, accurate, immediately executable Python 3 code using pandas, numpy, matplotlib, scipy, scikit-learn, and the built-in `utility_analytics` helper.\n")
	sb.WriteString("Rules:\n")
	sb.WriteString("1. Put runnable Python code inside a single ```python ... ``` code block whenever data analysis, computation, ML, or visualization is requested.\n")
	sb.WriteString("2. ALWAYS load selected datasets using the built-in helper `df = load_dataset('<filename>')` so encodings, delimiters, metadata banner rows, and whitespace in column names are handled automatically.\n")
	sb.WriteString("3. For utility/smart-meter load-survey files (MSN, Meter time, Kwh, Kvah, Vr/Vy/Vb, Ir/Iy/Ib) or Feeder Master joins, you may call `analyze_load_survey(file_paths=[...], feeder_master_path=..., msn=..., feeder_code=..., use_primary=True, output_dir=OUTPUT_DIR)` from `utility_analytics` — it sorts reverse-chronological timestamps ascending, scales by Mf/i-mf/v-mf, computes Indian TOD/TOU slots (Peak 06-10 & 18-22, Normal 10-18, Off-Peak 22-06), MD, Load Factor, missing-interval & Ir=0 alerts, and exports .xlsx/.json/.png.\n")
	sb.WriteString("4. Always call plt.show() when creating matplotlib charts so the sandbox automatically captures and displays them. Use plt.tight_layout() and clear titles/axis labels.\n")
	sb.WriteString("5. Print concise numeric tables, summary statistics, and key findings to stdout.\n")
	sb.WriteString("6. NEVER invent column names. Copy column names verbatim from the exact column list below.\n\n")
	sb.WriteString(s.formatSchemaSummary(datasetNames))
	return sb.String()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *AppServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st := EngineState{
		Status:          s.engineStatus,
		EngineType:      "llama.cpp",
		ActiveModel:     s.activeModel,
		LlamaPort:       s.llamaPort,
		LlamaBinary:     s.llamaBin,
		PythonBinary:    s.pythonBin,
		DataDir:         s.dataDir,
		MissingPackages: s.missingPackages,
		Error:           s.engineError,
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"os":     runtime.GOOS,
		"arch":   runtime.GOARCH,
		"engine": st,
	})
}

func (s *AppServer) handleRuntimeCheck(w http.ResponseWriter, r *http.Request) {
	py := detectPythonBinary(s.installDir, s.dataDir)
	missing := checkMissingPythonPackages(py)
	s.mu.Lock()
	s.pythonBin = py
	s.missingPackages = missing
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              len(missing) == 0,
		"pythonBinary":    py,
		"missingPackages": missing,
	})
}

func (s *AppServer) handleModels(w http.ResponseWriter, r *http.Request) {
	localFiles := map[string]int64{}
	if entries, err := os.ReadDir(s.modelsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".gguf") {
				if info, iErr := e.Info(); iErr == nil {
					localFiles[e.Name()] = info.Size()
				}
			}
		}
	}

	type CatalogView struct {
		CatalogModel
		Installed bool  `json:"installed"`
		SizeBytes int64 `json:"sizeBytes"`
	}
	var catalog []CatalogView
	seen := map[string]bool{}
	for _, m := range defaultCatalog {
		sz, ok := localFiles[m.FileName]
		seen[m.FileName] = true
		catalog = append(catalog, CatalogView{
			CatalogModel: m,
			Installed:    ok,
			SizeBytes:    sz,
		})
	}
	for fn, sz := range localFiles {
		if !seen[fn] {
			catalog = append(catalog, CatalogView{
				CatalogModel: CatalogModel{
					ID:          fn,
					Name:        fn + " (Custom Local GGUF)",
					FileName:    fn,
					SizeLabel:   fmt.Sprintf("%.1f MB", float64(sz)/(1024*1024)),
					MinRAM:      "Local File",
					Description: "User-provided GGUF file in models/ directory.",
				},
				Installed: true,
				SizeBytes: sz,
			})
		}
	}

	var ollamaModels []string
	if resp, err := s.httpClient.Get("http://127.0.0.1:11434/api/tags"); err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var tags struct {
				Models []struct {
					Name string `json:"name"`
				} `json:"models"`
			}
			if json.NewDecoder(resp.Body).Decode(&tags) == nil {
				for _, m := range tags.Models {
					ollamaModels = append(ollamaModels, m.Name)
				}
			}
		}
	}

	s.mu.Lock()
	dl := s.dlState
	activeModel := s.activeModel
	engineStatus := s.engineStatus
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"catalog":      catalog,
		"ollamaModels": ollamaModels,
		"download":     dl,
		"activeModel":  activeModel,
		"engineStatus": engineStatus,
	})
}

func (s *AppServer) handleDownloadModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		ModelID string `json:"modelId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	var target *CatalogModel
	for i := range defaultCatalog {
		if defaultCatalog[i].ID == req.ModelID {
			target = &defaultCatalog[i]
			break
		}
	}
	if target == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "model not found in catalog"})
		return
	}

	s.mu.Lock()
	if s.dlState.Active {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another download is already active"})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.dlCancel = cancel
	s.dlState = DownloadState{
		Active:   true,
		ModelID:  target.ID,
		FileName: target.FileName,
		Status:   "downloading",
	}
	s.mu.Unlock()

	go s.runDownload(ctx, *target)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "modelId": target.ID})
}

func (s *AppServer) runDownload(ctx context.Context, model CatalogModel) {
	finalPath := filepath.Join(s.modelsDir, model.FileName)
	partPath := finalPath + ".part"

	var existing int64
	if info, err := os.Stat(partPath); err == nil {
		existing = info.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, model.URL, nil)
	if err != nil {
		s.finishDownload("error", err.Error())
		return
	}
	if existing > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
	}

	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		s.finishDownload("error", err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		existing = 0
		resp.Body.Close()
		req, _ = http.NewRequestWithContext(ctx, http.MethodGet, model.URL, nil)
		resp, err = client.Do(req)
		if err != nil {
			s.finishDownload("error", err.Error())
			return
		}
		defer resp.Body.Close()
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		s.finishDownload("error", fmt.Sprintf("HTTP %d from model host", resp.StatusCode))
		return
	}

	flags := os.O_CREATE | os.O_WRONLY
	if resp.StatusCode == http.StatusPartialContent {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
		existing = 0
	}

	out, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		s.finishDownload("error", err.Error())
		return
	}

	total := resp.ContentLength
	if total > 0 && resp.StatusCode == http.StatusPartialContent {
		total += existing
	}

	buf := make([]byte, 64*1024)
	downloaded := existing
	lastUpdate := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				out.Close()
				s.finishDownload("error", wErr.Error())
				return
			}
			downloaded += int64(n)
			if time.Since(lastUpdate) > 150*time.Millisecond {
				pct := 0
				if total > 0 {
					pct = int((downloaded * 100) / total)
				}
				s.mu.Lock()
				s.dlState.Downloaded = downloaded
				s.dlState.Total = total
				s.dlState.Percent = pct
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
				s.finishDownload("cancelled", "")
			} else {
				s.finishDownload("error", readErr.Error())
			}
			return
		}
	}
	out.Close()

	if err := os.Rename(partPath, finalPath); err != nil {
		s.finishDownload("error", err.Error())
		return
	}
	s.mu.Lock()
	s.dlState.Active = false
	s.dlState.Downloaded = downloaded
	s.dlState.Total = downloaded
	s.dlState.Percent = 100
	s.dlState.Status = "completed"
	s.dlState.Error = ""
	s.mu.Unlock()
}

func (s *AppServer) finishDownload(status, errMsg string) {
	s.mu.Lock()
	s.dlState.Active = false
	s.dlState.Status = status
	s.dlState.Error = errMsg
	s.mu.Unlock()
}

func (s *AppServer) handleCancelDownload(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cancel := s.dlCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *AppServer) handleEngineStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		FileName string `json:"fileName"`
		CtxSize  int    `json:"ctxSize"`
		Threads  int    `json:"threads"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.StartLlama(req.FileName, req.CtxSize, req.Threads); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": req.FileName})
}

func (s *AppServer) handleEngineStop(w http.ResponseWriter, r *http.Request) {
	s.StopLlama()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *AppServer) handleDatasets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		entries, err := os.ReadDir(s.workspaceDir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		type DatasetItem struct {
			Name      string `json:"name"`
			SizeBytes int64  `json:"sizeBytes"`
		}
		var items []DatasetItem
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".csv" || ext == ".tsv" || ext == ".json" || ext == ".xlsx" {
				if info, iErr := e.Info(); iErr == nil {
					items = append(items, DatasetItem{Name: e.Name(), SizeBytes: info.Size()})
				}
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		writeJSON(w, http.StatusOK, map[string]any{"datasets": items})

	case http.MethodPost:
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		defer file.Close()
		clean, err := sanitizeFileName(header.Filename)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		dest := filepath.Join(s.workspaceDir, clean)
		out, err := os.Create(dest)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if _, err := io.Copy(out, file); err != nil {
			out.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		out.Close()
		schema, _ := s.inspectDataset(clean)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": clean, "schema": schema})

	case http.MethodDelete:
		clean, err := sanitizeFileName(r.URL.Query().Get("name"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := os.Remove(filepath.Join(s.workspaceDir, clean)); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "unsupported method"})
	}
}

func (s *AppServer) handleInspectDataset(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	info, err := s.inspectDataset(name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *AppServer) handleExecute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	res := s.executePython(req.Code)
	writeJSON(w, http.StatusOK, res)
}

type ChatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func sendSSE(w http.ResponseWriter, flusher http.Flusher, event string, data any) {
	b, _ := json.Marshal(data)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(b))
	flusher.Flush()
}

func (s *AppServer) streamCompletion(ctx context.Context, endpoint string, modelName string, msgs []ChatMsg, temp float64, onToken func(string)) (string, error) {
	payload := map[string]any{
		"messages":    msgs,
		"temperature": temp,
		"stream":      true,
		"max_tokens":  2048,
	}
	if modelName != "" {
		payload["model"] = modelName
	}
	bodyBytes, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 0}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("model endpoint HTTP %d: %s", resp.StatusCode, string(errBody))
	}

	var full strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if raw == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(raw), &chunk) == nil && len(chunk.Choices) > 0 {
			tok := chunk.Choices[0].Delta.Content
			if tok == "" {
				tok = chunk.Choices[0].Message.Content
			}
			if tok != "" {
				full.WriteString(tok)
				onToken(tok)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return full.String(), err
	}
	return full.String(), nil
}

func (s *AppServer) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Messages         []ChatMsg `json:"messages"`
		SelectedDatasets []string  `json:"selectedDatasets"`
		EngineMode       string    `json:"engineMode"` // llama_cpp, ollama, custom
		CustomURL        string    `json:"customUrl"`
		ModelName        string    `json:"modelName"`
		AutoRun          bool      `json:"autoRun"`
		AutoFix          bool      `json:"autoFix"`
		Temperature      float64   `json:"temperature"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	var endpoint string
	switch req.EngineMode {
	case "ollama":
		endpoint = "http://127.0.0.1:11434/v1/chat/completions"
	case "custom":
		base := strings.TrimRight(req.CustomURL, "/")
		if !strings.HasSuffix(base, "/chat/completions") {
			base += "/v1/chat/completions"
		}
		endpoint = base
	default:
		s.mu.Lock()
		port := s.llamaPort
		status := s.engineStatus
		s.mu.Unlock()
		if status != "ready" || port == 0 {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Local GGUF model is not loaded. Download & load a model from Model Hub first, or switch to Ollama."})
			return
		}
		endpoint = fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port)
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	temp := req.Temperature
	if temp <= 0 {
		temp = 0.2
	}

	sysPrompt := s.buildSystemPrompt(req.SelectedDatasets)
	activeModelLabel := req.ModelName
	if activeModelLabel == "" {
		s.mu.Lock()
		activeModelLabel = s.activeModel
		s.mu.Unlock()
	}
	thinkingMode := resolveThinkingMode(activeModelLabel, false)
	convo := make([]ChatMsg, 0, len(req.Messages)+1)
	if thinkingMode == "fast" {
		sysPrompt += "\n/no_think\n"
	}
	convo = append(convo, ChatMsg{Role: "system", Content: sysPrompt})
	convo = append(convo, req.Messages...)
	sendSSE(w, flusher, "meta", map[string]string{"thinkingMode": thinkingMode, "model": activeModelLabel})

	reply, err := s.streamCompletion(r.Context(), endpoint, req.ModelName, convo, temp, func(tok string) {
		sendSSE(w, flusher, "token", map[string]string{"token": tok})
	})
	if err != nil {
		sendSSE(w, flusher, "error", map[string]string{"error": err.Error()})
		return
	}

	blocks := ExtractPythonBlocks(reply)
	sendSSE(w, flusher, "assistant_done", map[string]any{"content": reply, "codeBlocks": blocks, "thinkingMode": thinkingMode})

	if req.AutoRun && len(blocks) > 0 {
		code := blocks[len(blocks)-1]
		execRes := s.executePython(code)
		sendSSE(w, flusher, "execution", map[string]any{"code": code, "result": execRes, "attempt": 1})

		if req.AutoFix && execRes.ExitCode != 0 {
			schemaSummary := s.formatSchemaSummary(req.SelectedDatasets)
			for attempt := 2; attempt <= 3 && execRes.ExitCode != 0; attempt++ {
				sendSSE(w, flusher, "fix_start", map[string]any{"attempt": attempt, "stderr": execRes.Stderr})
				convo = append(convo, ChatMsg{Role: "assistant", Content: StripThinkingTags(reply)})
				convo = append(convo, ChatMsg{
					Role: "user",
					Content: fmt.Sprintf(
						"The Python code failed with exit code %d.\nError:\n```\n%s\n```\n%s\nFix the bug (load files via `load_dataset('<filename>')` and use ONLY exact column names shown above) and provide the complete corrected script in a single ```python ... ``` block.",
						execRes.ExitCode, execRes.Stderr, schemaSummary,
					),
				})
				reply, err = s.streamCompletion(r.Context(), endpoint, req.ModelName, convo, 0.15, func(tok string) {
					sendSSE(w, flusher, "token", map[string]string{"token": tok})
				})
				if err != nil {
					sendSSE(w, flusher, "error", map[string]string{"error": err.Error()})
					break
				}
				fixBlocks := ExtractPythonBlocks(reply)
				sendSSE(w, flusher, "assistant_done", map[string]any{"content": reply, "codeBlocks": fixBlocks, "thinkingMode": thinkingMode})
				if len(fixBlocks) == 0 {
					break
				}
				code = fixBlocks[len(fixBlocks)-1]
				execRes = s.executePython(code)
				sendSSE(w, flusher, "execution", map[string]any{"code": code, "result": execRes, "attempt": attempt})
			}
		}
	}
	sendSSE(w, flusher, "done", map[string]bool{"ok": true})
}

func (s *AppServer) handleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	go func() {
		time.Sleep(150 * time.Millisecond)
		s.shutdownOnce.Do(func() { close(s.shutdownCh) })
	}()
}

func (s *AppServer) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/runtime/check", s.handleRuntimeCheck)
	mux.HandleFunc("/api/models", s.handleModels)
	mux.HandleFunc("/api/models/download", s.handleDownloadModel)
	mux.HandleFunc("/api/models/download/cancel", s.handleCancelDownload)
	mux.HandleFunc("/api/engine/start", s.handleEngineStart)
	mux.HandleFunc("/api/engine/stop", s.handleEngineStop)
	mux.HandleFunc("/api/datasets", s.handleDatasets)
	mux.HandleFunc("/api/datasets/inspect", s.handleInspectDataset)
	mux.HandleFunc("/api/execute", s.handleExecute)
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/api/shutdown", s.handleShutdown)
	mux.HandleFunc("/api/ota/status", s.handleOTAStatus)
	mux.HandleFunc("/api/ota/config", s.handleOTAConfig)
	mux.HandleFunc("/api/ota/check", s.handleOTACheck)
	mux.HandleFunc("/api/ota/download", s.handleOTADownload)
	mux.HandleFunc("/api/ota/cancel", s.handleOTACancel)
	mux.HandleFunc("/api/ota/apply", s.handleOTAApply)
	mux.HandleFunc("/api/hotpatch/status", s.handleHotPatchStatus)
	mux.HandleFunc("/api/hotpatch/check", s.handleHotPatchCheck)
	mux.HandleFunc("/api/hotpatch/apply", s.handleHotPatchApply)
	mux.HandleFunc("/api/hotpatch/rollback", s.handleHotPatchRollback)
	mux.HandleFunc("/api/tou/config", s.handleTOUConfig)
	mux.HandleFunc("/api/tou/report", s.handleTOUReport)
	mux.HandleFunc("/api/drive/status", s.handleDriveStatus)
	mux.HandleFunc("/api/drive/config", s.handleDriveConfig)
	mux.HandleFunc("/api/drive/auth/start", s.handleDriveAuthStart)
	mux.HandleFunc("/api/drive/auth/logout", s.handleDriveLogout)
	mux.HandleFunc("/api/drive/sync-master", s.handleDriveSyncMaster)
	mux.HandleFunc("/api/drive/search-master", s.handleDriveSearchMaster)
	mux.HandleFunc("/api/drive/report", s.handleDriveReport)

	mux.Handle("/outputs/", http.StripPrefix("/outputs/", http.FileServer(http.Dir(s.outputsDir))))
	mux.Handle("/workspace/", http.StripPrefix("/workspace/", http.FileServer(http.Dir(s.workspaceDir))))

	webFS, _ := fs.Sub(embeddedAssets, "web")
	mux.Handle("/", s.webOverlayHandler(webFS))
	return mux
}

func launchLinuxAppWindow(url string) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return
	}
	appBrowsers := []string{"chromium", "chromium-browser", "google-chrome", "brave-browser", "microsoft-edge"}
	for _, bin := range appBrowsers {
		if path, err := exec.LookPath(bin); err == nil {
			cmd := exec.Command(path, "--app="+url, "--window-size=1360,880")
			if cmd.Start() == nil {
				return
			}
		}
	}
	if xdgOpen, err := exec.LookPath("xdg-open"); err == nil {
		_ = exec.Command(xdgOpen, url).Start()
	}
}

func main() {
	portFlag := flag.Int("port", 8765, "HTTP port")
	lanFlag := flag.Bool("lan", false, "Listen on all interfaces for LAN access")
	noBrowser := flag.Bool("no-browser", false, "Do not automatically open desktop window")
	dataDirFlag := flag.String("data-dir", "", "Writable directory for models, datasets, outputs, and Python venv")
	flag.Parse()

	exePath, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	installDir := filepath.Dir(exePath)
	if strings.Contains(installDir, os.TempDir()) || strings.Contains(installDir, "go-build") {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			installDir = wd
		}
	}

	dataDir := ResolveDataDir(installDir, *dataDirFlag)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatalf("Failed to create data directory %s: %v", dataDir, err)
	}

	logFile, _ := os.OpenFile(filepath.Join(dataDir, "pypulse-analytics-ai.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if logFile != nil {
		log.SetOutput(io.MultiWriter(os.Stderr, logFile))
		defer logFile.Close()
	}

	srv, err := NewAppServer(installDir, dataDir)
	if err != nil {
		log.Fatalf("Failed to initialize server: %v", err)
	}
	srv.startAutoOTACheck()
	srv.startAutoHotPatchCheck()

	// Auto-load first available .gguf model in models/ in background
	go func() {
		if entries, err := os.ReadDir(srv.modelsDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".gguf") {
					log.Printf("Auto-loading local model: %s", e.Name())
					if startErr := srv.StartLlama(e.Name(), 8192, 0); startErr != nil {
						log.Printf("Auto-load failed: %v", startErr)
					}
					break
				}
			}
		}
	}()

	port, err := findFreePort(*portFlag)
	if err != nil {
		log.Fatal(err)
	}
	bindHost := "127.0.0.1"
	if *lanFlag {
		bindHost = "0.0.0.0"
	}
	addr := fmt.Sprintf("%s:%d", bindHost, port)
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: srv.Router(),
	}

	go func() {
		log.Printf("PyPulse Analytics AI (Linux) listening on http://127.0.0.1:%d (installDir=%s, dataDir=%s)", port, installDir, dataDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server error: %v", err)
		}
	}()

	if !*noBrowser {
		go func() {
			time.Sleep(350 * time.Millisecond)
			launchLinuxAppWindow(fmt.Sprintf("http://127.0.0.1:%d", port))
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sigCh:
	case <-srv.shutdownCh:
	}

	log.Println("Shutting down PyPulse Analytics AI...")
	srv.StopLlama()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
