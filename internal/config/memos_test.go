package config

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

func envFrom(m map[string]string) EnvGetter {
	return func(k string) string { return m[k] }
}

func resetOnce() {
	deprecatedOnce = sync.Once{}
	bothSetOnce = sync.Once{}
}

func validEnv() map[string]string {
	return map[string]string{
		"MEMOS_BASE_URL": "http://192.168.123.16:5230/",
		"MEMOS_TOKEN":    "memos_pat_secret_value",
	}
}

func TestLoadMemosConfigDefaults(t *testing.T) {
	cfg, err := LoadMemosConfigFrom(envFrom(validEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.BaseURL != "http://192.168.123.16:5230" {
		t.Errorf("BaseURL = %q, want trailing slash stripped", cfg.BaseURL)
	}
	if cfg.Token != "memos_pat_secret_value" {
		t.Errorf("Token not loaded")
	}
	if cfg.OutputDir != "/output" {
		t.Errorf("OutputDir = %q, want /output", cfg.OutputDir)
	}
	if cfg.MemosDir != "9.Archive/Memos" {
		t.Errorf("MemosDir = %q", cfg.MemosDir)
	}
	if cfg.TZ != "Asia/Shanghai" || cfg.Location == nil || cfg.Location.String() != "Asia/Shanghai" {
		t.Errorf("TZ/Location = %q/%v", cfg.TZ, cfg.Location)
	}
	if cfg.PageSize != 100 || !cfg.Backfill || cfg.OverwriteExisting || cfg.DownloadAttachments {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.Timeout != 30*time.Second || cfg.MaxRetries != 3 || cfg.Creator != "" {
		t.Errorf("unexpected timeout/retries/creator: %+v", cfg)
	}
}

func TestLoadMemosConfigLegacyAPI(t *testing.T) {
	resetOnce()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(discard)

	env := map[string]string{
		"MEMOS_API":   "http://10.191.147.1:5230/api/v1/memo?x=1",
		"MEMOS_TOKEN": "old-jwt-token",
	}
	cfg, err := LoadMemosConfigFrom(envFrom(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.BaseURL != "http://10.191.147.1:5230" {
		t.Errorf("BaseURL = %q, want scheme://host:port", cfg.BaseURL)
	}
	if !strings.Contains(buf.String(), "[DEPRECATED] MEMOS_API 已废弃，请改用 MEMOS_BASE_URL") {
		t.Errorf("deprecated warning missing, got %q", buf.String())
	}
	if strings.Contains(buf.String(), "old-jwt-token") {
		t.Errorf("token leaked in log")
	}
}

func TestLoadMemosConfigBothBaseURLAndLegacy(t *testing.T) {
	resetOnce()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(discard)

	env := validEnv()
	env["MEMOS_API"] = "http://10.191.147.1:5230/api/v1/memo"
	cfg, err := LoadMemosConfigFrom(envFrom(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.BaseURL != "http://192.168.123.16:5230" {
		t.Errorf("BaseURL = %q, want MEMOS_BASE_URL to win", cfg.BaseURL)
	}
}

func TestLoadMemosConfigInvalidValues(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(m map[string]string)
		wantSub string
	}{
		{"missing token", func(m map[string]string) { delete(m, "MEMOS_TOKEN") }, "未配置 MEMOS_TOKEN"},
		{"missing base url", func(m map[string]string) { delete(m, "MEMOS_BASE_URL") }, "未配置 MEMOS_BASE_URL"},
		{"base url has /api", func(m map[string]string) { m["MEMOS_BASE_URL"] = "http://h:5230/api" }, "MEMOS_BASE_URL 非法"},
		{"base url has /api/v1", func(m map[string]string) { m["MEMOS_BASE_URL"] = "http://h:5230/api/v1" }, "MEMOS_BASE_URL 非法"},
		{"base url no scheme", func(m map[string]string) { m["MEMOS_BASE_URL"] = "192.168.123.16:5230" }, "MEMOS_BASE_URL 非法"},
		{"page size too small", func(m map[string]string) { m["MEMOS_PAGE_SIZE"] = "0" }, "MEMOS_PAGE_SIZE"},
		{"page size too large", func(m map[string]string) { m["MEMOS_PAGE_SIZE"] = "1001" }, "MEMOS_PAGE_SIZE"},
		{"invalid bool", func(m map[string]string) { m["MEMOS_BACKFILL"] = "yes-please" }, "MEMOS_BACKFILL"},
		{"invalid timeout", func(m map[string]string) { m["MEMOS_TIMEOUT_SECONDS"] = "0" }, "MEMOS_TIMEOUT_SECONDS"},
		{"invalid retries", func(m map[string]string) { m["MEMOS_MAX_RETRIES"] = "-1" }, "MEMOS_MAX_RETRIES"},
		{"invalid tz", func(m map[string]string) { m["TZ"] = "Mars/Phobos" }, "TZ 时区"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			tc.mutate(env)
			_, err := LoadMemosConfigFrom(envFrom(env))
			if err == nil {
				t.Fatalf("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want contains %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestLoadMemosConfigOverrides(t *testing.T) {
	env := validEnv()
	env["MEMOS_PAGE_SIZE"] = "1000"
	env["MEMOS_BACKFILL"] = "false"
	env["MEMOS_OVERWRITE_EXISTING"] = "true"
	env["MEMOS_DOWNLOAD_ATTACHMENTS"] = "true"
	env["MEMOS_CREATOR"] = "users/1"
	env["MEMOS_TIMEOUT_SECONDS"] = "5"
	env["MEMOS_MAX_RETRIES"] = "0"
	env["OUTPUT_DIR"] = "/vault"
	env["MEMOS_DIR"] = "/9.Archive/Memos/"
	cfg, err := LoadMemosConfigFrom(envFrom(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PageSize != 1000 || cfg.Backfill || !cfg.OverwriteExisting || !cfg.DownloadAttachments ||
		cfg.Creator != "users/1" || cfg.Timeout != 5*time.Second || cfg.MaxRetries != 0 ||
		cfg.OutputDir != "/vault" || cfg.MemosDir != "9.Archive/Memos" {
		t.Errorf("unexpected config: %+v", cfg)
	}
}

func TestMaskToken(t *testing.T) {
	if got := MaskToken("memos_pat_abcdef123456"); got != "memos_pat_***" {
		t.Errorf("MaskToken PAT = %q", got)
	}
	if got := MaskToken("eyJhbGciOiJIUzI1NiJ9.payload.sig"); got != "***" {
		t.Errorf("MaskToken JWT = %q", got)
	}
	if got := MaskToken(""); got != "" {
		t.Errorf("MaskToken empty = %q", got)
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

var discard = discardWriter{}
