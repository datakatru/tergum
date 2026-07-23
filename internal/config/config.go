package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/go-playground/validator/v10"
	"github.com/spf13/viper"
)

// Config представляет основную конфигурацию приложения.
type Config struct {
	Restic   ResticConfig   `mapstructure:"restic" validate:"required"`
	Backup   BackupConfig   `mapstructure:"backup" validate:"required"`
	Email    *EmailConfig   `mapstructure:"email"`
	Log      LogConfig      `mapstructure:"log" validate:"required"`
	Timeouts TimeoutConfig  `mapstructure:"timeouts"`
	Parsed   ParsedTimeouts `mapstructure:"-"`
}

// ResticConfig содержит настройки утилиты restic.
type ResticConfig struct {
	Path       string            `mapstructure:"path" validate:"required"`
	Repository string            `mapstructure:"repository" validate:"required"`
	Password   string            `mapstructure:"password" validate:"required"`
	SSH        *SSHConfig        `mapstructure:"ssh"`
	AutoInit   bool              `mapstructure:"auto_init"` // Автоматически инициализировать репозиторий, если не существует
	Env        map[string]string `mapstructure:"env"`
}

// SSHConfig содержит настройки SSH для SFTP репозитория.
type SSHConfig struct {
	KeyFile  string `mapstructure:"key_file"`
	Password string `mapstructure:"password"`
	Port     int    `mapstructure:"port"`
	Command  string `mapstructure:"command"`
}

// BackupConfig содержит настройки резервирования.
type BackupConfig struct {
	Directories []DirectoryConfig `mapstructure:"directories" validate:"dive"`
	Databases   []DatabaseConfig  `mapstructure:"databases" validate:"dive"`
	Mailcow     []MailcowConfig   `mapstructure:"mailcow" validate:"dive"`
}

// ForgetConfig содержит настройки для команды restic forget.
type ForgetConfig struct {
	Enabled     bool     `mapstructure:"enabled"`
	KeepLast    int      `mapstructure:"keep_last"`    // Количество последних снимков
	KeepDaily   int      `mapstructure:"keep_daily"`   // Количество ежедневных снимков
	KeepWeekly  int      `mapstructure:"keep_weekly"`  // Количество еженедельных снимков
	KeepMonthly int      `mapstructure:"keep_monthly"` // Количество ежемесячных снимков
	KeepYearly  int      `mapstructure:"keep_yearly"`  // Количество ежегодных снимков
	KeepWithin  string   `mapstructure:"keep_within"`  // Хранить снимки в пределах времени (например, "1y2m3d")
	Tags        []string `mapstructure:"tags"`         // Теги для фильтрации
}

// PruneConfig содержит настройки для команды restic prune.
type PruneConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// DirectoryConfig описывает директорию для резервирования.
type DirectoryConfig struct {
	Name   string        `mapstructure:"name" validate:"required"`
	Path   string        `mapstructure:"path" validate:"required"`
	Tag    string        `mapstructure:"tag" validate:"required"`
	Forget *ForgetConfig `mapstructure:"forget"`
	Prune  *PruneConfig  `mapstructure:"prune"`
}

// DatabaseConfig описывает базу данных для резервирования.
type DatabaseConfig struct {
	Name         string        `mapstructure:"name" validate:"required"`
	Type         string        `mapstructure:"type" validate:"required,oneof=postgresql mysql"`
	Database     string        `mapstructure:"database"`
	AllDatabases bool          `mapstructure:"all_databases"`
	Username     string        `mapstructure:"username" validate:"required"`
	Password     string        `mapstructure:"password"` // опционально: peer/trust (PostgreSQL) или пользователь без пароля (MySQL)
	Host         string        `mapstructure:"host" validate:"required"`
	Port         int           `mapstructure:"port"`
	Tag          string        `mapstructure:"tag" validate:"required"`
	Forget       *ForgetConfig `mapstructure:"forget"`
	Prune        *PruneConfig  `mapstructure:"prune"`
}

// MailcowConfig описывает резервное копирование mailcow: сначала запускается
// официальный скрипт helper-scripts/backup_and_restore.sh с переменной окружения
// MAILCOW_BACKUP_LOCATION=BackupDir — mailcow создаёт внутри BackupDir ещё одну
// (с каждым разом новым именем) поддиректорию с самим бэкапом. Затем эта
// поддиректория перемещается (rename) на постоянный путь ResticPath, заменяя
// то, что было там раньше, и уже ResticPath загружается в restic как обычная
// директория — restic каждый раз получает на вход один и тот же путь, что
// позволяет ему находить родительский снимок для инкрементального резервирования.
// После успешной загрузки в restic содержимое ResticPath удаляется с диска.
type MailcowConfig struct {
	Name       string        `mapstructure:"name" validate:"required"`
	ScriptDir  string        `mapstructure:"script_dir" validate:"required"`  // каталог helper-scripts со скриптом backup_and_restore.sh
	BackupDir  string        `mapstructure:"backup_dir" validate:"required"`  // локальный каталог (MAILCOW_BACKUP_LOCATION), в котором скрипт создаёт поддиректорию с бэкапом
	ResticPath string        `mapstructure:"restic_path" validate:"required"` // постоянный локальный путь, на который перемещается бэкап перед загрузкой в restic, например "/backup/mailcow"; должен быть на одной файловой системе с backup_dir
	Items      string        `mapstructure:"items"`                           // что резервировать (аргумент скрипта после "backup"); по умолчанию "all"
	Tag        string        `mapstructure:"tag" validate:"required"`
	Forget     *ForgetConfig `mapstructure:"forget"`
	Prune      *PruneConfig  `mapstructure:"prune"`
}

// EmailConfig содержит настройки SMTP-сервера (секция опциональна).
type EmailConfig struct {
	SMTP SMTPConfig `mapstructure:"smtp" validate:"required"`
	To   []string   `mapstructure:"to" validate:"required,min=1"`
	From string     `mapstructure:"from" validate:"required,email"`
}

// Configured возвращает true, если заданы все обязательные параметры для отправки отчёта.
func (e *EmailConfig) Configured() bool {
	return e != nil &&
		e.From != "" &&
		len(e.To) > 0 &&
		e.SMTP.Host != "" &&
		e.SMTP.Port > 0
}

func (e *EmailConfig) hasAnyField() bool {
	if e == nil {
		return false
	}
	return e.From != "" ||
		len(e.To) > 0 ||
		e.SMTP.Host != "" ||
		e.SMTP.Port != 0 ||
		e.SMTP.Username != "" ||
		e.SMTP.Password != ""
}

// SMTPConfig содержит параметры SMTP-сервера.
type SMTPConfig struct {
	Host     string `mapstructure:"host" validate:"required"`
	Port     int    `mapstructure:"port" validate:"required,min=1,max=65535"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
	TLS      bool   `mapstructure:"tls"`
}

// LogConfig содержит настройки логирования.
type LogConfig struct {
	Level      string `mapstructure:"level" validate:"required,oneof=debug info warn error"`
	File       string `mapstructure:"file" validate:"required"`
	MaxSize    int    `mapstructure:"max_size" validate:"min=1"`
	MaxBackups int    `mapstructure:"max_backups" validate:"min=0"`
	MaxAge     int    `mapstructure:"max_age" validate:"min=0"`
	Compress   bool   `mapstructure:"compress"`
}

// Load загружает конфигурацию из файла.
func Load(path string) (*Config, error) {
	viper.SetConfigType("toml")
	viper.SetConfigFile(path)

	if err := viper.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("ошибка чтения конфигурации: %w", err)
	}

	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("ошибка парсинга конфигурации: %w", err)
	}

	validate := validator.New()
	if err := validate.Struct(&cfg); err != nil {
		return nil, fmt.Errorf("ошибка валидации конфигурации: %w", err)
	}

	// Проверка, что указаны хотя бы директории, базы данных или mailcow
	if len(cfg.Backup.Directories) == 0 && len(cfg.Backup.Databases) == 0 && len(cfg.Backup.Mailcow) == 0 {
		return nil, fmt.Errorf("необходимо указать хотя бы одну директорию, базу данных или mailcow для резервирования")
	}

	// Проверка существования файла restic
	if _, err := os.Stat(cfg.Restic.Path); err != nil {
		return nil, fmt.Errorf("restic не найден по пути %s: %w", cfg.Restic.Path, err)
	}

	// Если задан пароль SSH-ключа и не задана кастомная ssh-команда, для его подстановки
	// используется sshpass — проверяем, что он установлен, чтобы не упасть посреди backup.
	if cfg.Restic.SSH != nil && cfg.Restic.SSH.Password != "" && cfg.Restic.SSH.Command == "" {
		if _, err := exec.LookPath("sshpass"); err != nil {
			return nil, fmt.Errorf("restic.ssh.password задан, но утилита sshpass не найдена в PATH: установите пакет sshpass или используйте ключ без пароля/ssh-agent")
		}
	}

	// Проверка существования директорий для резервирования
	for _, dir := range cfg.Backup.Directories {
		absPath, err := filepath.Abs(dir.Path)
		if err != nil {
			return nil, fmt.Errorf("ошибка получения абсолютного пути для %s: %w", dir.Path, err)
		}
		if _, err := os.Stat(absPath); err != nil {
			return nil, fmt.Errorf("директория для резервирования не найдена: %s: %w", absPath, err)
		}
	}

	// Установка портов по умолчанию для баз данных
	for i := range cfg.Backup.Databases {
		if cfg.Backup.Databases[i].AllDatabases && cfg.Backup.Databases[i].Database != "" {
			return nil, fmt.Errorf("для базы %q нельзя одновременно указывать database и all_databases=true", cfg.Backup.Databases[i].Name)
		}
		if !cfg.Backup.Databases[i].AllDatabases && cfg.Backup.Databases[i].Database == "" {
			return nil, fmt.Errorf("для базы %q нужно указать database или установить all_databases=true", cfg.Backup.Databases[i].Name)
		}

		if cfg.Backup.Databases[i].Port == 0 {
			switch cfg.Backup.Databases[i].Type {
			case "postgresql":
				cfg.Backup.Databases[i].Port = 5432
			case "mysql":
				cfg.Backup.Databases[i].Port = 3306
			}
		}
	}

	// Проверка настроек mailcow: значение по умолчанию для items и существование путей
	for i := range cfg.Backup.Mailcow {
		mc := &cfg.Backup.Mailcow[i]
		if mc.Items == "" {
			mc.Items = "all"
		}

		scriptPath := filepath.Join(mc.ScriptDir, "backup_and_restore.sh")
		if _, err := os.Stat(scriptPath); err != nil {
			return nil, fmt.Errorf("скрипт резервного копирования mailcow не найден: %s: %w", scriptPath, err)
		}

		absBackupDir, err := filepath.Abs(mc.BackupDir)
		if err != nil {
			return nil, fmt.Errorf("ошибка получения абсолютного пути для %s: %w", mc.BackupDir, err)
		}
		if _, err := os.Stat(absBackupDir); err != nil {
			return nil, fmt.Errorf("каталог для локальных бэкапов mailcow не найден: %s: %w", absBackupDir, err)
		}

		resticPathParent := filepath.Dir(mc.ResticPath)
		if _, err := os.Stat(resticPathParent); err != nil {
			return nil, fmt.Errorf("родительский каталог для restic_path mailcow не найден: %s: %w", resticPathParent, err)
		}
	}

	if cfg.Email != nil {
		if cfg.Email.hasAnyField() && !cfg.Email.Configured() {
			return nil, fmt.Errorf("секция email указана не полностью: нужны from, to, smtp.host и smtp.port")
		}
		if cfg.Email.Configured() {
			if err := validate.Struct(cfg.Email); err != nil {
				return nil, fmt.Errorf("ошибка валидации email: %w", err)
			}
		}
	}

	parsed, err := parseTimeouts(cfg.Timeouts)
	if err != nil {
		return nil, err
	}
	cfg.Parsed = parsed

	return &cfg, nil
}
