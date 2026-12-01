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

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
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
