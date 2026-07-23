// Package orchestrator реализует полный цикл резервирования: проверку/инициализацию
// репозитория, резервирование директорий и баз данных, обслуживание (forget/prune),
// проверку целостности репозитория и формирование итогового отчёта.
package orchestrator

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"tergum/internal/backup"
	"tergum/internal/config"
	"tergum/internal/database"
	"tergum/internal/mailcow"
	"tergum/internal/report"
)

// Runner выполняет резервирование согласно конфигурации.
type Runner struct {
	cfg      *config.Config
	log      *slog.Logger
	executor *backup.Executor
	dbDumper *database.Dumper
	rep      *report.Report
}

// New создаёт Runner для указанной конфигурации.
func New(cfg *config.Config, log *slog.Logger) *Runner {
	return &Runner{
		cfg:      cfg,
		log:      log,
		executor: backup.NewExecutor(cfg.Restic),
		dbDumper: database.NewDumper(),
		rep:      report.NewReport(),
	}
}

// Run выполняет полный цикл резервирования и возвращает итоговый отчёт.
func (r *Runner) Run(ctx context.Context) *report.Report {
	r.rep.AddLogMessage(fmt.Sprintf("Начало резервирования в %s", time.Now().Format("2006-01-02 15:04:05")))

	r.log.Info("Параметры резервирования",
		"repository", r.cfg.Restic.Repository,
		"directories", len(r.cfg.Backup.Directories),
		"databases", len(r.cfg.Backup.Databases),
		"auto_init", r.cfg.Restic.AutoInit,
	)
	r.log.Info("Таймауты операций",
		"repository_check", formatTimeout(r.cfg.Parsed.RepositoryCheck),
		"restic_backup", formatTimeout(r.cfg.Parsed.ResticBackup),
		"restic_maintenance", formatTimeout(r.cfg.Parsed.ResticMaintenance),
		"database_list", formatTimeout(r.cfg.Parsed.DatabaseList),
		"database_dump", formatTimeout(r.cfg.Parsed.DatabaseDump),
		"email", formatTimeout(r.cfg.Parsed.Email),
	)

	r.ensureRepository(ctx)
	r.backupDirectories(ctx)
	r.backupDatabases(ctx)
	r.backupMailcow(ctx)
	r.checkAndSnapshots(ctx)

	r.rep.Finalize()
	r.rep.AddLogMessage(fmt.Sprintf("Завершение резервирования в %s", time.Now().Format("2006-01-02 15:04:05")))

	r.log.Info("Резервирование завершено",
		"total", r.rep.Total,
		"successful", r.rep.Successful,
		"failed", r.rep.Failed,
		"duration", r.rep.Duration)

	return r.rep
}

// ensureRepository проверяет существование репозитория и инициализирует его,
// если это включено в конфигурации (restic.auto_init).
func (r *Runner) ensureRepository(ctx context.Context) {
	if !r.cfg.Restic.AutoInit {
		return
	}

	r.log.Info("Проверка существования репозитория (restic snapshots); при SFTP/SSH подключение может занять время")
	repoCtx, repoCancel := config.WithTimeout(ctx, r.cfg.Parsed.RepositoryCheck)
	exists, repoErr := r.executor.RepositoryExists(repoCtx)
	repoCancel()
	if repoErr != nil {
		r.log.Error("Ошибка проверки репозитория", "error", repoErr)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка проверки репозитория: %v", repoErr))
		return
	}
	if exists {
		r.log.Info("Репозиторий существует")
		return
	}

	r.log.Info("Репозиторий не существует, выполняется инициализация")
	initCtx, initCancel := config.WithTimeout(ctx, r.cfg.Parsed.ResticMaintenance)
	initResult := r.executor.Init(initCtx)
	initCancel()
	if initResult.Success {
		r.log.Info("Репозиторий успешно инициализирован")
		r.rep.AddLogMessage("Репозиторий успешно инициализирован")
	} else {
		r.log.Error("Ошибка инициализации репозитория", "error", initResult.Error, "output", initResult.Output)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка инициализации репозитория: %v", initResult.Error))
	}
}

// backupDirectories резервирует все директории из конфигурации, выполняя
// forget/prune для каждой из них при успешном резервировании.
func (r *Runner) backupDirectories(ctx context.Context) {
	r.log.Info("Начало резервирования директорий", "count", len(r.cfg.Backup.Directories))

	for i, dir := range r.cfg.Backup.Directories {
		r.log.Info("Резервирование директории", "directory", dir.Name, "tag", dir.Tag)

		backupCtx, backupCancel := config.WithTimeout(ctx, r.cfg.Parsed.ResticBackup)
		result := r.executor.Backup(backupCtx, dir)
		backupCancel()
		r.rep.AddResult(result)

		if result.Success {
			r.log.Info("Резервирование успешно",
				"directory", result.DirectoryName,
				"tag", result.Tag,
				"duration", result.Duration)
			r.rep.AddLogMessage(fmt.Sprintf("Успешно: %s (тег: %s) - %s", result.DirectoryName, result.Tag, result.Duration.Round(time.Second)))

			r.runMaintenance(ctx, dir.Name, dir.Tag, dir.Forget, dir.Prune)
		} else {
			r.log.Error("Ошибка резервирования",
				"directory", result.DirectoryName,
				"tag", result.Tag,
				"error", result.Error,
				"output", result.Output)
			r.rep.AddLogMessage(fmt.Sprintf("Ошибка: %s (тег: %s) - %v", result.DirectoryName, result.Tag, result.Error))
		}

		if i < len(r.cfg.Backup.Directories)-1 {
			r.rep.AddLogMessage("---")
		}
	}
}

// backupDatabases резервирует все базы данных из конфигурации, разворачивая
// all_databases в список конкретных баз перед резервированием каждой из них.
func (r *Runner) backupDatabases(ctx context.Context) {
	r.log.Info("Начало резервирования баз данных", "count", len(r.cfg.Backup.Databases))

	for i, db := range r.cfg.Backup.Databases {
		targets, err := r.resolveDatabaseTargets(ctx, db)
		if err != nil {
			continue
		}

		for _, currentDB := range targets {
			r.backupOneDatabase(ctx, currentDB)
		}

		if i < len(r.cfg.Backup.Databases)-1 {
			r.rep.AddLogMessage("---")
		}
	}
}

// resolveDatabaseTargets возвращает список конкретных баз для резервирования:
// либо саму db, либо (если задан all_databases) конфигурацию для каждой базы,
// полученной через ListDatabases.
func (r *Runner) resolveDatabaseTargets(ctx context.Context, db config.DatabaseConfig) ([]config.DatabaseConfig, error) {
	if !db.AllDatabases {
		return []config.DatabaseConfig{db}, nil
	}

	r.log.Info("Получение списка всех баз данных",
		"database", db.Name,
		"type", db.Type)

	listCtx, listCancel := config.WithTimeout(ctx, r.cfg.Parsed.DatabaseList)
	databaseNames, err := r.dbDumper.ListDatabases(listCtx, db)
	listCancel()
	if err != nil {
		r.log.Error("Ошибка получения списка баз данных",
			"database", db.Name,
			"error", err)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка получения списка баз данных для %s: %v", db.Name, err))
		return nil, err
	}

	targets := make([]config.DatabaseConfig, 0, len(databaseNames))
	for _, databaseName := range databaseNames {
		targets = append(targets, r.dbDumper.BuildPerDatabaseConfig(db, databaseName))
	}
	r.log.Info("Получен список баз данных",
		"database", db.Name,
		"count", len(targets))

	return targets, nil
}

// backupOneDatabase создаёт дамп базы данных и передаёт его напрямую в restic
// через pipe, затем выполняет forget/prune при успехе.
func (r *Runner) backupOneDatabase(ctx context.Context, currentDB config.DatabaseConfig) {
	dumpCtx, dumpCancel := config.WithTimeout(ctx, r.cfg.Parsed.DatabaseDump)
	defer dumpCancel()

	r.log.Info("Резервирование базы данных",
		"database", currentDB.Name,
		"type", currentDB.Type,
		"tag", currentDB.Tag)

	startedAt := time.Now()

	dumpCmd, err := r.dbDumper.CreateDumpCommand(dumpCtx, currentDB)
	if err != nil {
		r.log.Error("Ошибка создания команды дампа базы данных",
			"database", currentDB.Name,
			"error", err)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка создания команды дампа %s: %v", currentDB.Name, err))
		return
	}

	dumpStdout, err := dumpCmd.Command.StdoutPipe()
	if err != nil {
		r.log.Error("Ошибка создания pipe для дампа",
			"database", currentDB.Name,
			"error", err)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка создания pipe для %s: %v", currentDB.Name, err))
		return
	}

	r.log.Info("Запуск команды дампа",
		"database", currentDB.Name,
		"db", currentDB.Database,
		"type", currentDB.Type,
		"host", currentDB.Host,
		"tool", dumpCmd.Command.Path,
	)

	if err := dumpCmd.Command.Start(); err != nil {
		r.log.Error("Ошибка запуска команды дампа",
			"database", currentDB.Name,
			"error", err)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка запуска команды дампа %s: %v", currentDB.Name, err))
		return
	}

	r.log.Info("Передача дампа в restic", "database", currentDB.Name, "tag", currentDB.Tag)

	backupResult := r.executor.BackupFromStdin(dumpCtx, currentDB.Name, currentDB.Tag, dumpCmd.StdinFilename, dumpStdout)

	dumpErr := dumpCmd.Command.Wait()
	if dumpErr != nil {
		r.log.Error("Ошибка выполнения команды дампа",
			"database", currentDB.Name,
			"error", dumpErr)
		if backupResult.Success {
			backupResult.Success = false
			backupResult.Error = fmt.Errorf("ошибка создания дампа: %w", dumpErr)
		}
	} else {
		r.log.Info("Команда дампа завершена", "database", currentDB.Name)
	}

	result := &backup.Result{
		DirectoryName: currentDB.Name,
		Tag:           currentDB.Tag,
		Path:          "stdin",
		Success:       backupResult.Success,
		Error:         backupResult.Error,
		Output:        backupResult.Output,
		StartedAt:     startedAt,
		FinishedAt:    backupResult.FinishedAt,
	}
	result.Duration = result.FinishedAt.Sub(result.StartedAt)

	r.rep.AddResult(result)

	if result.Success {
		r.log.Info("Резервирование базы данных успешно",
			"database", currentDB.Name,
			"tag", currentDB.Tag,
			"duration", result.Duration)
		r.rep.AddLogMessage(fmt.Sprintf("Успешно: %s (тег: %s) - %s", currentDB.Name, currentDB.Tag, result.Duration.Round(time.Second)))

		r.runMaintenance(ctx, currentDB.Name, currentDB.Tag, currentDB.Forget, currentDB.Prune)
	} else {
		r.log.Error("Ошибка резервирования базы данных",
			"database", currentDB.Name,
			"tag", currentDB.Tag,
			"error", result.Error,
			"output", result.Output)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка: %s (тег: %s) - %v", currentDB.Name, currentDB.Tag, result.Error))
	}
}

// backupMailcow резервирует все конфигурации mailcow: запускает официальный
// скрипт резервного копирования и загружает созданный им бэкап в restic.
func (r *Runner) backupMailcow(ctx context.Context) {
	r.log.Info("Начало резервирования mailcow", "count", len(r.cfg.Backup.Mailcow))

	for i, mc := range r.cfg.Backup.Mailcow {
		r.backupOneMailcow(ctx, mc)

		if i < len(r.cfg.Backup.Mailcow)-1 {
			r.rep.AddLogMessage("---")
		}
	}
}

// backupOneMailcow запускает скрипт резервного копирования mailcow, перемещает
// созданную им поддиректорию на постоянный путь restic_path (чтобы restic получал
// на вход один и тот же путь при каждом запуске), загружает его в restic и после
// успешной загрузки удаляет с локального диска. При ошибке загрузки в restic
// локальная копия сохраняется для ручной проверки.
func (r *Runner) backupOneMailcow(ctx context.Context, mc config.MailcowConfig) {
	r.log.Info("Запуск скрипта резервного копирования mailcow",
		"name", mc.Name,
		"script_dir", mc.ScriptDir,
		"backup_dir", mc.BackupDir)

	scriptResult := mailcow.RunBackupScript(ctx, mc)
	if !scriptResult.Success {
		r.log.Error("Ошибка выполнения скрипта резервного копирования mailcow", "name", mc.Name, "error", scriptResult.Error, "output", scriptResult.Output)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка резервного копирования mailcow %s: %v", mc.Name, scriptResult.Error))
		return
	}

	r.log.Info("Скрипт резервного копирования mailcow завершён",
		"name", mc.Name,
		"backup_path", scriptResult.BackupPath,
		"duration", scriptResult.Duration)

	if err := mailcow.MoveToResticPath(scriptResult.BackupPath, mc.ResticPath); err != nil {
		r.log.Error("Ошибка перемещения бэкапа mailcow в restic_path", "name", mc.Name, "restic_path", mc.ResticPath, "error", err)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка резервного копирования mailcow %s: %v", mc.Name, err))
		return
	}

	backupCtx, backupCancel := config.WithTimeout(ctx, r.cfg.Parsed.ResticBackup)
	result := r.executor.Backup(backupCtx, config.DirectoryConfig{
		Name: mc.Name,
		Path: mc.ResticPath,
		Tag:  mc.Tag,
	})
	backupCancel()
	r.rep.AddResult(result)

	if !result.Success {
		r.log.Error("Ошибка резервирования mailcow",
			"name", result.DirectoryName,
			"tag", result.Tag,
			"error", result.Error,
			"output", result.Output)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка: %s (тег: %s) - %v", result.DirectoryName, result.Tag, result.Error))
		r.log.Warn("Локальная копия бэкапа mailcow не удалена из-за ошибки загрузки в restic", "name", mc.Name, "path", mc.ResticPath)
		return
	}

	r.log.Info("Резервирование mailcow успешно",
		"name", result.DirectoryName,
		"tag", result.Tag,
		"duration", result.Duration)
	r.rep.AddLogMessage(fmt.Sprintf("Успешно: %s (тег: %s) - %s", result.DirectoryName, result.Tag, result.Duration.Round(time.Second)))

	if err := mailcow.CleanupBackup(mc.ResticPath); err != nil {
		r.log.Error("Ошибка удаления локальной копии бэкапа mailcow после загрузки в restic", "name", mc.Name, "path", mc.ResticPath, "error", err)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка удаления локальной копии бэкапа mailcow %s: %v", mc.Name, err))
	} else {
		r.log.Info("Локальная копия бэкапа mailcow удалена после загрузки в restic", "name", mc.Name, "path", mc.ResticPath)
	}

	r.runMaintenance(ctx, mc.Name, mc.Tag, mc.Forget, mc.Prune)
}

// checkAndSnapshots выполняет проверку целостности репозитория и получает
// список снимков, записывая результаты в отчёт.
func (r *Runner) checkAndSnapshots(ctx context.Context) {
	r.log.Info("Выполнение проверки целостности репозитория")
	checkCtx, checkCancel := config.WithTimeout(ctx, r.cfg.Parsed.ResticMaintenance)
	checkResult := r.executor.Check(checkCtx)
	checkCancel()
	r.rep.CheckResult = checkResult
	if checkResult.Success {
		r.log.Info("Проверка целостности репозитория успешна")
		r.rep.AddLogMessage("Проверка целостности репозитория успешна")
	} else {
		r.log.Error("Ошибка проверки целостности репозитория", "error", checkResult.Error, "output", checkResult.Output)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка проверки целостности репозитория: %v", checkResult.Error))
	}

	r.log.Info("Получение списка снимков")
	snapCtx, snapCancel := config.WithTimeout(ctx, r.cfg.Parsed.ResticMaintenance)
	snapshotsResult := r.executor.Snapshots(snapCtx)
	snapCancel()
	if snapshotsResult.Success {
		r.rep.Snapshots = snapshotsResult.Output
		r.log.Info("Список снимков получен")
		r.rep.AddLogMessage("Список снимков получен")
	} else {
		r.log.Error("Ошибка получения списка снимков", "error", snapshotsResult.Error, "output", snapshotsResult.Output)
		r.rep.AddLogMessage(fmt.Sprintf("Ошибка получения списка снимков: %v", snapshotsResult.Error))
	}
}

// runMaintenance выполняет forget и/или prune (если включены в конфигурации)
// для директории или базы данных с указанными именем и тегом, обновляя лог и отчёт.
func (r *Runner) runMaintenance(ctx context.Context, name, tag string, forget *config.ForgetConfig, prune *config.PruneConfig) {
	timeout := r.cfg.Parsed.ResticMaintenance

	if forget != nil && forget.Enabled {
		r.log.Info("Выполнение команды forget", "name", name, "tag", tag)
		forgetCtx, forgetCancel := config.WithTimeout(ctx, timeout)
		forgetResult := r.executor.Forget(forgetCtx, forget, tag)
		forgetCancel()
		if forgetResult.Success {
			r.log.Info("Команда forget выполнена успешно", "name", name)
			r.rep.AddLogMessage(fmt.Sprintf("Команда forget для %s выполнена успешно", name))
		} else {
			r.log.Error("Ошибка выполнения команды forget", "name", name, "error", forgetResult.Error, "output", forgetResult.Output)
			r.rep.AddLogMessage(fmt.Sprintf("Ошибка выполнения команды forget для %s: %v", name, forgetResult.Error))
		}
	}

	if prune != nil && prune.Enabled {
		r.log.Info("Выполнение команды prune", "name", name, "tag", tag)
		pruneCtx, pruneCancel := config.WithTimeout(ctx, timeout)
		pruneResult := r.executor.Prune(pruneCtx)
		pruneCancel()
		if pruneResult.Success {
			r.log.Info("Команда prune выполнена успешно", "name", name)
			r.rep.AddLogMessage(fmt.Sprintf("Команда prune для %s выполнена успешно", name))
		} else {
			r.log.Error("Ошибка выполнения команды prune", "name", name, "error", pruneResult.Error, "output", pruneResult.Output)
			r.rep.AddLogMessage(fmt.Sprintf("Ошибка выполнения команды prune для %s: %v", name, pruneResult.Error))
		}
	}
}

func formatTimeout(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	return d.String()
}
