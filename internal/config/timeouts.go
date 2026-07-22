package config

import (
	"context"
	"fmt"
	"time"
)

// TimeoutConfig задаёт таймауты операций (строки Go: "30s", "5m", "1h").
// Пустое значение или "0" — использовать значение по умолчанию; "off" — без ограничения.
type TimeoutConfig struct {
	RepositoryCheck   string `mapstructure:"repository_check"`
	ResticBackup      string `mapstructure:"restic_backup"`
	ResticMaintenance string `mapstructure:"restic_maintenance"`
	DatabaseList      string `mapstructure:"database_list"`
	DatabaseDump      string `mapstructure:"database_dump"`
	Email             string `mapstructure:"email"`
}

// ParsedTimeouts содержит разобранные длительности (0 = без таймаута).
type ParsedTimeouts struct {
	RepositoryCheck   time.Duration
	ResticBackup      time.Duration
	ResticMaintenance time.Duration
	DatabaseList      time.Duration
	DatabaseDump      time.Duration
	Email             time.Duration
}

const (
	defaultRepositoryCheck   = 5 * time.Minute
	defaultResticMaintenance = 30 * time.Minute
	defaultDatabaseList      = 5 * time.Minute
	defaultDatabaseDump      = 2 * time.Hour
	defaultEmail             = 5 * time.Minute
)

func parseTimeouts(raw TimeoutConfig) (ParsedTimeouts, error) {
	var out ParsedTimeouts
	var err error

	if out.RepositoryCheck, err = parseDuration(raw.RepositoryCheck, defaultRepositoryCheck); err != nil {
		return out, fmt.Errorf("timeouts.repository_check: %w", err)
	}
	if out.ResticBackup, err = parseDuration(raw.ResticBackup, 0); err != nil {
		return out, fmt.Errorf("timeouts.restic_backup: %w", err)
	}
	if out.ResticMaintenance, err = parseDuration(raw.ResticMaintenance, defaultResticMaintenance); err != nil {
		return out, fmt.Errorf("timeouts.restic_maintenance: %w", err)
	}
	if out.DatabaseList, err = parseDuration(raw.DatabaseList, defaultDatabaseList); err != nil {
		return out, fmt.Errorf("timeouts.database_list: %w", err)
	}
	if out.DatabaseDump, err = parseDuration(raw.DatabaseDump, defaultDatabaseDump); err != nil {
		return out, fmt.Errorf("timeouts.database_dump: %w", err)
	}
	if out.Email, err = parseDuration(raw.Email, defaultEmail); err != nil {
		return out, fmt.Errorf("timeouts.email: %w", err)
	}

	return out, nil
}

func parseDuration(value string, defaultVal time.Duration) (time.Duration, error) {
	switch value {
	case "", "0":
		return defaultVal, nil
	case "off", "none", "-":
		return 0, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("отрицательная длительность: %s", value)
	}
	return d, nil
}

// WithTimeout возвращает контекст с таймаутом; при d <= 0 возвращает исходный контекст.
func WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return parent, func() {}
	}
	return context.WithTimeout(parent, d)
}
