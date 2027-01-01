package config

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Memos 配置默认值（对应需求文档 FR-1）
const (
	DefaultMemosBaseURL        = ""
	DefaultOutputDir           = "/output"
	DefaultMemosDir            = "9.Archive/Memos"
	DefaultTZ                  = "Asia/Shanghai"
	DefaultMemosPageSize       = 100
	DefaultMemosBackfill       = true
	DefaultMemosOverwrite      = false
	DefaultMemosDownloadAttach = false
	DefaultMemosTimeoutSeconds = 30
	DefaultMemosMaxRetries     = 3

	MinMemosPageSize = 1
	MaxMemosPageSize = 1000
)

// EnvGetter 环境变量读取函数，便于测试注入
type EnvGetter func(string) string

// MemosConfig Memos 导出配置
type MemosConfig struct {
	BaseURL             string
	Token               string
	OutputDir           string
	MemosDir            string
	TZ                  string
	Location            *time.Location
	PageSize            int
	Backfill            bool
	OverwriteExisting   bool
	DownloadAttachments bool
	Creator             string
	Timeout             time.Duration
	MaxRetries          int
}

var (
	deprecatedOnce sync.Once
	bothSetOnce    sync.Once
)

// LoadMemosConfig 从当前进程环境变量加载 Memos 配置
func LoadMemosConfig() (*MemosConfig, error) {
	return LoadMemosConfigFrom(os.Getenv)
}

// LoadMemosConfigFrom 从指定的环境变量读取函数加载 Memos 配置。
// 校验失败时返回明确的中文错误，调用方应打印错误并跳过 Memos 模块（不退出进程）。
func LoadMemosConfigFrom(getenv EnvGetter) (*MemosConfig, error) {
	cfg := &MemosConfig{
		Token:               strings.TrimSpace(getenv("MEMOS_TOKEN")),
		OutputDir:           strings.TrimSpace(getenv("OUTPUT_DIR")),
		MemosDir:            strings.TrimSpace(getenv("MEMOS_DIR")),
		TZ:                  strings.TrimSpace(getenv("TZ")),
		Creator:             strings.TrimSpace(getenv("MEMOS_CREATOR")),
		PageSize:            DefaultMemosPageSize,
		Backfill:            DefaultMemosBackfill,
		OverwriteExisting:   DefaultMemosOverwrite,
		DownloadAttachments: DefaultMemosDownloadAttach,
		Timeout:             DefaultMemosTimeoutSeconds * time.Second,
		MaxRetries:          DefaultMemosMaxRetries,
	}

	var errs []string

	// base URL：优先 MEMOS_BASE_URL，兼容旧 MEMOS_API
	baseRaw := strings.TrimSpace(getenv("MEMOS_BASE_URL"))
	legacyRaw := strings.TrimSpace(getenv("MEMOS_API"))
	switch {
	case baseRaw != "":
		normalized, err := normalizeBaseURL(baseRaw)
		if err != nil {
			errs = append(errs, fmt.Sprintf("MEMOS_BASE_URL 非法（%v）", err))
		} else {
			cfg.BaseURL = normalized
		}
		if legacyRaw != "" {
			bothSetOnce.Do(func() {
				log.Printf("[INFO] 同时设置了 MEMOS_BASE_URL 与旧变量 MEMOS_API，已忽略 MEMOS_API")
			})
		}
	case legacyRaw != "":
		normalized, err := baseURLFromLegacy(legacyRaw)
		if err != nil {
			errs = append(errs, fmt.Sprintf("MEMOS_API 非法（%v）", err))
		} else {
			cfg.BaseURL = normalized
			deprecatedOnce.Do(func() {
				log.Printf("[DEPRECATED] MEMOS_API 已废弃，请改用 MEMOS_BASE_URL")
			})
		}
	default:
		errs = append(errs, "未配置 MEMOS_BASE_URL（旧变量 MEMOS_API 也未设置）")
	}

	if cfg.Token == "" {
		errs = append(errs, "未配置 MEMOS_TOKEN")
	}

	if cfg.OutputDir == "" {
		cfg.OutputDir = DefaultOutputDir
	}
	if cfg.MemosDir == "" {
		cfg.MemosDir = DefaultMemosDir
	}
	cfg.MemosDir = strings.Trim(cfg.MemosDir, "/")

	if cfg.TZ == "" {
		cfg.TZ = DefaultTZ
	}
	loc, err := time.LoadLocation(cfg.TZ)
	if err != nil {
		errs = append(errs, fmt.Sprintf("TZ 时区 %q 无效: %v", cfg.TZ, err))
	} else {
		cfg.Location = loc
	}

	if v := strings.TrimSpace(getenv("MEMOS_PAGE_SIZE")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < MinMemosPageSize || n > MaxMemosPageSize {
			errs = append(errs, fmt.Sprintf("MEMOS_PAGE_SIZE=%q 非法，必须在 %d~%d 之间", v, MinMemosPageSize, MaxMemosPageSize))
		} else {
			cfg.PageSize = n
		}
	}

	cfg.Backfill = parseBoolEnv(getenv, "MEMOS_BACKFILL", DefaultMemosBackfill, &errs)
	cfg.OverwriteExisting = parseBoolEnv(getenv, "MEMOS_OVERWRITE_EXISTING", DefaultMemosOverwrite, &errs)
	cfg.DownloadAttachments = parseBoolEnv(getenv, "MEMOS_DOWNLOAD_ATTACHMENTS", DefaultMemosDownloadAttach, &errs)

	if v := strings.TrimSpace(getenv("MEMOS_TIMEOUT_SECONDS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Sprintf("MEMOS_TIMEOUT_SECONDS=%q 非法，必须为正整数", v))
		} else {
			cfg.Timeout = time.Duration(n) * time.Second
		}
	}

	if v := strings.TrimSpace(getenv("MEMOS_MAX_RETRIES")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Sprintf("MEMOS_MAX_RETRIES=%q 非法，必须为非负整数", v))
		} else {
			cfg.MaxRetries = n
		}
	}

	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "；"))
	}
	return cfg, nil
}

func parseBoolEnv(getenv EnvGetter, key string, def bool, errs *[]string) bool {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		*errs = append(*errs, fmt.Sprintf("%s=%q 非法，必须为 true/false", key, v))
		return def
	}
	return b
}

// normalizeBaseURL 校验并规范化 MEMOS_BASE_URL：必须为 scheme://host[:port]，不允许带路径
func normalizeBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("无法解析: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("必须以 http:// 或 https:// 开头")
	}
	if u.Host == "" {
		return "", errors.New("缺少主机名")
	}
	if u.User != nil {
		return "", errors.New("不应包含用户名或密码")
	}
	if p := strings.TrimRight(u.Path, "/"); p != "" {
		return "", fmt.Errorf("不应包含路径 %q，不得包含 /api 或 /api/v1", u.Path)
	}
	return u.Scheme + "://" + u.Host, nil
}

// baseURLFromLegacy 从旧 MEMOS_API（如 http://host:5230/api/v1/memo）解析出 scheme://host[:port]
func baseURLFromLegacy(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("无法解析: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("必须以 http:// 或 https:// 开头")
	}
	if u.Host == "" {
		return "", errors.New("缺少主机名")
	}
	return u.Scheme + "://" + u.Host, nil
}

// MaskToken 返回可安全打印的 token 摘要，任何情况下都不包含完整值
func MaskToken(token string) string {
	if token == "" {
		return ""
	}
	if strings.HasPrefix(token, "memos_pat_") {
		return "memos_pat_***"
	}
	return "***"
}
