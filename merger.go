package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var hourDirectoryPattern = regexp.MustCompile(`^\d{10}$`)

type Config struct {
	Source    string
	Output    string
	StatePath string
	Mode      string
	Settle    time.Duration
	MaxGroups int
	DryRun    bool
	FFmpeg    string
	FFprobe   string
	Now       func() time.Time
	Logger    *log.Logger
}

type VideoFile struct {
	Path    string
	Size    int64
	ModTime time.Time
}

type MergeGroup struct {
	Key         string
	Date        string
	Hour        string
	Files       []VideoFile
	Fingerprint string
}

type StateEntry struct {
	Fingerprint string    `json:"fingerprint"`
	Output      string    `json:"output"`
	Files       int       `json:"files"`
	CompletedAt time.Time `json:"completed_at"`
}

type State struct {
	Version int                   `json:"version"`
	Groups  map[string]StateEntry `json:"groups"`
}

func Run(cfg Config) error {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = log.New(os.Stdout, "", log.LstdFlags)
	}
	if cfg.Mode != "day" && cfg.Mode != "hour" {
		return fmt.Errorf("不支持的 mode %q，只能是 day 或 hour", cfg.Mode)
	}
	if cfg.Source == "" || cfg.Output == "" || cfg.StatePath == "" {
		return errors.New("source、output 和 state 均不能为空")
	}

	release, err := acquireLock(cfg.StatePath+".lock", cfg.Now())
	if err != nil {
		return err
	}
	defer release()

	groups, err := DiscoverGroups(cfg)
	if err != nil {
		return err
	}
	cfg.Logger.Printf("扫描完成：发现 %d 个可处理组", len(groups))

	state, err := loadState(cfg.StatePath)
	if err != nil {
		return err
	}

	processed := 0
	for _, group := range groups {
		if cfg.MaxGroups > 0 && processed >= cfg.MaxGroups {
			break
		}
		output := outputPath(cfg.Output, cfg.Mode, group)
		if entry, ok := state.Groups[group.Key]; ok && entry.Fingerprint == group.Fingerprint {
			if info, statErr := os.Stat(entry.Output); statErr == nil && info.Size() > 0 {
				cfg.Logger.Printf("跳过 %s：已经成功处理", group.Key)
				continue
			}
		}
		if info, statErr := os.Stat(output); statErr == nil && info.Size() > 0 {
			cfg.Logger.Printf("跳过 %s：输出已存在，为保护已有文件不覆盖 %s", group.Key, output)
			continue
		} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("检查输出 %s: %w", output, statErr)
		}

		cfg.Logger.Printf("准备合并 %s：%d 个片段 -> %s", group.Key, len(group.Files), output)
		if cfg.DryRun {
			processed++
			continue
		}
		if err := mergeGroup(cfg, group, output); err != nil {
			return fmt.Errorf("合并 %s: %w", group.Key, err)
		}
		state.Groups[group.Key] = StateEntry{
			Fingerprint: group.Fingerprint,
			Output:      output,
			Files:       len(group.Files),
			CompletedAt: cfg.Now(),
		}
		if err := saveState(cfg.StatePath, state); err != nil {
			return err
		}
		processed++
		cfg.Logger.Printf("合并完成 %s：原始片段保留不变", group.Key)
	}

	return nil
}

func DiscoverGroups(cfg Config) ([]MergeGroup, error) {
	now := cfg.Now()
	location := now.Location()
	today := now.In(location).Format("20060102")
	currentHour := now.In(location).Format("2006010215")
	groupFiles := make(map[string][]VideoFile)
	groupDate := make(map[string]string)
	groupHour := make(map[string]string)
	blockedGroups := make(map[string]bool)

	err := filepath.WalkDir(cfg.Source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() || !hourDirectoryPattern.MatchString(entry.Name()) {
			return nil
		}

		hourName := entry.Name()
		parsedHour, parseErr := time.ParseInLocation("2006010215", hourName, location)
		if parseErr != nil {
			return filepath.SkipDir
		}
		if cfg.Mode == "day" && hourName[:8] >= today {
			return filepath.SkipDir
		}
		if cfg.Mode == "hour" && hourName >= currentHour {
			return filepath.SkipDir
		}
		if now.Before(parsedHour.Add(time.Hour).Add(cfg.Settle)) {
			return filepath.SkipDir
		}

		key := hourName
		if cfg.Mode == "day" {
			key = hourName[:8]
		}

		files, active, collectErr := collectMP4(path, now, cfg.Settle)
		if collectErr != nil {
			return collectErr
		}
		if active {
			blockedGroups[key] = true
			return filepath.SkipDir
		}
		if len(files) == 0 {
			return filepath.SkipDir
		}

		groupFiles[key] = append(groupFiles[key], files...)
		groupDate[key] = hourName[:8]
		groupHour[key] = hourName[8:10]
		return filepath.SkipDir
	})
	if err != nil {
		return nil, fmt.Errorf("扫描源目录 %s: %w", cfg.Source, err)
	}

	groups := make([]MergeGroup, 0, len(groupFiles))
	for key, files := range groupFiles {
		if blockedGroups[key] {
			continue
		}
		sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
		groups = append(groups, MergeGroup{
			Key:         key,
			Date:        groupDate[key],
			Hour:        groupHour[key],
			Files:       files,
			Fingerprint: fingerprint(files),
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Key < groups[j].Key })
	return groups, nil
}

func collectMP4(root string, now time.Time, settle time.Duration) ([]VideoFile, bool, error) {
	var files []VideoFile
	active := false
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".mp4") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() <= 0 || now.Sub(info.ModTime()) < settle {
			active = true
			return nil
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		files = append(files, VideoFile{Path: absolute, Size: info.Size(), ModTime: info.ModTime()})
		return nil
	})
	return files, active, err
}

func fingerprint(files []VideoFile) string {
	hash := sha256.New()
	for _, file := range files {
		fmt.Fprintf(hash, "%s\x00%d\x00%d\n", file.Path, file.Size, file.ModTime.UnixNano())
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func outputPath(root, mode string, group MergeGroup) string {
	year, month, day := group.Date[:4], group.Date[4:6], group.Date[6:8]
	if mode == "hour" {
		return filepath.Join(root, year, month, day, group.Hour+".mp4")
	}
	return filepath.Join(root, year, month, fmt.Sprintf("%s-%s-%s.mp4", year, month, day))
}

func mergeGroup(cfg Config, group MergeGroup, output string) error {
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	list, err := os.CreateTemp(filepath.Dir(output), ".cw701-concat-*.txt")
	if err != nil {
		return err
	}
	listPath := list.Name()
	defer os.Remove(listPath)

	writer := bufio.NewWriter(list)
	for _, file := range group.Files {
		if _, err := fmt.Fprintf(writer, "file '%s'\n", escapeConcatPath(file.Path)); err != nil {
			list.Close()
			return err
		}
	}
	if err := writer.Flush(); err != nil {
		list.Close()
		return err
	}
	if err := list.Sync(); err != nil {
		list.Close()
		return err
	}
	if err := list.Close(); err != nil {
		return err
	}

	temporary := output + ".partial.mp4"
	if err := os.Remove(temporary); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer os.Remove(temporary)

	cmd := exec.Command(cfg.FFmpeg,
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "concat", "-safe", "0", "-i", listPath,
		"-map", "0", "-c", "copy", "-movflags", "+faststart", temporary,
	)
	if outputBytes, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("FFmpeg 失败: %w: %s", err, strings.TrimSpace(string(outputBytes)))
	}
	if err := verifyOutput(cfg.FFprobe, temporary); err != nil {
		return err
	}
	if err := os.Rename(temporary, output); err != nil {
		return fmt.Errorf("原子写入输出: %w", err)
	}
	return nil
}

func escapeConcatPath(path string) string {
	path = filepath.ToSlash(path)
	return strings.ReplaceAll(path, "'", "'\\''")
}

func verifyOutput(ffprobe, path string) error {
	cmd := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration,size", "-of", "json", path)
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("FFprobe 校验失败: %w", err)
	}
	var result struct {
		Format struct {
			Duration string `json:"duration"`
			Size     string `json:"size"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		return fmt.Errorf("解析 FFprobe 结果: %w", err)
	}
	duration, _ := strconv.ParseFloat(result.Format.Duration, 64)
	size, _ := strconv.ParseInt(result.Format.Size, 10, 64)
	if duration <= 0 || size <= 0 {
		return fmt.Errorf("输出校验不通过: duration=%s size=%s", result.Format.Duration, result.Format.Size)
	}
	return nil
}

func loadState(path string) (State, error) {
	state := State{Version: 1, Groups: make(map[string]StateEntry)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("读取状态文件: %w", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("状态文件损坏: %w", err)
	}
	if state.Groups == nil {
		state.Groups = make(map[string]StateEntry)
	}
	return state, nil
}

func saveState(path string, state State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".state-*.json")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(append(data, '\n')); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func acquireLock(path string, now time.Time) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		if info, statErr := os.Stat(path); statErr == nil && now.Sub(info.ModTime()) > 12*time.Hour {
			if removeErr := os.Remove(path); removeErr == nil {
				return acquireLock(path, now)
			}
		}
		return nil, fmt.Errorf("已有合并任务运行，锁文件为 %s", path)
	}
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(file, "%d\n", os.Getpid())
	file.Close()
	return func() { _ = os.Remove(path) }, nil
}
