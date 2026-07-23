🇷🇺 Русский | [🇬🇧 English](README.en.md)

# tergum

Программа резервирования данных с использованием restic.

## Возможности

- Резервирование нескольких директорий с использованием restic
- Резервирование баз данных (PostgreSQL, MySQL) через создание дампов
- Резервирование mailcow через официальный скрипт backup_and_restore.sh с загрузкой в restic
- Настройка директорий, баз данных и mailcow через конфигурационный файл (название, тег)
- Автоматическое выполнение команд forget и prune для каждой директории/базы данных/mailcow
- Проверка целостности репозитория (restic check)
- Получение списка снимков для отчёта
- Ведение журнала работы резервирования
- Автоматическое формирование отчёта о резервировании
- Отправка отчёта по email (HTML и текстовый формат)
- Ротация логов с использованием lumberjack

## Установка

### Из бинарных пакетов

Готовые пакеты `.deb` и `.rpm` публикуются на странице
[GitHub Releases](https://github.com/datakatru/tergum/releases).

Доступны сборки для следующих ОС и архитектур:

| ОС | Архитектура | Пакет |
|----|-------------|-------|
| Debian, Ubuntu и производные | amd64 / arm64 | `tergum_<версия>_<arch>.deb` |
| RHEL, Rocky Linux, AlmaLinux, CentOS | amd64 / arm64 | `tergum-<версия>-1.<arch_rpm>.rpm` |

Скачайте нужный файл со страницы релиза (замените `<версия>` и `<arch>` на актуальные):

#### Debian / Ubuntu

```bash
curl -LO https://github.com/datakatru/tergum/releases/download/v<версия>/tergum_<версия>_amd64.deb
sudo apt install ./tergum_<версия>_amd64.deb
```

#### RHEL / Rocky Linux / AlmaLinux

```bash
curl -LO https://github.com/datakatru/tergum/releases/download/v<версия>/tergum-<версия>-1.x86_64.rpm
sudo dnf install ./tergum-<версия>-1.x86_64.rpm
```

После установки в системе появятся:

| Путь | Назначение |
|------|------------|
| `/usr/bin/tergum` | Основная программа |
| `/usr/lib/tergum/restic` | Встроенная утилита restic |
| `/etc/tergum/config.toml` | Конфигурация (создаётся при первой установке) |
| `/etc/cron.daily/tergum` | Ежедневный запуск резервирования |
| `/var/log/tergum/` | Каталог для логов |

Настройте конфигурацию и проверьте запуск вручную:

```bash
sudo nano /etc/tergum/config.toml
sudo tergum -config /etc/tergum/config.toml
```

Резервирование по расписанию выполняется автоматически через `cron.daily` (обычно ночью). Расписание зависит от настроек cron в системе.

### Из исходников

```bash
go build -o tergum ./cmd/tergum
```

## Конфигурация

Основной файл конфигурации: `/etc/tergum/config.toml` (при установке из пакета) или `config.toml` рядом с исполняемым файлом.

Полный пример — в файле `config.example.toml` в репозитории.

### restic

```toml
[restic]
path = "/usr/lib/tergum/restic"   # при установке из пакета
repository = "/backup/restic-repo" # локальный репозиторий
# repository = "sftp:user@host:/path/to/repo"  # SFTP-репозиторий
password = "пароль-репозитория"
auto_init = true                   # создать репозиторий, если его нет
```

Для SFTP-репозитория настройте SSH:

```toml
[restic.ssh]
key_file = "/root/.ssh/id_rsa"
port = 22
# password = "пароль-от-ключа"  # требует установленного sshpass; лучше использовать ключ без пароля
# command = "ssh -i /path/to/key -p 2222"  # полностью заменяет key_file и port
```

Если ключ защищён паролем (`restic.ssh.password`), для его неинтерактивной подстановки требуется
утилита `sshpass` (устанавливается автоматически из пакета `.deb`/`.rpm` как рекомендуемая
зависимость; при сборке из исходников — `apt install sshpass` / `dnf install sshpass`).
Без неё программа откажется стартовать с понятной ошибкой. Безопаснее использовать ключ без
пароля или ssh-agent.

Дополнительные переменные окружения (S3, Azure и т.д.):

```toml
[restic.env]
AWS_ACCESS_KEY_ID = "ключ"
AWS_SECRET_ACCESS_KEY = "секрет"
```

### Таймауты

```toml
[timeouts]
repository_check = "5m"      # проверка репозитория
restic_backup = "off"        # резервирование (off = без лимита)
restic_maintenance = "30m"   # init, forget, prune, check
database_list = "5m"         # получение списка БД
database_dump = "2h"         # дамп одной БД
email = "5m"                 # отправка отчёта
```

### Резервирование директорий

```toml
[[backup.directories]]
name = "Документы"
path = "/home/user/documents"
tag = "documents"
forget = { enabled = true, keep_last = 10, keep_daily = 7, keep_weekly = 4, keep_monthly = 12, keep_yearly = 2 }
prune = { enabled = true }

[[backup.directories]]
name = "Конфигурация"
path = "/etc/nginx"
tag = "nginx-config"
forget = { enabled = true, keep_last = 5 }
prune = { enabled = false }
```

- **tag** — метка снимка в restic; по ней удобно фильтровать при просмотре и восстановлении.
- **forget** — политика хранения снимков (`keep_last`, `keep_daily`, `keep_weekly`, `keep_monthly`, `keep_yearly`, `keep_within`).
- **prune** — очистка неиспользуемых данных репозитория после forget.

### Резервирование баз данных

```toml
[[backup.databases]]
name = "PostgreSQL Production"
type = "postgresql"
database = "mydb"
username = "backup_user"
password = "backup_password"
host = "localhost"
port = 5432
tag = "postgresql-prod"
forget = { enabled = true, keep_last = 30, keep_daily = 14 }
prune = { enabled = true }

[[backup.databases]]
name = "MySQL все БД"
type = "mysql"
all_databases = true   # резервировать каждую БД отдельно
username = "backup_user"
password = "backup_password"
host = "localhost"
tag = "mysql-all"
forget = { enabled = true, keep_last = 10 }
prune = { enabled = true }
```

Дампы БД сохраняются в restic как файлы `<тег>.sql` (например, `postgresql-prod.sql`).

### Резервирование mailcow

```toml
[[backup.mailcow]]
name = "Mailcow"
script_dir = "/opt/mailcow-dockerized/helper-scripts"
backup_dir = "/backup"
restic_path = "/backup/mailcow"
items = "all"
tag = "mailcow"
forget = { enabled = true, keep_last = 7, keep_daily = 7, keep_weekly = 4, keep_monthly = 3 }
prune = { enabled = true }
```

Для каждой записи выполняется следующая последовательность:

1. Запускается официальный скрипт mailcow `helper-scripts/backup_and_restore.sh backup <items>` с переменной окружения `MAILCOW_BACKUP_LOCATION=backup_dir` (аналогично `MAILCOW_BACKUP_LOCATION=/backup ./helper-scripts/backup_and_restore.sh backup all`). Mailcow создаёт внутри `backup_dir` ещё одну поддиректорию с самим бэкапом (её имя каждый раз новое).
2. Программа определяет путь к этой вновь созданной поддиректории (сравнивая содержимое `backup_dir` до и после запуска) и перемещает её (`rename`) на постоянный путь `restic_path`, заменяя то, что там было. Так restic каждый раз получает на вход один и тот же путь, несмотря на то что реальное имя, которое даёт поддиректории mailcow, каждый раз новое — это позволяет restic находить родительский снимок и не пересканировать неизменившиеся файлы заново.
3. Содержимое `restic_path` загружается в restic как обычная директория. После успешной загрузки оно удаляется с диска, чтобы не копить полные дампы mailcow между запусками. Если загрузка в restic завершилась ошибкой, локальная копия остаётся на диске для ручной проверки.
4. Выполняются `forget`/`prune`, если они включены.

- **script_dir** — каталог `helper-scripts` внутри `mailcow-dockerized`, где лежит `backup_and_restore.sh`.
- **backup_dir** — локальный каталог (`MAILCOW_BACKUP_LOCATION`), в котором скрипт создаёт поддиректорию с бэкапом; должен существовать.
- **restic_path** — постоянный локальный путь, на который перемещается бэкап перед загрузкой в restic, например `/backup/mailcow`; должен быть на одной файловой системе с `backup_dir`.
- **items** — что резервировать (аргумент скрипта после `backup`); по умолчанию `"all"`.

### Email-отчёты

Секция `[email]` опциональна. Без неё отчёт выводится только в консоль.

```toml
[email]
from = "backup@example.com"
to = ["admin@example.com"]

[email.smtp]
host = "smtp.example.com"
port = 587
username = "backup@example.com"
password = "smtp-password"
tls = true
```

### Логирование

```toml
[log]
level = "info"
file = "/var/log/tergum/tergum.log"
max_size = 100      # МБ
max_backups = 5
max_age = 30        # дней
compress = true
```

## Использование

Запуск с конфигурацией по умолчанию (при установке из пакета cron использует `/etc/tergum/config.toml`):

```bash
tergum -config /etc/tergum/config.toml
```

Без флага `-config` программа ищет `config.toml` в каталоге исполняемого файла.

## Просмотр снимков restic

Для ручных операций с репозиторием используйте встроенный restic. Параметры репозитория и пароль должны совпадать с `/etc/tergum/config.toml`.

Удобно задать переменные один раз:

```bash
RESTIC=/usr/lib/tergum/restic
export RESTIC_PASSWORD='пароль-репозитория'
REPO='/backup/restic-repo'
```

Для SFTP-репозитория:

```bash
RESTIC=/usr/lib/tergum/restic
export RESTIC_PASSWORD='пароль-репозитория'
REPO='sftp:backup@backup-server.example.com:/backup/repo'
export RESTIC_SSH_COMMAND='ssh -i /root/.ssh/id_rsa'
```

### Список всех снимков

```bash
$RESTIC -r "$REPO" snapshots

# только снимки с тегом documents
$RESTIC -r "$REPO" snapshots --tag documents

# последние 5 снимков
$RESTIC -r "$REPO" snapshots --latest 5

# вывод в JSON
$RESTIC -r "$REPO" snapshots --json
```

Пример вывода:

```
ID        Time                 Host             Tags        Paths
------------------------------------------------------------------------
a1b2c3d4  2026-06-03 02:15:01  backup-server    documents   /home/user/documents
e5f6g7h8  2026-06-03 02:18:44  backup-server    postgresql-prod  /postgresql-prod.sql
```

### Содержимое снимка

```bash
# файлы в последнем снимке
$RESTIC -r "$REPO" ls latest

# файлы в конкретном снимке
$RESTIC -r "$REPO" ls a1b2c3d4

# содержимое конкретного пути
$RESTIC -r "$REPO" ls a1b2c3d4 /home/user/documents

# найти файл по шаблону
$RESTIC -r "$REPO" find "report.pdf"
$RESTIC -r "$REPO" find --tag documents "*.pdf"
```

### Просмотр дампа базы данных в снимке

```bash
# дамп хранится как файл с именем тега
$RESTIC -r "$REPO" ls latest | grep postgresql-prod
$RESTIC -r "$REPO" cat e5f6g7h8 /postgresql-prod.sql | head -50
```

## Восстановление файлов

### Восстановить весь снимок

```bash
# последний снимок с тегом documents
$RESTIC -r "$REPO" restore latest --tag documents --target /tmp/restore

# конкретный снимок по ID
$RESTIC -r "$REPO" restore a1b2c3d4 --target /tmp/restore
```

Файлы появятся в `/tmp/restore` с сохранением исходной структуры каталогов.

### Восстановить отдельный файл или каталог

```bash
# один файл
$RESTIC -r "$REPO" restore latest \
  --tag documents \
  --include /home/user/documents/report.pdf \
  --target /tmp/restore

# целый каталог
$RESTIC -r "$REPO" restore latest \
  --tag documents \
  --include /home/user/documents/2026 \
  --target /tmp/restore
```

### Восстановить дамп базы данных

```bash
# извлечь SQL-дамп из снимка
$RESTIC -r "$REPO" restore latest \
  --tag postgresql-prod \
  --include /postgresql-prod.sql \
  --target /tmp/db-restore

# восстановить в PostgreSQL
psql -h localhost -U postgres -d mydb < /tmp/db-restore/postgresql-prod.sql
```

Для MySQL:

```bash
$RESTIC -r "$REPO" restore latest \
  --tag mysql-dev \
  --include /mysql-dev.sql \
  --target /tmp/db-restore

mysql -h localhost -u root -p devdb < /tmp/db-restore/mysql-dev.sql
```

### Просмотр без восстановления (FUSE)

Если в системе установлен FUSE, можно смонтировать репозиторий и просматривать файлы напрямую:

```bash
sudo mkdir -p /mnt/restic
$RESTIC -r "$REPO" mount /mnt/restic

# просмотр снимков как каталогов
ls /mnt/restic/snapshots/
ls /mnt/restic/snapshots/latest/home/user/documents/

# размонтирование
$RESTIC -r "$REPO" umount /mnt/restic
```

## Отчёт

После завершения резервирования формируется отчёт, содержащий:

- Статистику резервирования (всего, успешно, ошибок)
- Детальную информацию по каждой директории и базе данных (статус, ошибки, длительность)
- Результаты проверки целостности репозитория
- Список снимков в репозитории
- Журнал работы

Отчёт отправляется на указанные email-адреса (если настроен `[email]`) и выводится в консоль в текстовом формате.

## Структура проекта

```
tergum/
├── cmd/tergum/          # Точка входа приложения
├── internal/
│   ├── backup/          # Модуль резервирования с restic
│   ├── config/          # Загрузка и валидация конфигурации
│   ├── database/        # Модуль создания дампов баз данных
│   ├── email/           # Отправка email отчётов
│   ├── logger/          # Настройка логирования
│   ├── mailcow/         # Запуск скрипта резервного копирования mailcow
│   ├── orchestrator/    # Оркестрация полного цикла резервирования
│   └── report/          # Формирование отчётов
├── config.example.toml  # Пример конфигурации
├── nfpm.yaml            # Сборка .deb / .rpm
├── tergum.cron          # Скрипт для cron.daily
└── README.md
```

## Сборка пакетов

Для сборки пакетов из исходников (Linux/WSL):

```bash
make install-nfpm
VERSION=1.0.1 make packages
```

Подробнее — в `Makefile` (`make help`).
