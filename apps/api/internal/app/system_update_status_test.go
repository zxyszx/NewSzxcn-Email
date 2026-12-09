package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpdateStatusProxyAndAuthorization(t *testing.T) {
	var requests int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("invalid upstream request")
		}
		io.WriteString(w, `{"stage":"failed","startedAt":"2026-12-10T00:00:00Z","message":"下载新版本失败"}`)
	}))
	defer upstream.Close()
	a := &App{cfg: Config{AppVersion: "v1.2.104", UpdateServiceURL: upstream.URL, UpdateServiceToken: "private-token", ReleaseAPIURL: "http://invalid.test"}}
	for _, role := range []string{"", "user", "admin"} {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/system/update/status", nil)
		if role != "" {
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, &User{Role: role}))
		}
		w := httptest.NewRecorder()
		a.handleSystemUpdateStatus(w, req)
		if role != "admin" {
			if w.Code != http.StatusForbidden {
				t.Fatalf("role %s status %d", role, w.Code)
			}
			continue
		}
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got["currentVersion"] != "v1.2.104" || got["stage"] != "failed" || got["message"] != "下载新版本失败" {
			t.Fatalf("status %v", got)
		}
		if strings.Contains(w.Body.String(), "private-token") {
			t.Fatal("exposed token")
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("status may be cached")
		}
	}
	if requests != 1 {
		t.Fatalf("unauthorized upstream calls: %d", requests)
	}
}

func TestUpdateStatusOlderUpdaterAndDispatchFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) }))
	defer upstream.Close()
	a := &App{cfg: Config{AppVersion: "v1.2.104", UpdateServiceURL: upstream.URL, UpdateServiceToken: "private-token"}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/system/update/status", nil)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, &User{Role: "admin"}))
	w := httptest.NewRecorder()
	a.handleSystemUpdateStatus(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"stage":"unknown"`) || !strings.Contains(w.Body.String(), `"currentVersion":"v1.2.104"`) {
		t.Fatal(w.Body.String())
	}
	a.updateDispatchStarted, a.updateDispatchFailed = time.Now(), true
	w = httptest.NewRecorder()
	a.handleSystemUpdateStatus(w, req)
	if !strings.Contains(w.Body.String(), `"stage":"failed"`) {
		t.Fatal(w.Body.String())
	}
}
