package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tergum/internal/config"
	"tergum/internal/email"
	"tergum/internal/logger"
	"tergum/internal/orchestrator"
	"tergum/internal/report"
)

// buildEmailSubject формирует тему письма с именем сервера, статусом и датой.
func buildEmailSubject(rep *report.Report) string {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	date := time.Now().Format("2006-01-02 15:04:05")

	if rep.Failed > 0 {
		return fmt.Sprintf("Backup %s FAIL Errors: %d %s", hostname, rep.Failed, date)
	}
	return fmt.Sprintf("Backup %s SUCCESS %s", hostname, date)
}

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

	// Резервирование директорий и баз данных, обслуживание и проверка репозитория
	rep := orchestrator.New(cfg, log).Run(ctx)

	// Отправка отчёта по email (опционально)
	if cfg.Email != nil && cfg.Email.Configured() {
		subject := buildEmailSubject(rep)
		body := rep.ToHTML()

		log.Info("Отправка отчёта по email", "recipients", len(cfg.Email.To))

		if err := email.SendReport(*cfg.Email, cfg.Parsed.Email, subject, body); err != nil {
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
