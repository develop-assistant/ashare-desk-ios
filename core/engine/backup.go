package engine

import (
	"encoding/json"
	"fmt"
)

const backupFormat = "ashare-desk-backup"

// Backup 是导出/导入用的单文件账本备份。包含 state.json 与 settings.json 的全部内容。
type Backup struct {
	Format     string   `json:"format"`
	Version    int      `json:"version"`
	ExportedAt string   `json:"exported_at"`
	App        string   `json:"app"`
	State      State    `json:"state"`
	Settings   Settings `json:"settings"`
}

// ExportBackup 把账本和设置导出为一段 JSON 文本。
// 不包含本机数据目录，导入时使用当前 App 的目录。
func (d *Desk) ExportBackup() (string, error) {
	d.mu.Lock()
	s := d.settings
	d.mu.Unlock()
	s.DataDir = ""
	// 备份文件可能被分享出去，不把 API Key 写进去。导入时保留本机现有 Key。
	s.DeepSeekKey = ""
	backup := Backup{
		Format:     backupFormat,
		Version:    1,
		ExportedAt: NowText(),
		App:        "ASDesk",
		State:      d.store.Snapshot(),
		Settings:   s,
	}
	raw, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ImportBackup 用备份整体替换当前账本和设置。导入前请确认已经备份过当前数据。
func (d *Desk) ImportBackup(text string) (string, error) {
	// 以当前默认设置为底反序列化，旧备份缺少的新字段保留默认值，
	// 不会被 bool 零值误关（例如 screen_include_etfs）。
	backup := Backup{Settings: DefaultSettings()}
	if err := json.Unmarshal([]byte(text), &backup); err != nil {
		return "", fmt.Errorf("备份文件不是有效 JSON：%v", err)
	}
	if backup.Format != backupFormat {
		return "", fmt.Errorf("这不是 A股操盘台的备份文件")
	}
	if backup.Version > 1 {
		return "", fmt.Errorf("备份版本 %d 高于当前 App 支持的版本", backup.Version)
	}
	if len(backup.State.Positions) == 0 && len(backup.State.Trades) == 0 &&
		backup.State.Account.Cash == 0 && !backup.State.Seeded {
		return "", fmt.Errorf("备份里没有账本数据")
	}
	current := d.Settings()
	backup.Settings.DataDir = current.DataDir
	if backup.Settings.DeepSeekKey == "" {
		backup.Settings.DeepSeekKey = current.DeepSeekKey
	}
	backup.Settings.normalize()
	if err := d.store.ReplaceState(backup.State); err != nil {
		return "", err
	}
	if err := SaveSettings(backup.Settings); err != nil {
		return "", err
	}
	d.mu.Lock()
	d.settings = backup.Settings
	d.watchlist = append([]Watch(nil), d.store.Watchlist()...)
	d.mu.Unlock()
	return fmt.Sprintf("已导入备份：%d 个持仓、%d 笔成交、%d 个自选。",
		len(backup.State.Positions), len(backup.State.Trades), len(backup.State.Watchlist)), nil
}
