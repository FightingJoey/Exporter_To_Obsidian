package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"exporter-to-obsidian/internal/types"
)

const testPAT = "memos_pat_unit_test_secret"

func newTestClient(t *testing.T, srv *httptest.Server) *MemosClient {
	t.Helper()
	c := NewMemosClient(srv.URL, testPAT, 5*time.Second, 3)
	c.retryBaseDelay = time.Millisecond
	c.sleep = func(time.Duration) {}
	return c
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestFetchAllPaginationAuthAndDedup(t *testing.T) {
	var mu sync.Mutex
	var pageTokens []string
	var pageSizes []string
	var filters []string
	var orderBys []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/memos" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testPAT {
			t.Errorf("Authorization = %q", got)
		}
		if strings.Contains(r.URL.RawQuery, testPAT) || strings.Contains(r.RequestURI, testPAT) {
			t.Errorf("token leaked into URL: %s", r.RequestURI)
		}

		mu.Lock()
		pageTokens = append(pageTokens, r.URL.Query().Get("pageToken"))
		pageSizes = append(pageSizes, r.URL.Query().Get("pageSize"))
		filters = append(filters, r.URL.Query().Get("filter"))
		orderBys = append(orderBys, r.URL.Query().Get("orderBy"))
		mu.Unlock()

		switch r.URL.Query().Get("pageToken") {
		case "":
			writeJSON(w, types.MemosListResponse{
				Memos: []types.Memos{
					{Name: "memos/1", Content: "a", State: "NORMAL", CreateTime: "2026-12-31T02:00:00Z"},
					{Name: "memos/2", Content: "b", State: "NORMAL", CreateTime: "2026-12-31T01:00:00Z"},
					{Name: "memos/archived", Content: "x", State: "ARCHIVED", CreateTime: "2026-12-31T01:00:00Z"},
				},
				NextPageToken: "t1",
			})
		case "t1":
			writeJSON(w, types.MemosListResponse{
				Memos: []types.Memos{
					{Name: "memos/2", Content: "b-dup", State: "NORMAL", CreateTime: "2026-12-31T01:00:00Z"},
					{Name: "memos/3", Content: "c", State: "NORMAL", CreateTime: "2026-12-30T02:00:00Z"},
					{Name: "memos/child", Content: "c", State: "NORMAL", Parent: "memos/1", CreateTime: "2026-12-30T02:00:00Z"},
				},
				NextPageToken: "t2",
			})
		case "t2":
			writeJSON(w, types.MemosListResponse{
				Memos: []types.Memos{
					{Name: "memos/4", Content: "d", State: "", CreateTime: "2026-12-29T02:00:00Z"},
					{Name: "memos/5", Content: "e", State: "NORMAL", CreateTime: "2026-12-28T02:00:00Z"},
				},
				NextPageToken: "",
			})
		default:
			t.Errorf("unexpected pageToken %q", r.URL.Query().Get("pageToken"))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	res, err := c.FetchAll(2, "")
	if err != nil {
		t.Fatalf("FetchAll error: %v", err)
	}
	if res.Pages != 3 {
		t.Errorf("Pages = %d, want 3", res.Pages)
	}
	if len(res.Memos) != 5 {
		t.Fatalf("len(Memos) = %d, want 5 (dedup + top-level normal)", len(res.Memos))
	}
	if res.Fetched != 7 {
		t.Errorf("Fetched = %d, want 7 (unique raw memos before filtering)", res.Fetched)
	}
	names := make([]string, len(res.Memos))
	for i, m := range res.Memos {
		names[i] = m.Name
	}
	wantNames := []string{"memos/1", "memos/2", "memos/3", "memos/4", "memos/5"}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Errorf("names = %v, want %v (dedup keeps first occurrence)", names, wantNames)
	}
	if got := res.Memos[1].Content; got != "b" {
		t.Errorf("duplicate memo content = %q, want first page value b", got)
	}
	if strings.Join(pageTokens, ",") != ",t1,t2" {
		t.Errorf("pageTokens = %v", pageTokens)
	}
	for _, ps := range pageSizes {
		if ps != "2" {
			t.Errorf("pageSize = %q, want 2", ps)
		}
	}
	for _, f := range filters {
		if f != "parent == null" {
			t.Errorf("filter = %q, want parent == null", f)
		}
	}
	for _, ob := range orderBys {
		if ob != "create_time desc" {
			t.Errorf("orderBy = %q", ob)
		}
	}
}

func TestFetchAllCreatorFilter(t *testing.T) {
	var gotFilter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotFilter = r.URL.Query().Get("filter")
		writeJSON(w, types.MemosListResponse{})
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.FetchAll(100, "users/1"); err != nil {
		t.Fatalf("FetchAll error: %v", err)
	}
	want := `parent == null && creator == "users/1"`
	if gotFilter != want {
		t.Errorf("filter = %q, want %q", gotFilter, want)
	}
}

func TestFetchAllNoRetryOnAuthNotFoundGone(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusUnauthorized, `{"code":16,"message":"authentication required"}`, "Memos 认证失败(401)：MEMOS_TOKEN 无效或已过期，请在 Memos「设置 → Access Tokens」重新生成 PAT 并更新配置"},
		{http.StatusForbidden, `{"code":7,"message":"permission denied"}`, "Memos 权限不足(403)：permission denied"},
		{http.StatusNotFound, `{"code":5,"message":"not found"}`, "接口 404，请检查 MEMOS_BASE_URL 是否指向正确的 Memos 实例"},
		{http.StatusGone, `{"message":"API v1 has been removed"}`, "接口已废弃(410)，当前版本仍调用旧 API，请升级 exporter"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("status_%d", tc.status), func(t *testing.T) {
			hits := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewMemosClient(srv.URL, testPAT, 5*time.Second, 3)
			sleeps := 0
			c.sleep = func(time.Duration) { sleeps++ }

			_, err := c.FetchAll(100, "")
			if err == nil {
				t.Fatalf("expected error")
			}
			if err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err.Error(), tc.want)
			}
			if hits != 1 {
				t.Errorf("hits = %d, want 1 (must not retry)", hits)
			}
			if sleeps != 0 {
				t.Errorf("sleeps = %d, want 0", sleeps)
			}
			if strings.Contains(err.Error(), testPAT) {
				t.Errorf("token leaked in error")
			}
		})
	}
}

func TestFetchAllRetryOn429RespectsRetryAfter(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"code":8,"message":"resource exhausted"}`))
	}))
	defer srv.Close()

	c := NewMemosClient(srv.URL, testPAT, 5*time.Second, 3)
	c.retryBaseDelay = time.Millisecond
	var sleeps []time.Duration
	c.sleep = func(d time.Duration) { sleeps = append(sleeps, d) }

	_, err := c.FetchAll(100, "")
	if err == nil {
		t.Fatal("expected error")
	}
	if hits != 4 {
		t.Errorf("hits = %d, want 4 (1 + 3 retries)", hits)
	}
	if len(sleeps) != 3 {
		t.Fatalf("sleeps = %v, want 3 entries", sleeps)
	}
	for i, d := range sleeps {
		if d != 2*time.Second {
			t.Errorf("sleep[%d] = %v, want 2s (Retry-After)", i, d)
		}
	}
	if !strings.Contains(err.Error(), "已重试 3 次") || !strings.Contains(err.Error(), "429") {
		t.Errorf("error = %q", err.Error())
	}
	if strings.Contains(err.Error(), testPAT) {
		t.Errorf("token leaked in error")
	}
}

func TestFetchAllRetryOn5xxExponentialBackoff(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`internal error`))
	}))
	defer srv.Close()

	c := NewMemosClient(srv.URL, testPAT, 5*time.Second, 3)
	c.retryBaseDelay = time.Second
	var sleeps []time.Duration
	c.sleep = func(d time.Duration) { sleeps = append(sleeps, d) }

	_, err := c.FetchAll(100, "")
	if err == nil {
		t.Fatal("expected error")
	}
	if hits != 4 {
		t.Errorf("hits = %d, want 4", hits)
	}
	wantSleeps := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	if fmt.Sprint(sleeps) != fmt.Sprint(wantSleeps) {
		t.Errorf("sleeps = %v, want %v", sleeps, wantSleeps)
	}
	if !strings.Contains(err.Error(), "/api/memos") {
		t.Errorf("error should contain URL: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should contain status: %q", err.Error())
	}
}

func TestFetchAllRetryThenSucceed(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		writeJSON(w, types.MemosListResponse{Memos: []types.Memos{{Name: "memos/1", Content: "ok", State: "NORMAL"}}})
	}))
	defer srv.Close()

	c := NewMemosClient(srv.URL, testPAT, 5*time.Second, 3)
	c.retryBaseDelay = time.Second
	var sleeps []time.Duration
	c.sleep = func(d time.Duration) { sleeps = append(sleeps, d) }

	res, err := c.FetchAll(100, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hits != 3 || len(res.Memos) != 1 {
		t.Errorf("hits = %d, memos = %d", hits, len(res.Memos))
	}
	if fmt.Sprint(sleeps) != fmt.Sprint([]time.Duration{time.Second, 2 * time.Second}) {
		t.Errorf("sleeps = %v", sleeps)
	}
}

func TestFetchAllJSONParseError(t *testing.T) {
	longBody := "not-json-" + strings.Repeat("x", 500)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(longBody))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.FetchAll(100, "")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "解析 Memos 响应失败（状态码 200）") {
		t.Errorf("error = %q", err.Error())
	}
	if !strings.Contains(err.Error(), "not-json-") {
		t.Errorf("error should include response snippet: %q", err.Error())
	}
	if len([]rune(err.Error())) > 300 {
		t.Errorf("response snippet not truncated: len=%d", len([]rune(err.Error())))
	}
}

func TestFetchAllPaginationGuards(t *testing.T) {
	t.Run("repeated token", func(t *testing.T) {
		hits := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			writeJSON(w, types.MemosListResponse{
				Memos:         []types.Memos{{Name: fmt.Sprintf("memos/%d", hits), State: "NORMAL"}},
				NextPageToken: "same-token",
			})
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		_, err := c.FetchAll(100, "")
		if err == nil || !strings.Contains(err.Error(), "分页 token 重复出现") {
			t.Fatalf("error = %v, want repeated token error", err)
		}
		if hits != 2 {
			t.Errorf("hits = %d, want 2", hits)
		}
	})

	t.Run("empty page with token", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, types.MemosListResponse{Memos: []types.Memos{}, NextPageToken: "t1"})
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		_, err := c.FetchAll(100, "")
		if err == nil || !strings.Contains(err.Error(), "空页") {
			t.Fatalf("error = %v, want empty page error", err)
		}
	})

	t.Run("max pages truncates with warning", func(t *testing.T) {
		hits := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			writeJSON(w, types.MemosListResponse{
				Memos:         []types.Memos{{Name: fmt.Sprintf("memos/%d", hits), State: "NORMAL"}},
				NextPageToken: fmt.Sprintf("t%d", hits),
			})
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		c.maxPages = 2
		res, err := c.FetchAll(100, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if hits != 2 || res.Pages != 2 || len(res.Memos) != 2 {
			t.Errorf("hits=%d pages=%d memos=%d", hits, res.Pages, len(res.Memos))
		}
	})

	t.Run("max memos truncates", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, types.MemosListResponse{
				Memos: []types.Memos{
					{Name: "m1", State: "NORMAL"},
					{Name: "m2", State: "NORMAL"},
					{Name: "m3", State: "NORMAL"},
				},
				NextPageToken: "t1",
			})
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		c.maxMemos = 2
		res, err := c.FetchAll(100, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Fetched != 2 || len(res.Memos) != 2 || res.Pages != 1 {
			t.Errorf("fetched=%d memos=%d pages=%d", res.Fetched, len(res.Memos), res.Pages)
		}
	})
}

func TestDownloadAttachment(t *testing.T) {
	t.Run("success with escaped path and bearer", func(t *testing.T) {
		hits := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			if r.URL.Path != "/file/attachments/uid123/a b.jpg" {
				t.Errorf("path = %q", r.URL.Path)
			}
			if r.URL.EscapedPath() != "/file/attachments/uid123/a%20b.jpg" {
				t.Errorf("escaped path = %q", r.URL.EscapedPath())
			}
			if got := r.Header.Get("Authorization"); got != "Bearer "+testPAT {
				t.Errorf("Authorization = %q", got)
			}
			_, _ = w.Write([]byte("imagedata"))
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		data, err := c.DownloadAttachment("uid123", "a b.jpg")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(data) != "imagedata" || hits != 1 {
			t.Errorf("data=%q hits=%d", data, hits)
		}
	})

	t.Run("401 stops further attempts this round", func(t *testing.T) {
		hits := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":16,"message":"authentication required"}`))
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		_, err := c.DownloadAttachment("uid1", "a.jpg")
		if !errors.Is(err, ErrAttachmentUnauthorized) {
			t.Fatalf("err = %v, want ErrAttachmentUnauthorized", err)
		}
		_, err = c.DownloadAttachment("uid2", "b.jpg")
		if !errors.Is(err, ErrAttachmentUnauthorized) {
			t.Fatalf("second err = %v, want ErrAttachmentUnauthorized", err)
		}
		if hits != 1 {
			t.Errorf("hits = %d, want 1 (should not retry after 401)", hits)
		}
	})

	t.Run("500 returns descriptive error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
		}))
		defer srv.Close()

		c := newTestClient(t, srv)
		_, err := c.DownloadAttachment("uid1", "a.jpg")
		if err == nil || !strings.Contains(err.Error(), "状态码 500") || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestBuildMemosFilter(t *testing.T) {
	if got := BuildMemosFilter(" users/1 "); got != `parent == null && creator == "users/1"` {
		t.Errorf("filter = %q", got)
	}
	if got := BuildMemosFilter(""); got != "parent == null" {
		t.Errorf("filter = %q", got)
	}
}

func TestParseRetryAfter(t *testing.T) {
	if d, ok := parseRetryAfter("3"); !ok || d != 3*time.Second {
		t.Errorf("seconds: d=%v ok=%v", d, ok)
	}
	if _, ok := parseRetryAfter("garbage"); ok {
		t.Errorf("garbage should not parse")
	}
	future := time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat)
	if d, ok := parseRetryAfter(future); !ok || d <= 0 || d > 3*time.Second {
		t.Errorf("http-date: d=%v ok=%v", d, ok)
	}
}
