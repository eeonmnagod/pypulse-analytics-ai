package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultDriveFolderID = "1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj"
	googleAuthURL        = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL       = "https://oauth2.googleapis.com/token"
	googleRevokeURL      = "https://oauth2.googleapis.com/revoke"
	googleDriveAPIBase   = "https://www.googleapis.com/drive/v3"
	driveReadOnlyScope   = "https://www.googleapis.com/auth/drive.readonly"
)

type DriveConfig struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
	FolderID     string `json:"folderId"`
}

type DriveTokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken,omitempty"`
	ExpiresAt    int64  `json:"expiresAt"` // unix seconds
	Email        string `json:"email,omitempty"`
	DisplayName  string `json:"displayName,omitempty"`
}

type DriveMasterMeta struct {
	SourceFile             string `json:"sourceFile"`
	LocalPath              string `json:"localPath"`
	ReportDownloadDateTime string `json:"reportDownloadDateTime"`
	OfficeName             string `json:"officeName"`
	TotalFeeders           int    `json:"totalFeeders"`
	SyncedAt               string `json:"syncedAt"`
}

type DriveState struct {
	Config      DriveConfig
	Tokens      *DriveTokens
	MasterMeta  *DriveMasterMeta
	AuthPending bool
	LastAuthURL string
	AuthError   string
	oauthSrv    *http.Server
}

type FeederMasterEntry struct {
	FeederCode     string  `json:"feederCode"`
	FeederName     string  `json:"feederName"`
	MSN            string  `json:"msn"`
	SubstationCode string  `json:"substationCode"`
	SubstationName string  `json:"substationName"`
	Region         string  `json:"region"`
	Circle         string  `json:"circle"`
	Division       string  `json:"division"`
	Zone           string  `json:"zone"`
	Mf             float64 `json:"mf"`
	IMf            float64 `json:"iMf"`
	VMf            float64 `json:"vMf"`
	Mode           string  `json:"mode"`
	VoltageLevel   string  `json:"voltageLevel"`
	Category       string  `json:"category"`
}

type FeederMasterIndex struct {
	SourceFile             string              `json:"sourceFile"`
	ReportDownloadDateTime string              `json:"reportDownloadDateTime"`
	OfficeName             string              `json:"officeName"`
	TotalFeeders           int                 `json:"totalFeeders"`
	Feeders                []FeederMasterEntry `json:"feeders"`
}

func (s *AppServer) driveConfigPath() string {
	return filepath.Join(s.stateDir(), "drive_config.json")
}

func (s *AppServer) driveTokensPath() string {
	return filepath.Join(s.stateDir(), "drive_tokens.json")
}

func (s *AppServer) driveCacheDir() string {
	return filepath.Join(s.stateDir(), "drive_cache")
}

func (s *AppServer) driveMasterMetaPath() string {
	return filepath.Join(s.driveCacheDir(), "feeder_master_meta.json")
}

func (s *AppServer) driveMasterIndexPath() string {
	return filepath.Join(s.driveCacheDir(), "feeder_master_index.json")
}

func (s *AppServer) initDrive() {
	cfg := DriveConfig{FolderID: DefaultDriveFolderID}
	if b, err := os.ReadFile(s.driveConfigPath()); err == nil {
		_ = json.Unmarshal(b, &cfg)
		if strings.TrimSpace(cfg.FolderID) == "" {
			cfg.FolderID = DefaultDriveFolderID
		}
	}
	var tokens *DriveTokens
	if b, err := os.ReadFile(s.driveTokensPath()); err == nil {
		var t DriveTokens
		if json.Unmarshal(b, &t) == nil && (t.AccessToken != "" || t.RefreshToken != "") {
			tokens = &t
		}
	}
	var meta *DriveMasterMeta
	if b, err := os.ReadFile(s.driveMasterMetaPath()); err == nil {
		var m DriveMasterMeta
		if json.Unmarshal(b, &m) == nil && m.TotalFeeders > 0 {
			meta = &m
		}
	}
	s.mu.Lock()
	s.drive = DriveState{
		Config:     cfg,
		Tokens:     tokens,
		MasterMeta: meta,
	}
	s.mu.Unlock()
}

func (s *AppServer) saveDriveConfigLocked() error {
	b, err := json.MarshalIndent(s.drive.Config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.driveConfigPath(), b, 0o600)
}

func (s *AppServer) saveDriveTokensLocked() error {
	if s.drive.Tokens == nil {
		_ = os.Remove(s.driveTokensPath())
		return nil
	}
	b, err := json.MarshalIndent(s.drive.Tokens, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.driveTokensPath(), b, 0o600)
}

func generatePKCE() (verifier, challenge, state string, err error) {
	vBytes := make([]byte, 32)
	if _, err = rand.Read(vBytes); err != nil {
		return "", "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(vBytes)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	sBytes := make([]byte, 16)
	if _, err = rand.Read(sBytes); err != nil {
		return "", "", "", err
	}
	state = base64.RawURLEncoding.EncodeToString(sBytes)
	return verifier, challenge, state, nil
}

func openSystemBrowser(targetURL string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("cmd", "/c", "start", "", targetURL).Start()
	default:
		if xdg, err := exec.LookPath("xdg-open"); err == nil {
			_ = exec.Command(xdg, targetURL).Start()
		}
	}
}

func extractFolderID(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return DefaultDriveFolderID
	}
	if idx := strings.Index(trimmed, "/folders/"); idx >= 0 {
		rest := trimmed[idx+len("/folders/"):]
		for i, ch := range rest {
			if ch == '?' || ch == '/' || ch == '#' || ch == '&' {
				return rest[:i]
			}
		}
		return rest
	}
	return trimmed
}

func (s *AppServer) exchangeOAuthCode(ctx context.Context, cfg DriveConfig, code, verifier, redirectURI string) (*DriveTokens, error) {
	form := url.Values{}
	form.Set("client_id", cfg.ClientID)
	if strings.TrimSpace(cfg.ClientSecret) != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	form.Set("code", code)
	form.Set("code_verifier", verifier)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", redirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token exchange failed (HTTP %d): %s", resp.StatusCode, string(body))
	}
	var tr struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, err
	}
	tokens := &DriveTokens{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		ExpiresAt:    time.Now().Unix() + tr.ExpiresIn,
	}
	if email, name, aErr := fetchDriveUser(ctx, tokens.AccessToken); aErr == nil {
		tokens.Email = email
		tokens.DisplayName = name
	}
	return tokens, nil
}

func fetchDriveUser(ctx context.Context, accessToken string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleDriveAPIBase+"/about?fields=user(emailAddress,displayName)", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out struct {
		User struct {
			EmailAddress string `json:"emailAddress"`
			DisplayName  string `json:"displayName"`
		} `json:"user"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", err
	}
	return out.User.EmailAddress, out.User.DisplayName, nil
}

func (s *AppServer) ensureValidDriveToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	cfg := s.drive.Config
	var tok DriveTokens
	hasTok := s.drive.Tokens != nil
	if hasTok {
		tok = *s.drive.Tokens
	}
	s.mu.Unlock()
	if !hasTok {
		return "", errors.New("not signed in to Google Drive; open Google Drive settings and sign in first")
	}
	if tok.AccessToken != "" && time.Now().Unix()+60 < tok.ExpiresAt {
		return tok.AccessToken, nil
	}
	if tok.RefreshToken == "" {
		return "", errors.New("Google Drive session expired; please sign in again")
	}

	form := url.Values{}
	form.Set("client_id", cfg.ClientID)
	if strings.TrimSpace(cfg.ClientSecret) != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	form.Set("refresh_token", tok.RefreshToken)
	form.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token refresh failed (HTTP %d): %s", resp.StatusCode, string(body))
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tr); err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.drive.Tokens != nil {
		s.drive.Tokens.AccessToken = tr.AccessToken
		s.drive.Tokens.ExpiresAt = time.Now().Unix() + tr.ExpiresIn
		_ = s.saveDriveTokensLocked()
	}
	s.mu.Unlock()
	return tr.AccessToken, nil
}

type driveFileItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	ModifiedTime string `json:"modifiedTime"`
	Size         string `json:"size"`
}

func driveSearchFiles(ctx context.Context, accessToken, query, orderBy string, maxResults int) ([]driveFileItem, error) {
	if maxResults <= 0 {
		maxResults = 30
	}
	var results []driveFileItem
	pageToken := ""
	client := &http.Client{Timeout: 25 * time.Second}
	for len(results) < maxResults {
		pageSize := maxResults - len(results)
		if pageSize > 100 {
			pageSize = 100
		}
		params := url.Values{}
		params.Set("q", query)
		params.Set("pageSize", fmt.Sprintf("%d", pageSize))
		params.Set("fields", "nextPageToken,files(id,name,mimeType,modifiedTime,size)")
		params.Set("supportsAllDrives", "true")
		params.Set("includeItemsFromAllDrives", "true")
		if orderBy != "" {
			params.Set("orderBy", orderBy)
		}
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleDriveAPIBase+"/files?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("Drive search HTTP %d: %s", resp.StatusCode, string(body))
		}
		var page struct {
			NextPageToken string          `json:"nextPageToken"`
			Files         []driveFileItem `json:"files"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, err
		}
		results = append(results, page.Files...)
		if page.NextPageToken == "" || len(page.Files) == 0 {
			break
		}
		pageToken = page.NextPageToken
	}
	return results, nil
}

func driveDownloadFile(ctx context.Context, accessToken, fileID, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	dlURL := fmt.Sprintf("%s/files/%s?alt=media&supportsAllDrives=true", googleDriveAPIBase, url.PathEscape(fileID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := (&http.Client{Timeout: 90 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("Drive download HTTP %d: %s", resp.StatusCode, string(body))
	}
	tmp := destPath + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	out.Close()
	return os.Rename(tmp, destPath)
}

func escapeDriveQuery(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

func (s *AppServer) readMasterIndex() (*FeederMasterIndex, error) {
	b, err := os.ReadFile(s.driveMasterIndexPath())
	if err != nil {
		return nil, err
	}
	var idx FeederMasterIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, err
	}
	return &idx, nil
}

func (s *AppServer) handleDriveStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	cfg := s.drive.Config
	signedIn := s.drive.Tokens != nil && (s.drive.Tokens.AccessToken != "" || s.drive.Tokens.RefreshToken != "")
	email := ""
	name := ""
	if s.drive.Tokens != nil {
		email = s.drive.Tokens.Email
		name = s.drive.Tokens.DisplayName
	}
	meta := s.drive.MasterMeta
	pending := s.drive.AuthPending
	authURL := s.drive.LastAuthURL
	authErr := s.drive.AuthError
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"config": map[string]any{
			"clientId":        cfg.ClientID,
			"hasClientSecret": strings.TrimSpace(cfg.ClientSecret) != "",
			"folderId":        cfg.FolderID,
		},
		"signedIn":    signedIn,
		"email":       email,
		"displayName": name,
		"masterMeta":  meta,
		"authPending": pending,
		"authUrl":     authURL,
		"authError":   authErr,
	})
}

func (s *AppServer) handleDriveConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
		KeepSecret   bool   `json:"keepSecret"`
		FolderID     string `json:"folderId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	s.drive.Config.ClientID = strings.TrimSpace(req.ClientID)
	if !req.KeepSecret || strings.TrimSpace(req.ClientSecret) != "" {
		s.drive.Config.ClientSecret = strings.TrimSpace(req.ClientSecret)
	}
	s.drive.Config.FolderID = extractFolderID(req.FolderID)
	err := s.saveDriveConfigLocked()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "folderId": s.drive.Config.FolderID})
}

func (s *AppServer) handleDriveAuthStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	s.mu.Lock()
	cfg := s.drive.Config
	oldSrv := s.drive.oauthSrv
	s.mu.Unlock()
	if strings.TrimSpace(cfg.ClientID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Enter your Google Cloud Desktop OAuth Client ID and save settings first."})
		return
	}
	if oldSrv != nil {
		_ = oldSrv.Close()
	}

	verifier, challenge, state, err := generatePKCE()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", port)

	params := url.Values{}
	params.Set("client_id", cfg.ClientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("scope", driveReadOnlyScope)
	params.Set("access_type", "offline")
	params.Set("prompt", "consent")
	params.Set("state", state)
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	authURL := googleAuthURL + "?" + params.Encode()

	mux := http.NewServeMux()
	cbSrv := &http.Server{Handler: mux}
	doneCh := make(chan struct{}, 1)

	mux.HandleFunc("/oauth/callback", func(rw http.ResponseWriter, req *http.Request) {
		defer func() {
			select {
			case doneCh <- struct{}{}:
			default:
			}
		}()
		q := req.URL.Query()
		if q.Get("state") != state {
			s.mu.Lock()
			s.drive.AuthPending = false
			s.drive.AuthError = "OAuth state mismatch."
			s.mu.Unlock()
			http.Error(rw, "State mismatch. Please retry sign-in.", http.StatusBadRequest)
			return
		}
		if errParam := q.Get("error"); errParam != "" {
			s.mu.Lock()
			s.drive.AuthPending = false
			s.drive.AuthError = "Google sign-in cancelled/denied: " + errParam
			s.mu.Unlock()
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = rw.Write([]byte("<html><body style='font-family:sans-serif;padding:32px;background:#0d1117;color:#e6edf3'><h2>Sign-in cancelled</h2><p>You can close this tab and return to PyPulse Analytics AI.</p></body></html>"))
			return
		}
		code := q.Get("code")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		tokens, exErr := s.exchangeOAuthCode(ctx, cfg, code, verifier, redirectURI)
		s.mu.Lock()
		s.drive.AuthPending = false
		if exErr != nil {
			s.drive.AuthError = exErr.Error()
			s.mu.Unlock()
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprintf(rw, "<html><body style='font-family:sans-serif;padding:32px;background:#0d1117;color:#e6edf3'><h2>Sign-in failed</h2><p>%s</p></body></html>", exErr.Error())
			return
		}
		s.drive.Tokens = tokens
		s.drive.AuthError = ""
		_ = s.saveDriveTokensLocked()
		s.mu.Unlock()
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = rw.Write([]byte("<html><body style='font-family:sans-serif;padding:32px;background:#0d1117;color:#e6edf3'><h2>Connected to Google Drive!</h2><p>You can close this tab and return to PyPulse Analytics AI.</p></body></html>"))
	})

	s.mu.Lock()
	s.drive.oauthSrv = cbSrv
	s.drive.AuthPending = true
	s.drive.LastAuthURL = authURL
	s.drive.AuthError = ""
	s.mu.Unlock()

	go func() {
		_ = cbSrv.Serve(ln)
	}()
	go func() {
		select {
		case <-doneCh:
			time.Sleep(500 * time.Millisecond)
		case <-time.After(3 * time.Minute):
			s.mu.Lock()
			if s.drive.oauthSrv == cbSrv {
				s.drive.AuthPending = false
				s.drive.AuthError = "Sign-in timed out after 3 minutes."
			}
			s.mu.Unlock()
		}
		_ = cbSrv.Close()
		s.mu.Lock()
		if s.drive.oauthSrv == cbSrv {
			s.drive.oauthSrv = nil
		}
		s.mu.Unlock()
	}()

	openSystemBrowser(authURL)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "authUrl": authURL})
}

func (s *AppServer) handleDriveLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	s.mu.Lock()
	tok := s.drive.Tokens
	s.drive.Tokens = nil
	s.drive.AuthPending = false
	s.drive.AuthError = ""
	_ = s.saveDriveTokensLocked()
	s.mu.Unlock()

	if tok != nil && tok.AccessToken != "" {
		go func(token string) {
			form := url.Values{}
			form.Set("token", token)
			req, err := http.NewRequest(http.MethodPost, googleRevokeURL, strings.NewReader(form.Encode()))
			if err == nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
				if err == nil {
					resp.Body.Close()
				}
			}
		}(tok.AccessToken)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *AppServer) handleDriveSyncMaster(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	token, err := s.ensureValidDriveToken(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	folderID := s.drive.Config.FolderID
	s.mu.Unlock()
	if folderID == "" {
		folderID = DefaultDriveFolderID
	}

	q := fmt.Sprintf("'%s' in parents and trashed = false and mimeType = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' and name contains 'Feeder Master'", escapeDriveQuery(folderID))
	files, err := driveSearchFiles(r.Context(), token, q, "modifiedTime desc", 10)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if len(files) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "No 'Feeder Master*.xlsx' file found in the Drive folder."})
		return
	}
	chosen := files[0]
	safeName, _ := sanitizeFileName(chosen.Name)
	localPath := filepath.Join(s.driveCacheDir(), safeName)
	if err := driveDownloadFile(r.Context(), token, chosen.ID, localPath); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	// Copy to workspace so the AI agent can also inspect it
	wsDest := filepath.Join(s.workspaceDir, safeName)
	if data, rErr := os.ReadFile(localPath); rErr == nil {
		_ = os.WriteFile(wsDest, data, 0o644)
	}

	meta, err := s.parseFeederMasterFile(r.Context(), localPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	s.drive.MasterMeta = meta
	s.mu.Unlock()
	if b, mErr := json.MarshalIndent(meta, "", "  "); mErr == nil {
		_ = os.WriteFile(s.driveMasterMetaPath(), b, 0o644)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "masterMeta": meta})
}

func (s *AppServer) parseFeederMasterFile(ctx context.Context, localPath string) (*DriveMasterMeta, error) {
	if s.pythonBin == "" {
		return nil, errors.New("python runtime not found")
	}
	uaPath := s.activeUtilityAnalyticsPath()
	outIdx := s.driveMasterIndexPath()
	cmd := exec.CommandContext(ctx, s.pythonBin, uaPath, "parse-master", "--input", localPath, "--output", outIdx)
	configureHiddenCmd(cmd)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed parsing Feeder Master: %v %s", err, errBuf.String())
	}
	var parsed struct {
		OK                     bool   `json:"ok"`
		SourceFile             string `json:"sourceFile"`
		ReportDownloadDateTime string `json:"reportDownloadDateTime"`
		OfficeName             string `json:"officeName"`
		TotalFeeders           int    `json:"totalFeeders"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &parsed); err != nil {
		return nil, fmt.Errorf("invalid parse-master output: %w", err)
	}
	return &DriveMasterMeta{
		SourceFile:             parsed.SourceFile,
		LocalPath:              localPath,
		ReportDownloadDateTime: parsed.ReportDownloadDateTime,
		OfficeName:             parsed.OfficeName,
		TotalFeeders:           parsed.TotalFeeders,
		SyncedAt:               time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *AppServer) handleDriveSearchMaster(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	idx, err := s.readMasterIndex()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"matches": []FeederMasterEntry{}, "hasIndex": false})
		return
	}
	var matches []FeederMasterEntry
	for _, f := range idx.Feeders {
		if q == "" ||
			strings.Contains(strings.ToLower(f.FeederCode), q) ||
			strings.Contains(strings.ToLower(f.MSN), q) ||
			strings.Contains(strings.ToLower(f.FeederName), q) ||
			strings.Contains(strings.ToLower(f.SubstationName), q) {
			matches = append(matches, f)
			if len(matches) >= 25 {
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches, "hasIndex": true, "totalFeeders": idx.TotalFeeders})
}

func (s *AppServer) handleDriveReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Query            string    `json:"query"`
		DateFrom         string    `json:"dateFrom"`
		DateTo           string    `json:"dateTo"`
		UsePrimary       *bool     `json:"usePrimary"`
		IncludeSecondary bool      `json:"includeSecondary"`
		TOUSlots         []TOUSlot `json:"touSlots"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Enter an MSN or Feeder Code."})
		return
	}
	token, err := s.ensureValidDriveToken(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	folderID := s.drive.Config.FolderID
	masterMeta := s.drive.MasterMeta
	s.mu.Unlock()
	if folderID == "" {
		folderID = DefaultDriveFolderID
	}

	targetMSN := ""
	targetFeederCode := ""
	masterPath := ""
	if masterMeta != nil && masterMeta.LocalPath != "" {
		if _, stErr := os.Stat(masterMeta.LocalPath); stErr == nil {
			masterPath = masterMeta.LocalPath
		}
	}
	if idx, iErr := s.readMasterIndex(); iErr == nil {
		qLow := strings.ToLower(query)
		for _, f := range idx.Feeders {
			if strings.ToLower(f.FeederCode) == qLow || strings.ToLower(f.MSN) == qLow {
				targetMSN = strings.ToUpper(f.MSN)
				targetFeederCode = f.FeederCode
				break
			}
		}
	}
	if targetMSN == "" {
		// Treat user input directly as MSN (fallback search)
		targetMSN = strings.ToUpper(query)
	}

	// Targeted fullText search across the 10,613-file folder (never downloads the whole folder!)
	dq := fmt.Sprintf("'%s' in parents and trashed = false and mimeType = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' and fullText contains '%s'",
		escapeDriveQuery(folderID), escapeDriveQuery(targetMSN))
	files, err := driveSearchFiles(r.Context(), token, dq, "modifiedTime desc", 30)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	// Prefer LsCount / Load Survey files if mixed with summary reports
	var selected []driveFileItem
	for _, f := range files {
		nl := strings.ToLower(f.Name)
		if strings.Contains(nl, "lscount") || strings.Contains(nl, "load") || strings.Contains(nl, "ip ls") {
			selected = append(selected, f)
		}
	}
	if len(selected) == 0 {
		for _, f := range files {
			if !strings.Contains(strings.ToLower(f.Name), "feeder master") {
				selected = append(selected, f)
			}
		}
	}
	if len(selected) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": fmt.Sprintf("No load-survey .xlsx files found in Drive containing %q.", targetMSN),
		})
		return
	}
	// Download up to 12 most recent matching files (cached by file ID)
	if len(selected) > 12 {
		selected = selected[:12]
	}

	var localPaths []string
	var wsNames []string
	filesCacheDir := filepath.Join(s.driveCacheDir(), "files")
	for _, f := range selected {
		safeName, _ := sanitizeFileName(f.Name)
		cached := filepath.Join(filesCacheDir, f.ID+"_"+safeName)
		if _, stErr := os.Stat(cached); stErr != nil {
			if dlErr := driveDownloadFile(r.Context(), token, f.ID, cached); dlErr != nil {
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": dlErr.Error()})
				return
			}
		}
		localPaths = append(localPaths, cached)
		wsDest := filepath.Join(s.workspaceDir, safeName)
		if data, rErr := os.ReadFile(cached); rErr == nil {
			_ = os.WriteFile(wsDest, data, 0o644)
			wsNames = append(wsNames, safeName)
		}
	}

	usePrimary := true
	if req.UsePrimary != nil {
		usePrimary = *req.UsePrimary
	}
	report, err := s.runTOUReport(r.Context(), localPaths, masterPath, targetMSN, targetFeederCode, req.DateFrom, req.DateTo, req.TOUSlots, usePrimary, req.IncludeSecondary, nil, wsNames)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	report["matchedFiles"] = wsNames
	writeJSON(w, http.StatusOK, report)
}
