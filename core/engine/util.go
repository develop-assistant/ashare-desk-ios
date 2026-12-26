package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func itoa(v int) string { return strconv.Itoa(v) }

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

func percent0(v float64) string  { return fmt.Sprintf("%.0f%%", v*100) }
func percent1(v float64) string  { return fmt.Sprintf("%.1f%%", v*100) }
func percent2(v float64) string  { return fmt.Sprintf("%.2f%%", v*100) }
func pctSigned(v float64) string { return fmt.Sprintf("%+.1f%%", v*100) }

func money(v float64) string  { return fmt.Sprintf("¥%.0f", v) }
func money2(v float64) string { return fmt.Sprintf("¥%.2f", v) }

func boolPtr(v bool) *bool { return &v }

func floatPtr(v float64) *float64 { return &v }

// writeJSONAtomic 原子写盘，并在覆盖前保留上一份文件为 .bak。
// 账本和设置用它；行情缓存用 writeJSONAtomicFast，避免缓存也生成备份。
func writeJSONAtomic(path string, value any) error {
	return writeJSONAtomicOpt(path, value, true)
}

// writeJSONAtomicFast 原子写盘但不保留备份，适合可重新拉取的缓存。
func writeJSONAtomicFast(path string, value any) error {
	return writeJSONAtomicOpt(path, value, false)
}

func writeJSONAtomicOpt(path string, value any, backup bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	// 临时文件名带随机后缀：后台筛选与扫描可能同时写同一个行情缓存，
	// 不能让两个写入者共用固定的 .tmp 文件。
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// 先留下上一份完整文件，再替换。备份失败不阻断主流程。
	if backup {
		_ = copyFileAtomic(path, path+".bak")
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// 目录项也尽量落盘；失败不影响已经完成的原子替换。
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func copyFileAtomic(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func readJSON(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// clamp 限制范围。
func clamp(v, low, high float64) float64 {
	return math.Max(low, math.Min(high, v))
}
