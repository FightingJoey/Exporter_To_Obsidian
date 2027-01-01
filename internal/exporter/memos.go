package exporter

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"exporter-to-obsidian/internal/client"
	"exporter-to-obsidian/internal/types"
	"exporter-to-obsidian/internal/utils"
)

// AttachmentDownloader 附件下载接口（便于测试注入）
type AttachmentDownloader interface {
	DownloadAttachment(uid, filename string) ([]byte, error)
}

// MemosExportOptions Memos 导出选项
type MemosExportOptions struct {
	OutputDir           string
	MemosDir            string
	BaseURL             string
	Location            *time.Location
	Backfill            bool
	OverwriteExisting   bool
	DownloadAttachments bool
	Downloader          AttachmentDownloader
}

// MemosExportStats 单轮导出统计
type MemosExportStats struct {
	Added            int
	Updated          int
	Skipped          int
	Deleted          int
	AttachDownloaded int
	AttachFailed     int
	TodayEmpty       bool
}

// MemosExporter Memos 每日摘要导出器
type MemosExporter struct {
	memos         []types.Memos
	opts          MemosExportOptions
	dir           string // {OUTPUT_DIR}/{MEMOS_DIR}
	attachmentDir string // {dir}/memos
	loc           *time.Location
}

type memosEntry struct {
	memo    types.Memos
	created time.Time
}

// NewMemosExporter 创建 Memos 导出器
func NewMemosExporter(memos []types.Memos, opts MemosExportOptions) *MemosExporter {
	if opts.OutputDir == "" {
		opts.OutputDir = utils.GetEnvOrDefault("OUTPUT_DIR", ".")
	}
	if opts.MemosDir == "" {
		opts.MemosDir = utils.GetEnvOrDefault("MEMOS_DIR", "9.Archive/Memos")
	}
	opts.MemosDir = strings.Trim(opts.MemosDir, "/")
	if opts.Location == nil {
		opts.Location = time.Local
	}
	dir := filepath.Join(opts.OutputDir, filepath.FromSlash(opts.MemosDir))
	return &MemosExporter{
		memos:         memos,
		opts:          opts,
		dir:           dir,
		attachmentDir: filepath.Join(dir, "memos"),
		loc:           opts.Location,
	}
}

// Export 生成每日摘要文件（含补缺）并按配置下载附件。now 用于判定“今天”。
func (e *MemosExporter) Export(now time.Time) (MemosExportStats, error) {
	var stats MemosExportStats
	var errs []string

	if err := os.MkdirAll(e.dir, 0755); err != nil {
		return stats, fmt.Errorf("创建Memos目录失败 %s: %v", e.dir, err)
	}

	groups := e.groupByLocalDate()

	todayKey := now.In(e.loc).Format("2006-01-02")
	if len(groups[todayKey]) == 0 {
		stats.TodayEmpty = true
		log.Printf("今日没有Memos记录")
	}

	dates := e.datesToProcess(groups, todayKey)
	for _, date := range dates {
		filename := fmt.Sprintf("%s-Memos.md", date)
		path := filepath.Join(e.dir, filename)
		data := []byte(e.render(groups[date]))

		added, updated, skipped, err := e.writeIfNeeded(path, data, date == todayKey)
		if err != nil {
			msg := fmt.Sprintf("写入 %s 失败: %v", filename, err)
			log.Printf("[ERROR] %s", msg)
			errs = append(errs, msg)
			continue
		}
		switch {
		case added:
			stats.Added++
			log.Printf("写入每日Memos摘要：%s（新增）", filename)
		case updated:
			stats.Updated++
			log.Printf("写入每日Memos摘要：%s（更新）", filename)
		case skipped:
			stats.Skipped++
		}
	}

	if e.opts.DownloadAttachments && e.opts.Downloader != nil {
		e.downloadAllAttachments(&stats)
	}

	if len(errs) > 0 {
		return stats, errors.New(strings.Join(errs, "；"))
	}
	return stats, nil
}

// groupByLocalDate 按本地日期分组并排序（同日按 createTime 倒序，时间相同按 name 升序）
func (e *MemosExporter) groupByLocalDate() map[string][]memosEntry {
	groups := make(map[string][]memosEntry)
	for _, m := range e.memos {
		created, err := parseMemosTime(m.CreateTime)
		if err != nil {
			log.Printf("[WARN] 跳过 createTime 无法解析的 Memo（%s）: %v", m.Name, err)
			continue
		}
		if strings.TrimSpace(m.Content) == "" && len(m.Attachments) == 0 {
			continue
		}
		key := created.In(e.loc).Format("2006-01-02")
		groups[key] = append(groups[key], memosEntry{memo: m, created: created})
	}
	for key := range groups {
		entries := groups[key]
		sort.Slice(entries, func(i, j int) bool {
			if !entries[i].created.Equal(entries[j].created) {
				return entries[i].created.After(entries[j].created)
			}
			return entries[i].memo.Name < entries[j].memo.Name
		})
		groups[key] = entries
	}
	return groups
}

func (e *MemosExporter) datesToProcess(groups map[string][]memosEntry, todayKey string) []string {
	var dates []string
	if e.opts.Backfill {
		for d := range groups {
			dates = append(dates, d)
		}
		sort.Strings(dates)
		return dates
	}
	if len(groups[todayKey]) > 0 {
		return []string{todayKey}
	}
	return nil
}

// writeIfNeeded 根据写入策略决定是否写文件，返回 (新增, 更新, 跳过, 错误)
func (e *MemosExporter) writeIfNeeded(path string, data []byte, isToday bool) (bool, bool, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, false, false, err
		}
		if err := atomicWriteFile(path, data); err != nil {
			return false, false, false, err
		}
		return true, false, false, nil
	}
	if info.IsDir() {
		return false, false, false, fmt.Errorf("目标路径是目录: %s", path)
	}

	// 历史文件且未开启覆盖：完全不读写已存在文件
	if !isToday && !e.opts.OverwriteExisting {
		return false, false, true, nil
	}

	existing, err := os.ReadFile(path)
	if err != nil {
		return false, false, false, err
	}
	if bytes.Equal(existing, data) {
		return false, false, true, nil
	}
	if err := atomicWriteFile(path, data); err != nil {
		return false, false, false, err
	}
	return false, true, false, nil
}

// render 生成单日文件内容
func (e *MemosExporter) render(entries []memosEntry) string {
	var b strings.Builder
	b.WriteString(utils.GetFrontMatter([]string{"noyaml"}, ""))

	for _, en := range entries {
		b.WriteString("#### **")
		b.WriteString(en.created.In(e.loc).Format("15:04:05"))
		b.WriteString("**\n\n")

		if content := strings.TrimRight(en.memo.Content, " \t\r\n"); content != "" {
			b.WriteString(content)
			b.WriteString("\n\n")
		}

		if len(en.memo.Attachments) > 0 {
			b.WriteString("**附件：**\n")
			for _, att := range en.memo.Attachments {
				filename := att.Filename
				if filename == "" {
					filename = attachmentUID(att.Name)
				}
				fmt.Fprintf(&b, "- %s ([链接](%s))\n", filename, e.attachmentLink(att))
			}
			b.WriteString("\n")
		}

		b.WriteString("---\n\n")
	}
	return b.String()
}

// attachmentLink 生成附件链接：开启下载时指向库内相对路径，否则指向完整 URL
func (e *MemosExporter) attachmentLink(att types.MemosAttachment) string {
	uid := attachmentUID(att.Name)
	filename := att.Filename
	if filename == "" {
		filename = uid
	}
	if e.opts.DownloadAttachments {
		return fmt.Sprintf("memos/%s.%s", uid, resolveAttachmentExt(filename, att.Type))
	}
	base := strings.TrimRight(e.opts.BaseURL, "/")
	return fmt.Sprintf("%s/file/attachments/%s/%s", base, url.PathEscape(uid), url.PathEscape(filename))
}

// downloadAllAttachments 下载全部附件（失败仅告警，不影响主流程）
func (e *MemosExporter) downloadAllAttachments(stats *MemosExportStats) {
	unauthorized := false
	dirEnsured := false

	for _, m := range e.memos {
		if unauthorized {
			break
		}
		for _, att := range m.Attachments {
			uid := attachmentUID(att.Name)
			if uid == "" || !isSafeFilenamePart(uid) {
				log.Printf("[WARN] 跳过非法附件名: %q", att.Name)
				stats.AttachFailed++
				continue
			}
			filename := att.Filename
			if filename == "" {
				filename = uid
			}
			ext := resolveAttachmentExt(filename, att.Type)
			target := filepath.Join(e.attachmentDir, uid+"."+ext)

			if info, err := os.Stat(target); err == nil && info.Size() > 0 && !e.opts.OverwriteExisting {
				continue
			}

			data, err := e.opts.Downloader.DownloadAttachment(uid, filename)
			if err != nil {
				if errors.Is(err, client.ErrAttachmentUnauthorized) {
					log.Printf("[WARN] 附件下载未授权，请确认 /file/attachments 是否支持 Bearer")
					stats.AttachFailed++
					unauthorized = true
					break
				}
				log.Printf("[WARN] 下载附件失败 %s: %v", filename, err)
				stats.AttachFailed++
				continue
			}

			if expected, err := strconv.ParseInt(strings.TrimSpace(att.Size), 10, 64); err == nil && expected > 0 && int64(len(data)) != expected {
				log.Printf("[WARN] 附件 %s 大小不一致（期望 %d，实际 %d），跳过写入", filename, expected, len(data))
				stats.AttachFailed++
				continue
			}

			if !dirEnsured {
				if err := os.MkdirAll(e.attachmentDir, 0755); err != nil {
					log.Printf("[WARN] 创建附件目录失败 %s: %v", e.attachmentDir, err)
					stats.AttachFailed++
					continue
				}
				dirEnsured = true
			}
			if err := atomicWriteFile(target, data); err != nil {
				log.Printf("[WARN] 写入附件失败 %s: %v", target, err)
				stats.AttachFailed++
				continue
			}
			stats.AttachDownloaded++
		}
	}
}

func attachmentUID(name string) string {
	return strings.TrimPrefix(name, "attachments/")
}

func isSafeFilenamePart(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return !strings.ContainsAny(s, "/\\")
}

func parseMemosTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("createTime 为空")
	}
	return time.Parse(time.RFC3339Nano, s)
}

func resolveAttachmentExt(filename, mimeType string) string {
	if ext := strings.TrimPrefix(filepath.Ext(filename), "."); ext != "" {
		return strings.ToLower(ext)
	}
	mt := strings.ToLower(strings.TrimSpace(mimeType))
	if i := strings.Index(mt, ";"); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	switch mt {
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "image/png":
		return "png"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/svg+xml":
		return "svg"
	case "image/heic":
		return "heic"
	case "video/mp4":
		return "mp4"
	case "video/quicktime":
		return "mov"
	case "audio/mpeg":
		return "mp3"
	case "audio/wav", "audio/x-wav":
		return "wav"
	case "application/pdf":
		return "pdf"
	case "text/plain":
		return "txt"
	case "application/zip":
		return "zip"
	}
	if exts, err := mime.ExtensionsByType(mt); err == nil && len(exts) > 0 {
		return strings.TrimPrefix(exts[0], ".")
	}
	return "bin"
}

// atomicWriteFile 写临时文件后 rename，权限 0644
func atomicWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".memos-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		_ = os.Remove(tmpName)
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		closed = true
		return err
	}
	closed = true
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}
