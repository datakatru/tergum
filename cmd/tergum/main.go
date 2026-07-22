package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tergum/internal/backup"
	"tergum/internal/config"
	"tergum/internal/database"
	"tergum/internal/email"
	"tergum/internal/logger"
	"tergum/internal/report"
)

func main() {
	// Получаем директорию исполняемого файла для поиска config.toml по умолчанию
	execPath, err := os.Executable()
	if err != nil {
		// Если не удалось получить путь, используем текущую директорию
		execPath = "."
	}
	execDir := filepath.Dir(execPath)
	defaultConfigPath := filepath.Join(execDir, "config.toml")

	configPath := flag.String("config", defaultConfigPath, "путь к файлу конфигурации")
	flag.Parse()

	// Загрузка конфигурации
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка загрузки конфигурации: %v\n", err)
		os.Exit(1)
	}

	// Настройка логгера
	log, err := logger.Setup(cfg.Log)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка настройки логгера: %v\n", err)
		os.Exit(1)
	}

	log.Info("Запуск программы резервирования данных", "config", *configPath)

	// Создание контекста с обработкой сигналов
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-sigChan
		log.Warn("Получен сигнал прерывания, завершение работы...")
		cancel()
	}()

	// Создание отчёта
	rep := report.NewReport()
	rep.AddLogMessage(fmt.Sprintf("Начало резервирования в %s", time.Now().Format("2006-01-02 15:04:05")))

	log.Info("Параметры резервирования",
		"repository", cfg.Restic.Repository,
		"directories", len(cfg.Backup.Directories),
		"databases", len(cfg.Backup.Databases),
		"auto_init", cfg.Restic.AutoInit,
	)
	log.Info("Таймауты операций",
		"repository_check", formatTimeout(cfg.Parsed.RepositoryCheck),
		"restic_backup", formatTimeout(cfg.Parsed.ResticBackup),
		"restic_maintenance", formatTimeout(cfg.Parsed.ResticMaintenance),
		"database_list", formatTimeout(cfg.Parsed.DatabaseList),
		"database_dump", formatTimeout(cfg.Parsed.DatabaseDump),
		"email", formatTimeout(cfg.Parsed.Email),
	)

	// Создание исполнителя резервирования
	executor := backup.NewExecutor(cfg.Restic)

	// Проверка существования репозитория и инициализация при необходимости
	if cfg.Restic.AutoInit {
		log.Info("Проверка существования репозитория (restic snapshots); при SFTP/SSH подключение может занять время")
		repoCtx, repoCancel := config.WithTimeout(ctx, cfg.Parsed.RepositoryCheck)
		exists, repoErr := executor.RepositoryExists(repoCtx)
		repoCancel()
		if repoErr != nil {
			log.Error("Ошибка проверки репозитория", "error", repoErr)
			rep.AddLogMessage(fmt.Sprintf("Ошибка проверки репозитория: %v", repoErr))
		} else if !exists {
			log.Info("Репозиторий не существует, выполняется инициализация")
			initCtx, initCancel := config.WithTimeout(ctx, cfg.Parsed.ResticMaintenance)
			initResult := executor.Init(initCtx)
			initCancel()
			if initResult.Success {
				log.Info("Репозиторий успешно инициализирован")
				rep.AddLogMessage("Репозиторий успешно инициализирован")
			} else {
				log.Error("Ошибка инициализации репозитория", "error", initResult.Error)
				rep.AddLogMessage(fmt.Sprintf("Ошибка инициализации репозитория: %v", initResult.Error))
			}
		} else {
			log.Info("Репозиторий существует")
		}
	}

	// Создание dumper для баз данных
	dbDumper := database.NewDumper()

	log.Info("Начало резервирования директорий", "count", len(cfg.Backup.Directories))

	// Выполнение резервирования для каждой директории с последующими forget/prune
	for i, dir := range cfg.Backup.Directories {
		log.Info("Резервирование директории", "directory", dir.Name, "tag", dir.Tag)

		// Выполнение резервирования
		backupCtx, backupCancel := config.WithTimeout(ctx, cfg.Parsed.ResticBackup)
		result := executor.Backup(backupCtx, dir)
		backupCancel()
		rep.AddResult(result)

		if result.Success {
			log.Info("Резервирование успешно",
				"directory", result.DirectoryName,
				"tag", result.Tag,
				"duration", result.Duration)
			rep.AddLogMessage(fmt.Sprintf("Успешно: %s (тег: %s) - %s", result.DirectoryName, result.Tag, result.Duration.Round(time.Second)))

			runMaintenance(ctx, log, rep, executor, cfg.Parsed.ResticMaintenance, dir.Name, dir.Tag, dir.Forget, dir.Prune)
		} else {
			log.Error("Ошибка резервирования",
				"directory", result.DirectoryName,
				"tag", result.Tag,
				"error", result.Error)
			rep.AddLogMessage(fmt.Sprintf("Ошибка: %s (тег: %s) - %v", result.DirectoryName, result.Tag, result.Error))
		}

		// Добавляем разделитель между директориями в логе
		if i < len(cfg.Backup.Directories)-1 {
			rep.AddLogMessage("---")
		}
	}

	// Резервирование баз данных
	log.Info("Начало резервирования баз данных", "count", len(cfg.Backup.Databases))

	for i, db := range cfg.Backup.Databases {
		databasesToBackup := make([]config.DatabaseConfig, 0, 1)
		if db.AllDatabases {
			log.Info("Получение списка всех баз данных",
				"database", db.Name,
				"type", db.Type)

			listCtx, listCancel := config.WithTimeout(ctx, cfg.Parsed.DatabaseList)
			databaseNames, err := dbDumper.ListDatabases(listCtx, db)
			listCancel()
			if err != nil {
				log.Error("Ошибка получения списка баз данных",
					"database", db.Name,
					"error", err)
				rep.AddLogMessage(fmt.Sprintf("Ошибка получения списка баз данных для %s: %v", db.Name, err))
				continue
			}

			for _, databaseName := range databaseNames {
				databasesToBackup = append(databasesToBackup, dbDumper.BuildPerDatabaseConfig(db, databaseName))
			}
			log.Info("Получен список баз данных",
				"database", db.Name,
				"count", len(databasesToBackup))
		} else {
			databasesToBackup = append(databasesToBackup, db)
		}

		for _, currentDB := range databasesToBackup {
			dumpCtx, dumpCancel := config.WithTimeout(ctx, cfg.Parsed.DatabaseDump)

			log.Info("Резервирование базы данных",
				"database", currentDB.Name,
				"type", currentDB.Type,
				"tag", currentDB.Tag)

			startedAt := time.Now()

			// Создание команды для дампа базы данных
			dumpCmd, err := dbDumper.CreateDumpCommand(dumpCtx, currentDB)
			if err != nil {
				log.Error("Ошибка создания команды дампа базы данных",
					"database", currentDB.Name,
					"error", err)
				rep.AddLogMessage(fmt.Sprintf("Ошибка создания команды дампа %s: %v", currentDB.Name, err))
				dumpCancel()
				continue
			}

			// Создаём pipe для передачи данных из дампа в restic
			dumpStdout, err := dumpCmd.Command.StdoutPipe()
			if err != nil {
				log.Error("Ошибка создания pipe для дампа",
					"database", currentDB.Name,
					"error", err)
				rep.AddLogMessage(fmt.Sprintf("Ошибка создания pipe для %s: %v", currentDB.Name, err))
				dumpCancel()
				continue
			}

			log.Info("Запуск команды дампа",
				"database", currentDB.Name,
				"db", currentDB.Database,
				"type", currentDB.Type,
				"host", currentDB.Host,
				"tool", dumpCmd.Command.Path,
			)

			// Запускаем команду дампа
			if err := dumpCmd.Command.Start(); err != nil {
				log.Error("Ошибка запуска команды дампа",
					"database", currentDB.Name,
					"error", err)
				rep.AddLogMessage(fmt.Sprintf("Ошибка запуска команды дампа %s: %v", currentDB.Name, err))
				dumpCancel()
				continue
			}

			log.Info("Передача дампа в restic", "database", currentDB.Name, "tag", currentDB.Tag)

			// Резервируем данные из stdin напрямую в restic
			backupResult := executor.BackupFromStdin(dumpCtx, currentDB.Name, currentDB.Tag, dumpCmd.StdinFilename, dumpStdout)

			// Ждём завершения команды дампа
			dumpErr := dumpCmd.Command.Wait()
			if dumpErr != nil {
				log.Error("Ошибка выполнения команды дампа",
					"database", currentDB.Name,
					"error", dumpErr)
				if backupResult.Success {
					backupResult.Success = false
					backupResult.Error = fmt.Errorf("ошибка создания дампа: %w", dumpErr)
				}
			} else {
				log.Info("Команда дампа завершена", "database", currentDB.Name)
			}

			// Создаём результат для БД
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

			rep.AddResult(result)

			if result.Success {
				log.Info("Резервирование базы данных успешно",
					"database", currentDB.Name,
					"tag", currentDB.Tag,
					"duration", result.Duration)
				rep.AddLogMessage(fmt.Sprintf("Успешно: %s (тег: %s) - %s", currentDB.Name, currentDB.Tag, result.Duration.Round(time.Second)))

				runMaintenance(ctx, log, rep, executor, cfg.Parsed.ResticMaintenance, currentDB.Name, currentDB.Tag, currentDB.Forget, currentDB.Prune)
			} else {
				log.Error("Ошибка резервирования базы данных",
					"database", currentDB.Name,
					"tag", currentDB.Tag,
					"error", result.Error)
				rep.AddLogMessage(fmt.Sprintf("Ошибка: %s (тег: %s) - %v", currentDB.Name, currentDB.Tag, result.Error))
			}
			dumpCancel()
		}

		// Добавляем разделитель между базами данных в логе
		if i < len(cfg.Backup.Databases)-1 {
			rep.AddLogMessage("---")
		}
	}

	// Выполнение check для проверки целостности репозитория
	log.Info("Выполнение проверки целостности репозитория")
	checkCtx, checkCancel := config.WithTimeout(ctx, cfg.Parsed.ResticMaintenance)
	checkResult := executor.Check(checkCtx)
	checkCancel()
	rep.CheckResult = checkResult
	if checkResult.Success {
		log.Info("Проверка целостности репозитория успешна")
		rep.AddLogMessage("Проверка целостности репозитория успешна")
	} else {
		log.Error("Ошибка проверки целостности репозитория", "error", checkResult.Error)
		rep.AddLogMessage(fmt.Sprintf("Ошибка проверки целостности репозитория: %v", checkResult.Error))
	}

	// Получение списка снимков
	log.Info("Получение списка снимков")
	snapCtx, snapCancel := config.WithTimeout(ctx, cfg.Parsed.ResticMaintenance)
	snapshotsResult := executor.Snapshots(snapCtx)
	snapCancel()
	if snapshotsResult.Success {
		rep.Snapshots = snapshotsResult.Output
		log.Info("Список снимков получен")
		rep.AddLogMessage("Список снимков получен")
	} else {
		log.Error("Ошибка получения списка снимков", "error", snapshotsResult.Error)
		rep.AddLogMessage(fmt.Sprintf("Ошибка получения списка снимков: %v", snapshotsResult.Error))
	}

	// Завершение формирования отчёта
	rep.Finalize()
	rep.AddLogMessage(fmt.Sprintf("Завершение резервирования в %s", time.Now().Format("2006-01-02 15:04:05")))

	log.Info("Резервирование завершено",
		"total", rep.Total,
		"successful", rep.Successful,
		"failed", rep.Failed,
		"duration", rep.Duration)

	// Отправка отчёта по email (опционально)
	if cfg.Email != nil && cfg.Email.Configured() {
		emailSender := email.NewSender(*cfg.Email)
		subject := fmt.Sprintf("Отчёт о резервировании данных - %s", time.Now().Format("2006-01-02 15:04:05"))
		body := rep.ToHTML()

		log.Info("Отправка отчёта по email", "recipients", len(cfg.Email.To))

		err := sendEmailWithTimeout(cfg.Parsed.Email, func() error {
			return emailSender.Send(subject, body, true)
		})
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				log.Error("Превышен таймаут отправки email", "timeout", cfg.Parsed.Email)
			} else {
				log.Error("Ошибка отправки email", "error", err)
			}
			// Не завершаем программу с ошибкой, так как резервирование могло быть успешным
		} else {
			log.Info("Отчёт успешно отправлен по email")
		}
	} else {
		log.Info("Email не настроен, отправка отчёта пропущена")
	}

	// Вывод отчёта в консоль
	fmt.Println("\n" + rep.ToText())

	if rep.Failed > 0 {
		os.Exit(1)
	}
}

// runMaintenance выполняет forget и/или prune (если включены в конфигурации)
// для директории или базы данных с указанными именем и тегом, обновляя лог и отчёт.
func runMaintenance(ctx context.Context, log *slog.Logger, rep *report.Report, executor *backup.Executor, timeout time.Duration, name, tag string, forget *config.ForgetConfig, prune *config.PruneConfig) {
	if forget != nil && forget.Enabled {
		log.Info("Выполнение команды forget", "name", name, "tag", tag)
		forgetCtx, forgetCancel := config.WithTimeout(ctx, timeout)
		forgetResult := executor.Forget(forgetCtx, forget, tag)
		forgetCancel()
		if forgetResult.Success {
			log.Info("Команда forget выполнена успешно", "name", name)
			rep.AddLogMessage(fmt.Sprintf("Команда forget для %s выполнена успешно", name))
		} else {
			log.Error("Ошибка выполнения команды forget", "name", name, "error", forgetResult.Error)
			rep.AddLogMessage(fmt.Sprintf("Ошибка выполнения команды forget для %s: %v", name, forgetResult.Error))
		}
	}

	if prune != nil && prune.Enabled {
		log.Info("Выполнение команды prune", "name", name, "tag", tag)
		pruneCtx, pruneCancel := config.WithTimeout(ctx, timeout)
		pruneResult := executor.Prune(pruneCtx)
		pruneCancel()
		if pruneResult.Success {
			log.Info("Команда prune выполнена успешно", "name", name)
			rep.AddLogMessage(fmt.Sprintf("Команда prune для %s выполнена успешно", name))
		} else {
			log.Error("Ошибка выполнения команды prune", "name", name, "error", pruneResult.Error)
			rep.AddLogMessage(fmt.Sprintf("Ошибка выполнения команды prune для %s: %v", name, pruneResult.Error))
		}
	}
}

func formatTimeout(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	return d.String()
}

func sendEmailWithTimeout(timeout time.Duration, send func() error) error {
	if timeout <= 0 {
		return send()
	}

	done := make(chan error, 1)
	go func() {
		done <- send()
	}()

	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return context.DeadlineExceeded
	}
}
