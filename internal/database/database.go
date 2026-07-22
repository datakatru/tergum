package database

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"tergum/internal/config"
)

// DumpCommand представляет команду для создания дампа базы данных.
type DumpCommand struct {
	DatabaseName  string
	Type          string
	Tag           string
	Command       *exec.Cmd
	StdinFilename string
	Env           []string
}

// Dumper создаёт дампы баз данных.
type Dumper struct{}

// NewDumper создаёт новый экземпляр Dumper.
func NewDumper() *Dumper {
	return &Dumper{}
}

// CreateDumpCommand создаёт команду для создания дампа базы данных, которая выводит данные в stdout.
func (d *Dumper) CreateDumpCommand(ctx context.Context, db config.DatabaseConfig) (*DumpCommand, error) {
	var cmd *exec.Cmd
	var stdinFilename string

	// Формируем имя файла для restic --stdin-filename (только тег)
	switch db.Type {
	case "postgresql":
		stdinFilename = fmt.Sprintf("%s.sql", db.Tag)
		cmd = exec.CommandContext(ctx, "pg_dump",
			"-h", db.Host,
			"-p", fmt.Sprintf("%d", db.Port),
			"-U", db.Username,
			"-d", db.Database,
		)
	case "mysql":
		stdinFilename = fmt.Sprintf("%s.sql", db.Tag)
		args := []string{
			"-h", db.Host,
			"-P", fmt.Sprintf("%d", db.Port),
			"-u", db.Username,
			db.Database,
		}
		cmd = exec.CommandContext(ctx, "mysqldump", args...)
	default:
		return nil, fmt.Errorf("неподдерживаемый тип базы данных: %s", db.Type)
	}

	env := buildDumpEnv(db.Type, db.Password)

	cmd.Env = env

	return &DumpCommand{
		DatabaseName:  db.Name,
		Type:          db.Type,
		Tag:           db.Tag,
		Command:       cmd,
		StdinFilename: stdinFilename,
		Env:           env,
	}, nil
}

// ListDatabases получает список баз данных для указанного подключения.
func (d *Dumper) ListDatabases(ctx context.Context, db config.DatabaseConfig) ([]string, error) {
	var cmd *exec.Cmd

	switch db.Type {
	case "postgresql":
		// Исключаем шаблонные и служебные базы.
		query := "SELECT datname FROM pg_database WHERE datistemplate = false AND datallowconn = true ORDER BY datname;"
		cmd = exec.CommandContext(ctx, "psql",
			"-h", db.Host,
			"-p", fmt.Sprintf("%d", db.Port),
			"-U", db.Username,
			"-d", "postgres",
			"-t",
			"-A",
			"-c", query,
		)
	case "mysql":
		// Исключаем системные схемы.
		query := "SELECT schema_name FROM information_schema.schemata WHERE schema_name NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys') ORDER BY schema_name;"
		args := []string{
			"-h", db.Host,
			"-P", fmt.Sprintf("%d", db.Port),
			"-u", db.Username,
			"-N", "-e", query,
		}
		cmd = exec.CommandContext(ctx, "mysql", args...)
	default:
		return nil, fmt.Errorf("неподдерживаемый тип базы данных: %s", db.Type)
	}

	cmd.Env = buildDumpEnv(db.Type, db.Password)
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ошибка получения списка баз данных: %w", err)
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	databases := make([]string, 0, len(lines))

	for _, line := range lines {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		databases = append(databases, name)
	}

	if len(databases) == 0 {
		return nil, fmt.Errorf("список баз данных пуст")
	}

	return databases, nil
}

// buildDumpEnv возвращает окружение процесса дампа/списка баз данных.
// Пароль передаётся только через переменные окружения (PGPASSWORD/MYSQL_PWD),
// а не через аргументы командной строки, чтобы не светить его в выводе ps/procfs.
func buildDumpEnv(dbType, password string) []string {
	env := os.Environ()
	if password == "" {
		return env
	}
	switch dbType {
	case "postgresql":
		env = append(env, fmt.Sprintf("PGPASSWORD=%s", password))
	case "mysql":
		env = append(env, fmt.Sprintf("MYSQL_PWD=%s", password))
	}
	return env
}

var tagSanitizer = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// BuildPerDatabaseConfig создаёт конфигурацию для конкретной базы с уникальным именем и тегом.
func (d *Dumper) BuildPerDatabaseConfig(base config.DatabaseConfig, databaseName string) config.DatabaseConfig {
	cfg := base
	cfg.Database = databaseName
	cfg.Name = fmt.Sprintf("%s / %s", base.Name, databaseName)
	cfg.Tag = fmt.Sprintf("%s-%s", base.Tag, sanitizeTagSuffix(databaseName))
	cfg.AllDatabases = false
	return cfg
}

func sanitizeTagSuffix(value string) string {
	clean := strings.TrimSpace(value)
	if clean == "" {
		return "db"
	}
	clean = strings.ToLower(clean)
	clean = tagSanitizer.ReplaceAllString(clean, "-")
	clean = strings.Trim(clean, "-")
	if clean == "" {
		return "db"
	}
	return clean
}
