package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"tergum/internal/config"
)

// Result представляет результат резервирования директории.
type Result struct {
	DirectoryName string
	Tag           string
	Path          string
	Success       bool
	Error         error
	Output        string
	Duration      time.Duration
	StartedAt     time.Time
	FinishedAt    time.Time
}

// CommandResult представляет результат выполнения команды restic.
type CommandResult struct {
	Command    string
	Success    bool
	Error      error
	Output     string
	Duration   time.Duration
	StartedAt  time.Time
	FinishedAt time.Time
}

// Executor выполняет резервирование директорий с помощью restic.
type Executor struct {
	resticPath string
	repository string
	password   string
	sshConfig  *config.SSHConfig
	env        map[string]string
}

// NewExecutor создаёт новый экземпляр Executor.
func NewExecutor(cfg config.ResticConfig) *Executor {
	return &Executor{
		resticPath: cfg.Path,
		repository: cfg.Repository,
		password:   cfg.Password,
		sshConfig:  cfg.SSH,
		env:        cfg.Env,
	}
}

func (e *Executor) buildEnv() []string {
	env := os.Environ()
	env = append(env, fmt.Sprintf("RESTIC_PASSWORD=%s", e.password))

	if e.sshConfig != nil {
		sshCommand := e.sshConfig.Command
		if sshCommand == "" {
			sshCommand = "ssh"
			if e.sshConfig.Port > 0 && e.sshConfig.Port != 22 {
				sshCommand = fmt.Sprintf("%s -p %d", sshCommand, e.sshConfig.Port)
			}
			if e.sshConfig.KeyFile != "" {
				sshCommand = fmt.Sprintf("%s -i %s", sshCommand, e.sshConfig.KeyFile)
			}
			// Обычный ssh не умеет брать пароль из окружения, поэтому
			// оборачиваем команду через sshpass (должен быть установлен в системе).
			if e.sshConfig.Password != "" {
				sshCommand = fmt.Sprintf("sshpass -p %s %s", shellQuote(e.sshConfig.Password), sshCommand)
			}
		}
		env = append(env, fmt.Sprintf("RESTIC_SSH_COMMAND=%s", sshCommand))
	}

	for k, v := range e.env {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}

	return env
}

// Backup выполняет резервирование указанной директории.
func (e *Executor) Backup(ctx context.Context, dir config.DirectoryConfig) *Result {
	return e.BackupPath(ctx, dir.Name, dir.Path, "", dir.Tag)
}

// BackupPath выполняет резервирование произвольного пути directoryPath. Если asPath
// не пустая строка, она передаётся restic как --as-path: путь, записываемый в снимок
// вместо фактического directoryPath, и используемый restic для поиска родительского
// снимка. Это нужно, когда реальный путь на диске меняется между запусками (например,
// содержит временную метку, как у бэкапов mailcow), но снимки должны сопоставляться
// друг с другом под одним и тем же логическим путём для инкрементального резервирования.
func (e *Executor) BackupPath(ctx context.Context, name, directoryPath, asPath, tag string) *Result {
	reportedPath := directoryPath
	if asPath != "" {
		reportedPath = asPath
	}

	result := &Result{
		DirectoryName: name,
		Tag:           tag,
		Path:          reportedPath,
		StartedAt:     time.Now(),
	}

	// Формируем команду restic backup
	args := []string{
		"backup",
		directoryPath,
		"--tag", tag,
		"--repo", e.repository,
	}
	if asPath != "" {
		args = append(args, "--as-path", asPath)
	}

	cmd := exec.CommandContext(ctx, e.resticPath, args...)
	cmd.Env = e.buildEnv()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result.FinishedAt = time.Now()
	result.Duration = result.FinishedAt.Sub(result.StartedAt)

	if err != nil {
		result.Success = false
		result.Error = fmt.Errorf("ошибка выполнения restic: %w", err)
		result.Output = fmt.Sprintf("STDOUT:\n%s\nSTDERR:\n%s", stdout.String(), stderr.String())
		return result
	}

	result.Success = true
	result.Output = stdout.String()
	return result
}

// BackupFromStdin выполняет резервирование данных из stdin.
func (e *Executor) BackupFromStdin(ctx context.Context, name, tag, stdinFilename string, stdin io.Reader) *Result {
	result := &Result{
		DirectoryName: name,
		Tag:           tag,
		Path:          "stdin",
		StartedAt:     time.Now(),
	}

	// Формируем команду restic backup --stdin
	args := []string{
		"backup",
		"--stdin",
		"--stdin-filename", stdinFilename,
		"--tag", tag,
		"--repo", e.repository,
	}

	cmd := exec.CommandContext(ctx, e.resticPath, args...)
	cmd.Stdin = stdin
	cmd.Env = e.buildEnv()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result.FinishedAt = time.Now()
	result.Duration = result.FinishedAt.Sub(result.StartedAt)

	if err != nil {
		result.Success = false
		result.Error = fmt.Errorf("ошибка выполнения restic: %w", err)
		result.Output = fmt.Sprintf("STDOUT:\n%s\nSTDERR:\n%s", stdout.String(), stderr.String())
		return result
	}

	result.Success = true
	result.Output = stdout.String()
	return result
}

// executeCommand выполняет произвольную команду restic.
func (e *Executor) executeCommand(ctx context.Context, args []string) *CommandResult {
	result := &CommandResult{
		Command:   args[0],
		StartedAt: time.Now(),
	}

	cmd := exec.CommandContext(ctx, e.resticPath, args...)
	cmd.Env = e.buildEnv()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result.FinishedAt = time.Now()
	result.Duration = result.FinishedAt.Sub(result.StartedAt)

	if err != nil {
		result.Success = false
		result.Error = fmt.Errorf("ошибка выполнения restic %s: %w", args[0], err)
		result.Output = fmt.Sprintf("STDOUT:\n%s\nSTDERR:\n%s", stdout.String(), stderr.String())
		return result
	}

	result.Success = true
	result.Output = stdout.String()
	return result
}

// RepositoryExists проверяет, существует ли репозиторий.
// (false, nil) возвращается только тогда, когда restic явно сообщил об отсутствии
// репозитория; любая другая ошибка (неверный пароль, сеть, SSH и т.п.) пробрасывается
// как err, чтобы её не спутали с отсутствием репозитория и не пытались его переинициализировать.
func (e *Executor) RepositoryExists(ctx context.Context) (bool, error) {
	args := []string{
		"snapshots",
		"--repo", e.repository,
		"--json",
	}
	result := e.executeCommand(ctx, args)
	if result.Success {
		return true, nil
	}
	if errors.Is(result.Error, context.DeadlineExceeded) {
		return false, fmt.Errorf("таймаут проверки репозитория: %w", result.Error)
	}
	if isRepositoryMissing(result.Output) {
		return false, nil
	}
	return false, fmt.Errorf("ошибка проверки репозитория: %w", result.Error)
}

// isRepositoryMissing определяет по выводу restic, что репозиторий не существует
// (в отличие от прочих ошибок вроде неверного пароля или проблем с сетью/SSH).
func isRepositoryMissing(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "unable to open config file") ||
		strings.Contains(lower, "config file does not exist") ||
		strings.Contains(lower, "repository does not exist") ||
		strings.Contains(lower, "does not exist")
}

// shellQuote заключает значение в одинарные кавычки для безопасной подстановки
// в команду, которую restic передаёт в sh -c (RESTIC_SSH_COMMAND).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Init инициализирует репозиторий, если он не существует.
func (e *Executor) Init(ctx context.Context) *CommandResult {
	args := []string{
		"init",
		"--repo", e.repository,
	}
	return e.executeCommand(ctx, args)
}

// Forget выполняет команду restic forget для удаления старых снимков.
// Если теги не указаны в конфигурации, используется тег директории.
func (e *Executor) Forget(ctx context.Context, cfg *config.ForgetConfig, directoryTag string) *CommandResult {
	args := []string{
		"forget",
		"--repo", e.repository,
	}

	if cfg.KeepLast > 0 {
		args = append(args, "--keep-last", fmt.Sprintf("%d", cfg.KeepLast))
	}
	if cfg.KeepDaily > 0 {
		args = append(args, "--keep-daily", fmt.Sprintf("%d", cfg.KeepDaily))
	}
	if cfg.KeepWeekly > 0 {
		args = append(args, "--keep-weekly", fmt.Sprintf("%d", cfg.KeepWeekly))
	}
	if cfg.KeepMonthly > 0 {
		args = append(args, "--keep-monthly", fmt.Sprintf("%d", cfg.KeepMonthly))
	}
	if cfg.KeepYearly > 0 {
		args = append(args, "--keep-yearly", fmt.Sprintf("%d", cfg.KeepYearly))
	}
	if cfg.KeepWithin != "" {
		args = append(args, "--keep-within", cfg.KeepWithin)
	}

	// Если теги указаны в конфигурации, используем их, иначе используем тег директории
	if len(cfg.Tags) > 0 {
		for _, tag := range cfg.Tags {
			args = append(args, "--tag", tag)
		}
	} else if directoryTag != "" {
		// Если теги не указаны, применяем forget только к снимкам с тегом директории
		args = append(args, "--tag", directoryTag)
	}

	return e.executeCommand(ctx, args)
}

// Prune выполняет команду restic prune для очистки неиспользуемых данных.
func (e *Executor) Prune(ctx context.Context) *CommandResult {
	args := []string{
		"prune",
		"--repo", e.repository,
	}
	return e.executeCommand(ctx, args)
}

// Check выполняет команду restic check для проверки целостности репозитория.
func (e *Executor) Check(ctx context.Context) *CommandResult {
	args := []string{
		"check",
		"--repo", e.repository,
	}
	return e.executeCommand(ctx, args)
}

// Snapshots выполняет команду restic snapshots для получения списка снимков.
func (e *Executor) Snapshots(ctx context.Context) *CommandResult {
	args := []string{
		"snapshots",
		"--repo", e.repository,
	}
	return e.executeCommand(ctx, args)
}
