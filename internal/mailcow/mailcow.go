// Package mailcow запускает официальный скрипт резервного копирования mailcow
// (helper-scripts/backup_and_restore.sh, через MAILCOW_BACKUP_LOCATION) и
// определяет путь к созданной им поддиректории с локальным бэкапом, чтобы её
// можно было загрузить в restic.
package mailcow

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"tergum/internal/config"
)

const scriptName = "backup_and_restore.sh"

// Result содержит результат запуска скрипта резервного копирования mailcow.
type Result struct {
	Success    bool
	Error      error
	Output     string
	BackupPath string // путь к созданной скриптом поддиректории с локальным бэкапом
	Duration   time.Duration
	StartedAt  time.Time
	FinishedAt time.Time
}

// RunBackupScript запускает mailcow backup_and_restore.sh с переменной окружения
// MAILCOW_BACKUP_LOCATION=cfg.BackupDir и определяет путь к вновь созданной внутри
// BackupDir поддиректории, сравнивая содержимое BackupDir до и после запуска.
func RunBackupScript(ctx context.Context, cfg config.MailcowConfig) *Result {
	result := &Result{StartedAt: time.Now()}

	before, err := listDirs(cfg.BackupDir)
	if err != nil {
		result.FinishedAt = time.Now()
		result.Duration = result.FinishedAt.Sub(result.StartedAt)
		result.Error = fmt.Errorf("ошибка чтения каталога бэкапов mailcow: %w", err)
		return result
	}

	scriptPath := filepath.Join(cfg.ScriptDir, scriptName)
	items := cfg.Items
	if items == "" {
		items = "all"
	}

	cmd := exec.CommandContext(ctx, scriptPath, "backup", items)
	cmd.Env = append(os.Environ(), fmt.Sprintf("MAILCOW_BACKUP_LOCATION=%s", cfg.BackupDir))

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	result.FinishedAt = time.Now()
	result.Duration = result.FinishedAt.Sub(result.StartedAt)
	result.Output = fmt.Sprintf("STDOUT:\n%s\nSTDERR:\n%s", stdout.String(), stderr.String())

	if runErr != nil {
		result.Error = fmt.Errorf("ошибка выполнения скрипта резервного копирования mailcow: %w", runErr)
		return result
	}

	after, err := listDirs(cfg.BackupDir)
	if err != nil {
		result.Error = fmt.Errorf("ошибка чтения каталога бэкапов mailcow после резервирования: %w", err)
		return result
	}

	newDir, err := newestNewDir(before, after)
	if err != nil {
		result.Error = fmt.Errorf("%w: %s", err, cfg.BackupDir)
		return result
	}

	result.BackupPath = filepath.Join(cfg.BackupDir, newDir)
	result.Success = true
	return result
}

// MoveToResticPath перемещает созданную скриптом поддиректорию с бэкапом (from,
// имя которой каждый раз новое) на постоянный путь to, полностью заменяя то, что
// было там раньше. Благодаря этому restic каждый раз получает на вход один и тот
// же путь (to), что позволяет ему находить родительский снимок и не пересканировать
// неизменившиеся файлы заново. from и to должны быть на одной файловой системе,
// так как перемещение выполняется через rename.
func MoveToResticPath(from, to string) error {
	if err := os.RemoveAll(to); err != nil {
		return fmt.Errorf("ошибка удаления предыдущего содержимого %s: %w", to, err)
	}
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("ошибка перемещения %s в %s (backup_dir и restic_path должны быть на одной файловой системе): %w", from, to, err)
	}
	return nil
}

// CleanupBackup удаляет локальный бэкап mailcow по указанному пути. Вызывается
// только после успешной загрузки бэкапа в restic — mailcow при каждом запуске
// создаёт полный локальный дамп заново, хранить его на диске дальше не нужно.
func CleanupBackup(path string) error {
	if path == "" {
		return nil
	}
	return os.RemoveAll(path)
}

func listDirs(dir string) (map[string]time.Time, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	dirs := make(map[string]time.Time, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		dirs[e.Name()] = info.ModTime()
	}
	return dirs, nil
}

// newestNewDir возвращает самую свежую из директорий, появившихся в after, но
// отсутствовавших в before. Если новых директорий нет, скрипт отработал не так,
// как ожидалось.
func newestNewDir(before, after map[string]time.Time) (string, error) {
	var newest string
	var newestTime time.Time
	found := false

	for name, modTime := range after {
		if _, existed := before[name]; existed {
			continue
		}
		if !found || modTime.After(newestTime) || (modTime.Equal(newestTime) && name > newest) {
			newest = name
			newestTime = modTime
			found = true
		}
	}

	if !found {
		return "", fmt.Errorf("не удалось определить директорию с локальным бэкапом mailcow: скрипт не создал новых поддиректорий")
	}
	return newest, nil
}
