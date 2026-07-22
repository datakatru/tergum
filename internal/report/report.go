package report

import (
	"fmt"
	"html"
	"strings"
	"time"

	"tergum/internal/backup"
)

// Report представляет отчёт о резервировании.
type Report struct {
	StartedAt   time.Time
	FinishedAt  time.Time
	Duration    time.Duration
	Total       int
	Successful  int
	Failed      int
	Results     []*backup.Result
	CheckResult *backup.CommandResult
	Snapshots   string
	LogMessages []string
}

// NewReport создаёт новый отчёт.
func NewReport() *Report {
	return &Report{
		StartedAt:   time.Now(),
		Results:     make([]*backup.Result, 0),
		LogMessages: make([]string, 0),
	}
}

// AddResult добавляет результат резервирования в отчёт.
func (r *Report) AddResult(result *backup.Result) {
	r.Results = append(r.Results, result)
	r.Total++
	if result.Success {
		r.Successful++
	} else {
		r.Failed++
	}
}

// AddLogMessage добавляет сообщение в журнал отчёта.
func (r *Report) AddLogMessage(message string) {
	r.LogMessages = append(r.LogMessages, message)
}

// Finalize завершает формирование отчёта.
func (r *Report) Finalize() {
	r.FinishedAt = time.Now()
	r.Duration = r.FinishedAt.Sub(r.StartedAt)
}

// ToText преобразует отчёт в текстовый формат.
func (r *Report) ToText() string {
	var sb strings.Builder

	sb.WriteString("=" + strings.Repeat("=", 79) + "\n")
	sb.WriteString("ОТЧЁТ О РЕЗЕРВИРОВАНИИ ДАННЫХ\n")
	sb.WriteString("=" + strings.Repeat("=", 79) + "\n\n")

	sb.WriteString(fmt.Sprintf("Время начала: %s\n", r.StartedAt.Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("Время окончания: %s\n", r.FinishedAt.Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("Длительность: %s\n\n", r.Duration.Round(time.Second)))

	sb.WriteString("СТАТИСТИКА:\n")
	sb.WriteString("-" + strings.Repeat("-", 79) + "\n")
	sb.WriteString(fmt.Sprintf("Всего директорий: %d\n", r.Total))
	sb.WriteString(fmt.Sprintf("Успешно: %d\n", r.Successful))
	sb.WriteString(fmt.Sprintf("Ошибок: %d\n\n", r.Failed))

	if len(r.Results) > 0 {
		sb.WriteString("РЕЗУЛЬТАТЫ РЕЗЕРВИРОВАНИЯ:\n")
		sb.WriteString("-" + strings.Repeat("-", 79) + "\n")

		for i, result := range r.Results {
			sb.WriteString(fmt.Sprintf("\n%d. %s (тег: %s)\n", i+1, result.DirectoryName, result.Tag))
			sb.WriteString(fmt.Sprintf("   Путь: %s\n", result.Path))
			sb.WriteString(fmt.Sprintf("   Статус: "))

			if result.Success {
				sb.WriteString("УСПЕШНО ✓\n")
			} else {
				sb.WriteString("ОШИБКА ✗\n")
				if result.Error != nil {
					sb.WriteString(fmt.Sprintf("   Ошибка: %s\n", result.Error.Error()))
				}
			}

			sb.WriteString(fmt.Sprintf("   Длительность: %s\n", result.Duration.Round(time.Second)))

			if result.Output != "" {
				sb.WriteString("   Вывод:\n")
				lines := strings.Split(result.Output, "\n")
				for _, line := range lines {
					if strings.TrimSpace(line) != "" {
						sb.WriteString(fmt.Sprintf("     %s\n", line))
					}
				}
			}
		}
		sb.WriteString("\n")
	}

	if r.CheckResult != nil {
		sb.WriteString("ПРОВЕРКА ЦЕЛОСТНОСТИ РЕПОЗИТОРИЯ:\n")
		sb.WriteString("-" + strings.Repeat("-", 79) + "\n")
		if r.CheckResult.Success {
			sb.WriteString("Статус: УСПЕШНО ✓\n")
		} else {
			sb.WriteString("Статус: ОШИБКА ✗\n")
			if r.CheckResult.Error != nil {
				sb.WriteString(fmt.Sprintf("Ошибка: %s\n", r.CheckResult.Error.Error()))
			}
		}
		sb.WriteString(fmt.Sprintf("Длительность: %s\n", r.CheckResult.Duration.Round(time.Second)))
		if r.CheckResult.Output != "" {
			sb.WriteString("Вывод:\n")
			lines := strings.Split(r.CheckResult.Output, "\n")
			for _, line := range lines {
				if strings.TrimSpace(line) != "" {
					sb.WriteString(fmt.Sprintf("  %s\n", line))
				}
			}
		}
		sb.WriteString("\n")
	}

	if r.Snapshots != "" {
		sb.WriteString("СПИСОК СНИМКОВ:\n")
		sb.WriteString("-" + strings.Repeat("-", 79) + "\n")
		lines := strings.Split(r.Snapshots, "\n")
		for _, line := range lines {
			if strings.TrimSpace(line) != "" {
				sb.WriteString(fmt.Sprintf("%s\n", line))
			}
		}
		sb.WriteString("\n")
	}

	if len(r.LogMessages) > 0 {
		sb.WriteString("ЖУРНАЛ РАБОТЫ:\n")
		sb.WriteString("-" + strings.Repeat("-", 79) + "\n")
		for _, msg := range r.LogMessages {
			sb.WriteString(fmt.Sprintf("%s\n", msg))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("=" + strings.Repeat("=", 79) + "\n")

	return sb.String()
}

// htmlBR экранирует HTML-спецсимволы и заменяет переводы строк на <br>,
// чтобы данные из конфигурации и вывод внешних команд (restic, pg_dump, mysqldump)
// нельзя было использовать для внедрения разметки/скриптов в HTML-отчёт.
func htmlBR(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>")
}

// ToHTML преобразует отчёт в HTML формат.
func (r *Report) ToHTML() string {
	var sb strings.Builder

	sb.WriteString("<!DOCTYPE html>\n<html>\n<head>\n")
	sb.WriteString("<meta charset=\"UTF-8\">\n")
	sb.WriteString("<title>Отчёт о резервировании</title>\n")
	sb.WriteString("<style>\n")
	sb.WriteString("body { font-family: Arial, sans-serif; margin: 20px; }\n")
	sb.WriteString("h1 { color: #333; }\n")
	sb.WriteString("table { border-collapse: collapse; width: 100%; margin: 20px 0; }\n")
	sb.WriteString("th, td { border: 1px solid #ddd; padding: 8px; text-align: left; }\n")
	sb.WriteString("th { background-color: #f2f2f2; }\n")
	sb.WriteString(".success { color: green; font-weight: bold; }\n")
	sb.WriteString(".error { color: red; font-weight: bold; }\n")
	sb.WriteString(".log { background-color: #f9f9f9; padding: 10px; margin: 10px 0; font-family: monospace; }\n")
	sb.WriteString("</style>\n")
	sb.WriteString("</head>\n<body>\n")

	sb.WriteString("<h1>Отчёт о резервировании данных</h1>\n")

	sb.WriteString("<h2>Общая информация</h2>\n")
	sb.WriteString("<table>\n")
	sb.WriteString(fmt.Sprintf("<tr><th>Время начала</th><td>%s</td></tr>\n", r.StartedAt.Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("<tr><th>Время окончания</th><td>%s</td></tr>\n", r.FinishedAt.Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("<tr><th>Длительность</th><td>%s</td></tr>\n", r.Duration.Round(time.Second)))
	sb.WriteString(fmt.Sprintf("<tr><th>Всего директорий</th><td>%d</td></tr>\n", r.Total))
	sb.WriteString(fmt.Sprintf("<tr><th>Успешно</th><td class=\"success\">%d</td></tr>\n", r.Successful))
	sb.WriteString(fmt.Sprintf("<tr><th>Ошибок</th><td class=\"error\">%d</td></tr>\n", r.Failed))
	sb.WriteString("</table>\n")

	if len(r.Results) > 0 {
		sb.WriteString("<h2>Результаты резервирования</h2>\n")
		sb.WriteString("<table>\n")
		sb.WriteString("<tr><th>№</th><th>Название</th><th>Тег</th><th>Путь</th><th>Статус</th><th>Длительность</th></tr>\n")

		for i, result := range r.Results {
			status := "ОШИБКА"
			statusClass := "error"
			if result.Success {
				status = "УСПЕШНО"
				statusClass = "success"
			}

			sb.WriteString(fmt.Sprintf("<tr>\n"))
			sb.WriteString(fmt.Sprintf("<td>%d</td>\n", i+1))
			sb.WriteString(fmt.Sprintf("<td>%s</td>\n", html.EscapeString(result.DirectoryName)))
			sb.WriteString(fmt.Sprintf("<td>%s</td>\n", html.EscapeString(result.Tag)))
			sb.WriteString(fmt.Sprintf("<td>%s</td>\n", html.EscapeString(result.Path)))
			sb.WriteString(fmt.Sprintf("<td class=\"%s\">%s</td>\n", statusClass, status))
			sb.WriteString(fmt.Sprintf("<td>%s</td>\n", result.Duration.Round(time.Second)))
			sb.WriteString("</tr>\n")

			if !result.Success && result.Error != nil {
				sb.WriteString(fmt.Sprintf("<tr><td colspan=\"6\"><strong>Ошибка:</strong> %s</td></tr>\n", html.EscapeString(result.Error.Error())))
			}

			if result.Output != "" {
				sb.WriteString(fmt.Sprintf("<tr><td colspan=\"6\"><pre>%s</pre></td></tr>\n", htmlBR(result.Output)))
			}
		}
		sb.WriteString("</table>\n")
	}

	if r.CheckResult != nil {
		sb.WriteString("<h2>Проверка целостности репозитория</h2>\n")
		sb.WriteString("<table>\n")
		status := "ОШИБКА"
		statusClass := "error"
		if r.CheckResult.Success {
			status = "УСПЕШНО"
			statusClass = "success"
		}
		sb.WriteString(fmt.Sprintf("<tr><th>Статус</th><td class=\"%s\">%s</td></tr>\n", statusClass, status))
		sb.WriteString(fmt.Sprintf("<tr><th>Длительность</th><td>%s</td></tr>\n", r.CheckResult.Duration.Round(time.Second)))
		if !r.CheckResult.Success && r.CheckResult.Error != nil {
			sb.WriteString(fmt.Sprintf("<tr><th>Ошибка</th><td>%s</td></tr>\n", html.EscapeString(r.CheckResult.Error.Error())))
		}
		sb.WriteString("</table>\n")
		if r.CheckResult.Output != "" {
			sb.WriteString("<div class=\"log\"><pre>" + htmlBR(r.CheckResult.Output) + "</pre></div>\n")
		}
	}

	if r.Snapshots != "" {
		sb.WriteString("<h2>Список снимков</h2>\n")
		sb.WriteString("<div class=\"log\"><pre>" + htmlBR(r.Snapshots) + "</pre></div>\n")
	}

	if len(r.LogMessages) > 0 {
		sb.WriteString("<h2>Журнал работы</h2>\n")
		sb.WriteString("<div class=\"log\">\n")
		for _, msg := range r.LogMessages {
			sb.WriteString(fmt.Sprintf("%s<br>\n", htmlBR(msg)))
		}
		sb.WriteString("</div>\n")
	}

	sb.WriteString("</body>\n</html>\n")

	return sb.String()
}
