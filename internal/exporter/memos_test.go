package exporter

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"exporter-to-obsidian/internal/client"
	"exporter-to-obsidian/internal/types"
)

func shanghai(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Asia/Shanghai: %v", err)
	}
	return loc
}

func baseOpts(t *testing.T, outDir string) MemosExportOptions {
	return MemosExportOptions{
		OutputDir: outDir,
		MemosDir:  "9.Archive/Memos",
		BaseURL:   "http://memos.local",
		Location:  shanghai(t),
		Backfill:  true,
	}
}

func memosDir(outDir string) string {
	return filepath.Join(outDir, "9.Archive", "Memos")
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestTimezoneBoundary(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	memos := []types.Memos{
		{Name: "memos/a", Content: "跨日边界", State: "NORMAL", CreateTime: "2026-12-31T16:30:00Z"},
	}
	e := NewMemosExporter(memos, baseOpts(t, outDir))
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	if _, err := e.Export(now); err != nil {
		t.Fatalf("Export error: %v", err)
	}

	newFile := filepath.Join(memosDir(outDir), "2027-01-01-Memos.md")
	data, err := os.ReadFile(newFile)
	if err != nil {
		t.Fatalf("expected 2027-01-01-Memos.md: %v", err)
	}
	if !strings.Contains(string(data), "#### **00:30:00**") {
		t.Errorf("missing local time header 00:30:00 in:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(memosDir(outDir), "2026-12-31-Memos.md")); !os.IsNotExist(err) {
		t.Errorf("2026-12-31-Memos.md should not exist")
	}
}

func TestGoldenMultiEntry(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	memos := []types.Memos{
		{
			Name:       "memos/1",
			Content:    "#AI #思考 \n正文内容……\n\n",
			State:      "NORMAL",
			Tags:       []string{"AI", "思考"},
			CreateTime: "2026-11-11T14:44:41Z",
		},
		{
			Name:       "memos/2",
			Content:    "#随手记 #育儿\n正文内容……",
			State:      "NORMAL",
			CreateTime: "2026-11-11T04:51:44Z",
			Attachments: []types.MemosAttachment{
				{
					Name:     "attachments/hT7yTvcSdoXScWhsdwiidR",
					Filename: "02f8f071-af65-4ed4-885b-bbca71102ab5.jpg",
					Type:     "image/jpeg",
					Size:     "123",
				},
			},
		},
	}

	e := NewMemosExporter(memos, baseOpts(t, outDir))
	now := time.Date(2026, 11, 11, 23, 0, 0, 0, shanghai(t))
	if _, err := e.Export(now); err != nil {
		t.Fatalf("Export error: %v", err)
	}

	want := "---\n" +
		"obsidianUIMode: preview\n" +
		"cssclasses: \n" +
		"  - noyaml\n" +
		"---\n\n" +
		"#### **22:44:41**\n\n" +
		"#AI #思考 \n" +
		"正文内容……\n\n" +
		"---\n\n" +
		"#### **12:51:44**\n\n" +
		"#随手记 #育儿\n" +
		"正文内容……\n\n" +
		"**附件：**\n" +
		"- 02f8f071-af65-4ed4-885b-bbca71102ab5.jpg ([链接](http://memos.local/file/attachments/hT7yTvcSdoXScWhsdwiidR/02f8f071-af65-4ed4-885b-bbca71102ab5.jpg))\n" +
		"\n" +
		"---\n\n"

	got, err := os.ReadFile(filepath.Join(memosDir(outDir), "2026-11-11-Memos.md"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != want {
		t.Errorf("golden mismatch:\n--- got ---\n%q\n--- want ---\n%q", got, want)
	}
	if strings.Contains(string(got), "- AI") || strings.Contains(string(got), "- 思考") {
		t.Errorf("tags must not be rendered again")
	}
}

func TestGoldenSingleEntry(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	memos := []types.Memos{
		{Name: "memos/s", Content: "#随手记 #奇思妙想 \n正文内容……", State: "NORMAL", CreateTime: "2026-12-25T05:44:37Z"},
	}
	e := NewMemosExporter(memos, baseOpts(t, outDir))
	now := time.Date(2026, 12, 25, 20, 0, 0, 0, shanghai(t))
	if _, err := e.Export(now); err != nil {
		t.Fatalf("Export error: %v", err)
	}

	want := "---\n" +
		"obsidianUIMode: preview\n" +
		"cssclasses: \n" +
		"  - noyaml\n" +
		"---\n\n" +
		"#### **13:44:37**\n\n" +
		"#随手记 #奇思妙想 \n" +
		"正文内容……\n\n" +
		"---\n\n"

	got, err := os.ReadFile(filepath.Join(memosDir(outDir), "2026-12-25-Memos.md"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(got) != want {
		t.Errorf("golden mismatch:\n--- got ---\n%q\n--- want ---\n%q", got, want)
	}
}

func TestIdempotentTodayKeepsMtime(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	memos := []types.Memos{
		{Name: "memos/1", Content: "今日内容", State: "NORMAL", CreateTime: "2027-01-01T01:00:00Z"},
	}
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	e := NewMemosExporter(memos, baseOpts(t, outDir))
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("first Export error: %v", err)
	}
	if stats.Added != 1 {
		t.Fatalf("Added = %d, want 1", stats.Added)
	}

	path := filepath.Join(memosDir(outDir), "2027-01-01-Memos.md")
	oldTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(path, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)

	stats, err = e.Export(now)
	if err != nil {
		t.Fatalf("second Export error: %v", err)
	}
	if stats.Added != 0 || stats.Updated != 0 || stats.Skipped != 1 || stats.Deleted != 0 {
		t.Errorf("second stats = %+v, want added=0 updated=0 skipped=1 deleted=0", stats)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("mtime changed: before=%v after=%v", before.ModTime(), after.ModTime())
	}
	if !after.ModTime().Equal(oldTime) {
		t.Errorf("file was rewritten despite identical content")
	}
}

func TestBackfillOnlyMissingAndKeepsExistingAndOrphans(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	dir := memosDir(outDir)

	existingPath := filepath.Join(dir, "2025-07-24-Memos.md")
	legacyContent := "- 08:00 旧格式内容\n"
	mustWrite(t, existingPath, legacyContent)
	oldTime := time.Date(2025, 7, 24, 8, 0, 0, 0, time.UTC)
	if err := os.Chtimes(existingPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	orphanPath := filepath.Join(dir, "2020-01-01-Memos.md")
	mustWrite(t, orphanPath, "历史遗留，不删除")

	memos := []types.Memos{
		{Name: "memos/old", Content: "已有日期的新数据", State: "NORMAL", CreateTime: "2025-07-24T01:00:00Z"},
		{Name: "memos/missing", Content: "缺失日期内容", State: "NORMAL", CreateTime: "2026-02-09T03:00:00Z"},
	}
	e := NewMemosExporter(memos, baseOpts(t, outDir))
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	if stats.Added != 1 || stats.Updated != 0 || stats.Skipped != 1 || stats.Deleted != 0 {
		t.Errorf("stats = %+v, want added=1 updated=0 skipped=1 deleted=0", stats)
	}

	gotExisting, _ := os.ReadFile(existingPath)
	if string(gotExisting) != legacyContent {
		t.Errorf("existing historical file was modified: %q", gotExisting)
	}
	fi, _ := os.Stat(existingPath)
	if !fi.ModTime().Equal(oldTime) {
		t.Errorf("existing historical file mtime changed")
	}
	if _, err := os.Stat(orphanPath); err != nil {
		t.Errorf("orphan legacy file was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-02-09-Memos.md")); err != nil {
		t.Errorf("missing date file not created: %v", err)
	}
}

func TestOverwriteExistingRebuildsAllButKeepsOrphans(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	dir := memosDir(outDir)

	existingPath := filepath.Join(dir, "2025-07-24-Memos.md")
	mustWrite(t, existingPath, "- 08:00 旧格式内容\n")
	orphanPath := filepath.Join(dir, "2020-01-01-Memos.md")
	mustWrite(t, orphanPath, "历史遗留，不删除")

	memos := []types.Memos{
		{Name: "memos/old", Content: "已有日期的新数据", State: "NORMAL", CreateTime: "2025-07-24T01:00:00Z"},
		{Name: "memos/missing", Content: "缺失日期内容", State: "NORMAL", CreateTime: "2026-02-09T03:00:00Z"},
	}
	opts := baseOpts(t, outDir)
	opts.OverwriteExisting = true
	e := NewMemosExporter(memos, opts)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	if stats.Added != 1 || stats.Updated != 1 || stats.Deleted != 0 {
		t.Errorf("stats = %+v, want added=1 updated=1 deleted=0", stats)
	}

	got, _ := os.ReadFile(existingPath)
	if !strings.Contains(string(got), "#### **09:00:00**") || !strings.Contains(string(got), "已有日期的新数据") {
		t.Errorf("historical file not rebuilt in new format:\n%s", got)
	}
	if got := string(got); strings.Contains(got, "旧格式内容") {
		t.Errorf("old content still present")
	}
	if _, err := os.Stat(orphanPath); err != nil {
		t.Errorf("orphan legacy file was removed: %v", err)
	}
	orphan, _ := os.ReadFile(orphanPath)
	if string(orphan) != "历史遗留，不删除" {
		t.Errorf("orphan file modified: %q", orphan)
	}
}

func TestBackfillFalseOnlyExportsToday(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	dir := memosDir(outDir)
	existingPath := filepath.Join(dir, "2025-07-24-Memos.md")
	mustWrite(t, existingPath, "- 08:00 旧格式内容\n")

	memos := []types.Memos{
		{Name: "memos/old", Content: "历史内容", State: "NORMAL", CreateTime: "2025-07-24T01:00:00Z"},
		{Name: "memos/today", Content: "今天内容", State: "NORMAL", CreateTime: "2027-01-01T01:00:00Z"},
	}
	opts := baseOpts(t, outDir)
	opts.Backfill = false
	e := NewMemosExporter(memos, opts)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	if stats.Added != 1 || stats.Skipped != 0 {
		t.Errorf("stats = %+v, want added=1 skipped=0", stats)
	}
	if _, err := os.Stat(filepath.Join(dir, "2027-01-01-Memos.md")); err != nil {
		t.Errorf("today file missing: %v", err)
	}
	got, _ := os.ReadFile(existingPath)
	if string(got) != "- 08:00 旧格式内容\n" {
		t.Errorf("historical file modified in backfill=false mode")
	}
}

func TestTodayEmptyIsNotAnError(t *testing.T) {
	buf := captureLog(t)
	outDir := t.TempDir()
	memos := []types.Memos{
		{Name: "memos/old", Content: "历史内容", State: "NORMAL", CreateTime: "2026-12-31T01:00:00Z"},
	}
	e := NewMemosExporter(memos, baseOpts(t, outDir))
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("empty today must not be an error: %v", err)
	}
	if !stats.TodayEmpty {
		t.Errorf("TodayEmpty = false, want true")
	}
	if !strings.Contains(buf.String(), "今日没有Memos记录") {
		t.Errorf("log missing 今日没有Memos记录: %q", buf.String())
	}
	if strings.Contains(buf.String(), "失败") {
		t.Errorf("empty today must not be logged as failure: %q", buf.String())
	}
	if _, err := os.Stat(filepath.Join(memosDir(outDir), "2027-01-01-Memos.md")); !os.IsNotExist(err) {
		t.Errorf("today file should not be created when empty")
	}
}

func TestSkipEmptyContentNoAttachments(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	memos := []types.Memos{
		{Name: "memos/empty", Content: " \n\t", State: "NORMAL", CreateTime: "2026-12-30T01:00:00Z"},
		{Name: "memos/attach-only", Content: "", State: "NORMAL", CreateTime: "2026-12-29T01:00:00Z", Attachments: []types.MemosAttachment{
			{Name: "attachments/onlyAttach", Filename: "a.jpg", Type: "image/jpeg"},
		}},
	}
	e := NewMemosExporter(memos, baseOpts(t, outDir))
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	if stats.Added != 1 {
		t.Errorf("Added = %d, want 1", stats.Added)
	}
	if _, err := os.Stat(filepath.Join(memosDir(outDir), "2026-12-30-Memos.md")); !os.IsNotExist(err) {
		t.Errorf("file with only whitespace content should be skipped")
	}
	data, err := os.ReadFile(filepath.Join(memosDir(outDir), "2026-12-29-Memos.md"))
	if err != nil {
		t.Fatalf("attachment-only memo file missing: %v", err)
	}
	if !strings.Contains(string(data), "#### **09:00:00**") || !strings.Contains(string(data), "**附件：**") {
		t.Errorf("attachment-only rendering unexpected:\n%s", data)
	}
	if strings.Count(string(data), "#### **") != 1 {
		t.Errorf("should contain exactly one entry:\n%s", data)
	}
}

type fakeDownloader struct {
	data         map[string][]byte
	err          error
	errByUID     map[string]error
	calls        int
	downloadedTo []string
}

func (f *fakeDownloader) DownloadAttachment(uid, filename string) ([]byte, error) {
	f.calls++
	key := uid + "|" + filename
	if f.errByUID != nil {
		if err, ok := f.errByUID[uid]; ok {
			return nil, err
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	data, ok := f.data[key]
	if !ok {
		return nil, errors.New("not found in fake")
	}
	return data, nil
}

func TestAttachmentDownloadSuccessAndSkipExisting(t *testing.T) {
	buf := captureLog(t)
	outDir := t.TempDir()
	payload := []byte("12345678")
	dl := &fakeDownloader{data: map[string][]byte{"SFpbUErU78cfAKYcy6WpRc|069ec183.jpg": payload}}
	memos := []types.Memos{
		{
			Name:       "memos/1",
			Content:    "带附件\n\n![[memos/SFpbUErU78cfAKYcy6WpRc]]",
			State:      "NORMAL",
			CreateTime: "2027-01-01T01:00:00Z",
			Attachments: []types.MemosAttachment{
				{Name: "attachments/SFpbUErU78cfAKYcy6WpRc", Filename: "069ec183.jpg", Type: "image/jpeg", Size: "8"},
			},
		},
	}
	opts := baseOpts(t, outDir)
	opts.DownloadAttachments = true
	opts.Downloader = dl
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))

	e := NewMemosExporter(memos, opts)
	stats, err := e.Export(now)
	if err != nil {
		t.Fatalf("Export error: %v", err)
	}
	if stats.AttachDownloaded != 1 || stats.AttachFailed != 0 {
		t.Errorf("stats = %+v, want downloaded=1 failed=0", stats)
	}
	if dl.calls != 1 {
		t.Errorf("downloader calls = %d, want 1", dl.calls)
	}

	target := filepath.Join(memosDir(outDir), "memos", "SFpbUErU78cfAKYcy6WpRc.jpg")
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("attachment file missing: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Errorf("attachment content = %q", got)
	}
	fi, _ := os.Stat(target)
	if fi.Mode().Perm() != 0644 {
		t.Errorf("attachment mode = %v, want 0644", fi.Mode().Perm())
	}

	md, _ := os.ReadFile(filepath.Join(memosDir(outDir), "2027-01-01-Memos.md"))
	if !strings.Contains(string(md), "**附件：**\n- 069ec183.jpg ([链接](memos/SFpbUErU78cfAKYcy6WpRc.jpg))\n") {
		t.Errorf("local attachment link missing:\n%s", md)
	}
	if !strings.Contains(string(md), "![[memos/SFpbUErU78cfAKYcy6WpRc]]") {
		t.Errorf("wikilink in content should be kept verbatim:\n%s", md)
	}

	// 第二轮：文件已存在且大小 > 0，应跳过下载，也不重写今日文件
	stats, err = e.Export(now)
	if err != nil {
		t.Fatalf("second Export error: %v", err)
	}
	if dl.calls != 1 {
		t.Errorf("second run downloader calls = %d, want 1 (existing attachment skipped)", dl.calls)
	}
	if stats.AttachDownloaded != 0 {
		t.Errorf("second run downloaded = %d, want 0", stats.AttachDownloaded)
	}
	if strings.Contains(buf.String(), "失败") {
		t.Errorf("unexpected failure log: %q", buf.String())
	}
}

func TestAttachmentDownloadFailuresOnlyWarn(t *testing.T) {
	t.Run("download error", func(t *testing.T) {
		buf := captureLog(t)
		outDir := t.TempDir()
		dl := &fakeDownloader{err: errors.New("connection reset")}
		memos := []types.Memos{
			{
				Name:       "memos/1",
				Content:    "内容",
				State:      "NORMAL",
				CreateTime: "2027-01-01T01:00:00Z",
				Attachments: []types.MemosAttachment{
					{Name: "attachments/uidA", Filename: "a.jpg", Type: "image/jpeg"},
				},
			},
		}
		opts := baseOpts(t, outDir)
		opts.DownloadAttachments = true
		opts.Downloader = dl
		stats, err := NewMemosExporter(memos, opts).Export(time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t)))
		if err != nil {
			t.Fatalf("attachment failure must not fail export: %v", err)
		}
		if stats.AttachFailed != 1 || stats.AttachDownloaded != 0 || stats.Added != 1 {
			t.Errorf("stats = %+v", stats)
		}
		if !strings.Contains(buf.String(), "[WARN] 下载附件失败") {
			t.Errorf("expected WARN log, got %q", buf.String())
		}
		if _, err := os.Stat(filepath.Join(memosDir(outDir), "memos", "uidA.jpg")); !os.IsNotExist(err) {
			t.Errorf("failed attachment should not exist")
		}
	})

	t.Run("size mismatch", func(t *testing.T) {
		captureLog(t)
		outDir := t.TempDir()
		dl := &fakeDownloader{data: map[string][]byte{"uidB|size.jpg": []byte("12345")}}
		memos := []types.Memos{
			{
				Name:       "memos/1",
				Content:    "内容",
				State:      "NORMAL",
				CreateTime: "2027-01-01T01:00:00Z",
				Attachments: []types.MemosAttachment{
					{Name: "attachments/uidB", Filename: "size.jpg", Type: "image/jpeg", Size: "10"},
				},
			},
		}
		opts := baseOpts(t, outDir)
		opts.DownloadAttachments = true
		opts.Downloader = dl
		stats, err := NewMemosExporter(memos, opts).Export(time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t)))
		if err != nil {
			t.Fatalf("Export error: %v", err)
		}
		if stats.AttachFailed != 1 || stats.AttachDownloaded != 0 {
			t.Errorf("stats = %+v", stats)
		}
		if _, err := os.Stat(filepath.Join(memosDir(outDir), "memos", "uidB.jpg")); !os.IsNotExist(err) {
			t.Errorf("size-mismatched attachment should not be written")
		}
	})

	t.Run("unauthorized stops after first attempt", func(t *testing.T) {
		buf := captureLog(t)
		outDir := t.TempDir()
		dl := &fakeDownloader{errByUID: map[string]error{
			"uid1": client.ErrAttachmentUnauthorized,
			"uid2": client.ErrAttachmentUnauthorized,
		}}
		memos := []types.Memos{
			{
				Name:       "memos/1",
				Content:    "内容",
				State:      "NORMAL",
				CreateTime: "2027-01-01T01:00:00Z",
				Attachments: []types.MemosAttachment{
					{Name: "attachments/uid1", Filename: "1.jpg", Type: "image/jpeg"},
					{Name: "attachments/uid2", Filename: "2.jpg", Type: "image/jpeg"},
				},
			},
		}
		opts := baseOpts(t, outDir)
		opts.DownloadAttachments = true
		opts.Downloader = dl
		stats, err := NewMemosExporter(memos, opts).Export(time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t)))
		if err != nil {
			t.Fatalf("Export error: %v", err)
		}
		if dl.calls != 1 {
			t.Errorf("calls = %d, want 1 (stop trying after unauthorized)", dl.calls)
		}
		if stats.AttachFailed != 1 {
			t.Errorf("AttachFailed = %d, want 1", stats.AttachFailed)
		}
		if !strings.Contains(buf.String(), "附件下载未授权，请确认 /file/attachments 是否支持 Bearer") {
			t.Errorf("missing unauthorized hint: %q", buf.String())
		}
	})

	t.Run("mime fallback when filename has no extension", func(t *testing.T) {
		captureLog(t)
		outDir := t.TempDir()
		dl := &fakeDownloader{data: map[string][]byte{"uidC|blob": []byte("pngbytes")}}
		memos := []types.Memos{
			{
				Name:       "memos/1",
				Content:    "内容",
				State:      "NORMAL",
				CreateTime: "2027-01-01T01:00:00Z",
				Attachments: []types.MemosAttachment{
					{Name: "attachments/uidC", Filename: "blob", Type: "image/png"},
				},
			},
		}
		opts := baseOpts(t, outDir)
		opts.DownloadAttachments = true
		opts.Downloader = dl
		stats, err := NewMemosExporter(memos, opts).Export(time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t)))
		if err != nil {
			t.Fatalf("Export error: %v", err)
		}
		if stats.AttachDownloaded != 1 {
			t.Fatalf("stats = %+v", stats)
		}
		if _, err := os.Stat(filepath.Join(memosDir(outDir), "memos", "uidC.png")); err != nil {
			t.Errorf("expected uidC.png: %v", err)
		}
		md, _ := os.ReadFile(filepath.Join(memosDir(outDir), "2027-01-01-Memos.md"))
		if !strings.Contains(string(md), "([链接](memos/uidC.png))") {
			t.Errorf("expected .png link, got:\n%s", md)
		}
	})
}

func TestAttachmentReDownloadWhenOverwrite(t *testing.T) {
	captureLog(t)
	outDir := t.TempDir()
	payload := []byte("newpayload")
	dl := &fakeDownloader{data: map[string][]byte{"uid1|a.jpg": payload}}
	memos := []types.Memos{
		{
			Name:       "memos/1",
			Content:    "内容",
			State:      "NORMAL",
			CreateTime: "2027-01-01T01:00:00Z",
			Attachments: []types.MemosAttachment{
				{Name: "attachments/uid1", Filename: "a.jpg", Type: "image/jpeg", Size: "10"},
			},
		},
	}
	opts := baseOpts(t, outDir)
	opts.DownloadAttachments = true
	opts.Downloader = dl
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, shanghai(t))

	// 预置一个非空旧附件
	oldTarget := filepath.Join(memosDir(outDir), "memos", "uid1.jpg")
	mustWrite(t, oldTarget, "old")

	// overwrite=false：跳过已存在附件
	if _, err := NewMemosExporter(memos, opts).Export(now); err != nil {
		t.Fatal(err)
	}
	if dl.calls != 0 {
		t.Errorf("calls = %d, want 0 when attachment exists", dl.calls)
	}

	// overwrite=true：重新下载
	opts.OverwriteExisting = true
	stats, err := NewMemosExporter(memos, opts).Export(now)
	if err != nil {
		t.Fatal(err)
	}
	if dl.calls != 1 || stats.AttachDownloaded != 1 {
		t.Errorf("calls=%d downloaded=%d, want 1/1", dl.calls, stats.AttachDownloaded)
	}
	got, _ := os.ReadFile(oldTarget)
	if !bytes.Equal(got, payload) {
		t.Errorf("attachment not overwritten: %q", got)
	}
}
