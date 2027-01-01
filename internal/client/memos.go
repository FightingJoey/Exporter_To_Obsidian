package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"exporter-to-obsidian/internal/types"
)

const (
	defaultMemosTimeout     = 30 * time.Second
	defaultMemosMaxRetries  = 3
	defaultMemosMaxPages    = 200
	defaultMemosMaxRecords  = 10000
	responseSnippetRunes    = 200
	maxBackoffDelay         = 30 * time.Second
	defaultRetryBaseDelay   = 1 * time.Second
	memosListPath           = "/api/memos"
	memosAttachmentBasePath = "/file/attachments"
)

// ErrAttachmentUnauthorized 表示附件下载返回 401/403（本轮后续不再尝试）
var ErrAttachmentUnauthorized = errors.New("附件下载未授权")

// MemosFetchResult 表示一次完整分页拉取的结果
type MemosFetchResult struct {
	// Memos 为过滤后的顶层 NORMAL Memos
	Memos []types.Memos
	// Pages 为实际请求的页数
	Pages int
	// Fetched 为去重后的原始 Memos 条数（过滤前）
	Fetched int
}

// MemosClient Memos 26.x REST API 客户端
type MemosClient struct {
	baseURL        string
	token          string
	httpClient     *http.Client
	maxRetries     int
	retryBaseDelay time.Duration
	sleep          func(time.Duration)
	maxPages       int
	maxMemos       int

	attachmentAuthFailed bool
}

// NewMemosClient 创建 Memos 客户端。baseURL 为 scheme://host[:port]（不含 /api）。
func NewMemosClient(baseURL, token string, timeout time.Duration, maxRetries int) *MemosClient {
	if timeout <= 0 {
		timeout = defaultMemosTimeout
	}
	if maxRetries < 0 {
		maxRetries = 0
	}
	return &MemosClient{
		baseURL:        strings.TrimRight(baseURL, "/"),
		token:          token,
		httpClient:     &http.Client{Timeout: timeout},
		maxRetries:     maxRetries,
		retryBaseDelay: defaultRetryBaseDelay,
		sleep:          time.Sleep,
		maxPages:       defaultMemosMaxPages,
		maxMemos:       defaultMemosMaxRecords,
	}
}

// BuildMemosFilter 构造 CEL 过滤表达式
func BuildMemosFilter(creator string) string {
	filter := "parent == null"
	if c := strings.TrimSpace(creator); c != "" {
		filter += fmt.Sprintf(" && creator == %q", c)
	}
	return filter
}

// BuildListMemosURL 构造分页列表请求 URL
func (c *MemosClient) buildListURL(pageSize int, creator, pageToken string) string {
	q := url.Values{}
	q.Set("pageSize", strconv.Itoa(pageSize))
	q.Set("orderBy", "create_time desc")
	q.Set("filter", BuildMemosFilter(creator))
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	return c.baseURL + memosListPath + "?" + q.Encode()
}

// FetchAll 分页拉取全部顶层 Memos，按 name 去重并过滤 state/顶层。
// 任意一页失败即返回错误（调用方不得写入半份文件）。
func (c *MemosClient) FetchAll(pageSize int, creator string) (*MemosFetchResult, error) {
	if pageSize <= 0 {
		pageSize = 100
	}
	result := &MemosFetchResult{}
	seenNames := make(map[string]struct{})
	seenTokens := make(map[string]struct{})
	raw := make([]types.Memos, 0, 64)
	pageToken := ""

	for page := 1; ; page++ {
		if page > c.maxPages {
			log.Printf("[WARN] Memos 分页达到上限 %d 页，已截断", c.maxPages)
			break
		}
		if pageToken != "" {
			if _, dup := seenTokens[pageToken]; dup {
				return nil, fmt.Errorf("拉取 Memos 失败：分页 token 重复出现，已终止以避免死循环")
			}
			seenTokens[pageToken] = struct{}{}
		}

		reqURL := c.buildListURL(pageSize, creator, pageToken)
		body, status, err := c.doRequest(reqURL, "Memos 列表")
		if err != nil {
			return nil, err
		}

		var resp types.MemosListResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, fmt.Errorf("解析 Memos 响应失败（状态码 %d）：%s", status, snippet(body))
		}
		result.Pages = page

		if len(resp.Memos) == 0 && resp.NextPageToken != "" {
			return nil, fmt.Errorf("拉取 Memos 失败：第 %d 页返回空页但仍带有 nextPageToken，已终止以避免死循环", page)
		}

		for _, m := range resp.Memos {
			if m.Name != "" {
				if _, dup := seenNames[m.Name]; dup {
					continue
				}
				seenNames[m.Name] = struct{}{}
			}
			raw = append(raw, m)
		}
		result.Fetched = len(raw)

		if len(raw) >= c.maxMemos {
			log.Printf("[WARN] Memos 数量达到上限 %d 条，已截断", c.maxMemos)
			raw = raw[:c.maxMemos]
			result.Fetched = len(raw)
			break
		}

		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}

	result.Memos = FilterTopLevelNormal(raw)
	return result, nil
}

// FilterTopLevelNormal 过滤出 state == NORMAL 且 parent 为空的顶层 Memos（state 为空按 NORMAL 处理）
func FilterTopLevelNormal(memos []types.Memos) []types.Memos {
	out := make([]types.Memos, 0, len(memos))
	for _, m := range memos {
		if m.Parent != "" {
			continue
		}
		if m.State != "" && m.State != "NORMAL" {
			continue
		}
		out = append(out, m)
	}
	return out
}

// doRequest 发起 GET 请求，按 FR-2/FR-5 规则重试并分类报错
func (c *MemosClient) doRequest(rawURL, desc string) ([]byte, int, error) {
	attempts := c.maxRetries + 1
	var lastErr error

	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, 0, fmt.Errorf("构造请求失败（%s）: %v", desc, err)
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("请求 %s 失败: %v", rawURL, err)
			if attempt < attempts-1 {
				c.sleep(c.backoff(attempt))
				continue
			}
			return nil, 0, fmt.Errorf("请求 %s 失败（已重试 %d 次）: %v", rawURL, c.maxRetries, err)
		}

		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("读取 %s 响应失败: %v", rawURL, readErr)
			if attempt < attempts-1 {
				c.sleep(c.backoff(attempt))
				continue
			}
			return nil, 0, fmt.Errorf("读取 %s 响应失败（已重试 %d 次）: %v", rawURL, c.maxRetries, readErr)
		}

		status := resp.StatusCode
		switch {
		case status >= 200 && status < 300:
			return body, status, nil

		case status == http.StatusUnauthorized:
			return nil, status, errors.New("Memos 认证失败(401)：MEMOS_TOKEN 无效或已过期，请在 Memos「设置 → Access Tokens」重新生成 PAT 并更新配置")

		case status == http.StatusForbidden:
			return nil, status, fmt.Errorf("Memos 权限不足(403)：%s", apiErrorMessage(body))

		case status == http.StatusNotFound:
			return nil, status, errors.New("接口 404，请检查 MEMOS_BASE_URL 是否指向正确的 Memos 实例")

		case status == http.StatusGone:
			return nil, status, errors.New("接口已废弃(410)，当前版本仍调用旧 API，请升级 exporter")

		case status == http.StatusTooManyRequests || status >= 500:
			lastErr = fmt.Errorf("请求 %s 返回状态码 %d: %s", rawURL, status, snippet(body))
			if attempt < attempts-1 {
				delay := c.backoff(attempt)
				if ra, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
					delay = ra
				}
				log.Printf("[WARN] %s，%s 后重试（第 %d/%d 次）", lastErr, delay, attempt+1, c.maxRetries)
				c.sleep(delay)
				continue
			}
			return nil, status, fmt.Errorf("请求 %s 失败（已重试 %d 次）: %v", rawURL, c.maxRetries, lastErr)

		default:
			return nil, status, fmt.Errorf("Memos 请求失败（状态码 %d）：%s", status, apiErrorMessage(body))
		}
	}
	return nil, 0, lastErr
}

// DownloadAttachment 下载单个附件二进制内容。
// 401/403 会返回 ErrAttachmentUnauthorized，且本轮后续调用直接返回该错误，不再请求。
func (c *MemosClient) DownloadAttachment(uid, filename string) ([]byte, error) {
	if c.attachmentAuthFailed {
		return nil, ErrAttachmentUnauthorized
	}
	rawURL := fmt.Sprintf("%s%s/%s/%s", c.baseURL, memosAttachmentBasePath, url.PathEscape(uid), url.PathEscape(filename))
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造附件下载请求失败: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "*/*")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载附件 %s 失败: %v", filename, err)
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, fmt.Errorf("读取附件 %s 失败: %v", filename, readErr)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		return body, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		c.attachmentAuthFailed = true
		return nil, ErrAttachmentUnauthorized
	default:
		return nil, fmt.Errorf("下载附件 %s 失败（状态码 %d）：%s", filename, resp.StatusCode, snippet(body))
	}
}

func (c *MemosClient) backoff(attempt int) time.Duration {
	base := c.retryBaseDelay
	if base <= 0 {
		base = defaultRetryBaseDelay
	}
	delay := base << attempt
	if delay > maxBackoffDelay {
		delay = maxBackoffDelay
	}
	return delay
}

func parseRetryAfter(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

func apiErrorMessage(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &e); err == nil && strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	return snippet(body)
}

func snippet(body []byte) string {
	s := []rune(strings.TrimSpace(string(body)))
	if len(s) > responseSnippetRunes {
		return string(s[:responseSnippetRunes])
	}
	return string(s)
}
