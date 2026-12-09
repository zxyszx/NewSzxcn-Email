package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Polling this endpoint never contacts GitHub or starts an update.
func (a *App) handleSystemUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if user := currentUser(r); user == nil || user.Role != "admin" {
		respondError(w, http.StatusForbidden, "system administrator required")
		return
	}
	current := strings.TrimSpace(a.config().AppVersion)
	if current == "" {
		current = BuildVersion
	}
	result := struct {
		CurrentVersion string    `json:"currentVersion"`
		Stage          string    `json:"stage"`
		StartedAt      time.Time `json:"startedAt"`
		Message        string    `json:"message"`
	}{CurrentVersion: current, Stage: "unknown", Message: "暂时无法获取更新进度，正在核对运行版本"}
	w.Header().Set("Cache-Control", "no-store")
	parsed, err := url.Parse(strings.TrimSpace(a.config().UpdateServiceURL))
	if err == nil && parsed.Host != "" && (parsed.Scheme == "http" || parsed.Scheme == "https") && a.updateEnabled() {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, parsed.String(), nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(a.config().UpdateServiceToken))
			client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				var status struct {
					Stage     string    `json:"stage"`
					StartedAt time.Time `json:"startedAt"`
					Message   string    `json:"message"`
				}
				if resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&status) == nil {
					switch status.Stage {
					case "idle", "preparing", "pulling", "restarting", "checking", "rolling_back", "failed", "completed":
						result.Stage, result.StartedAt, result.Message = status.Stage, status.StartedAt, status.Message
					}
				}
			}
		}
	}
	a.updateDispatchMu.RLock()
	if a.updateDispatchFailed && a.updateDispatchStarted.After(result.StartedAt) && (result.Stage == "idle" || result.Stage == "unknown" || result.Stage == "completed" || result.Stage == "failed") {
		result.Stage, result.StartedAt, result.Message = "failed", a.updateDispatchStarted, "更新服务未接受请求，请检查更新服务配置和服务器日志"
	}
	a.updateDispatchMu.RUnlock()
	respondJSON(w, http.StatusOK, result)
}
