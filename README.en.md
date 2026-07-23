[🇷🇺 Русский](README.md) | 🇬🇧 English

# tergum

A data backup program built on top of restic.

## Features

- Backup of multiple directories using restic
- Backup of databases (PostgreSQL, MySQL) via dumps
- Backup of mailcow via the official backup_and_restore.sh script, uploaded to restic
- Directory, database and mailcow configuration via a config file (name, tag)
- Automatic `forget` and `prune` for each directory/database/mailcow entry
- Repository integrity check (`restic check`)
- Snapshot listing for the report
- Backup run logging
- Automatic backup report generation
- Email report delivery (HTML and plain text)
- Log rotation via lumberjack

## Installation

### From binary packages

Ready-to-use `.deb` and `.rpm` packages are published on the
[GitHub Releases](https://github.com/datakatru/tergum/releases) page.

Builds are available for the following OSes and architectures:

| OS | Architecture | Package |
|----|--------------|---------|
| Debian, Ubuntu and derivatives | amd64 / arm64 | `tergum_<version>_<arch>.deb` |
| RHEL, Rocky Linux, AlmaLinux, CentOS | amd64 / arm64 | `tergum-<version>-1.<arch_rpm>.rpm` |

Download the file matching your setup from the release page (replace `<version>` and `<arch>` accordingly):

#### Debian / Ubuntu

```bash
curl -LO https://github.com/datakatru/tergum/releases/download/v<version>/tergum_<version>_amd64.deb
sudo apt install ./tergum_<version>_amd64.deb
```

#### RHEL / Rocky Linux / AlmaLinux

```bash
curl -LO https://github.com/datakatru/tergum/releases/download/v<version>/tergum-<version>-1.x86_64.rpm
sudo dnf install ./tergum-<version>-1.x86_64.rpm
```

After installation the following files are created:

| Path | Purpose |
|------|---------|
| `/usr/bin/tergum` | Main program |
| `/usr/lib/tergum/restic` | Bundled restic utility |
| `/etc/tergum/config.toml` | Configuration (created on first install) |
| `/etc/cron.daily/tergum` | Daily backup run |
| `/var/log/tergum/` | Log directory |

Configure it and do a manual test run:

```bash
sudo nano /etc/tergum/config.toml
sudo tergum -config /etc/tergum/config.toml
```

Scheduled backups run automatically via `cron.daily` (typically overnight). The exact schedule depends on your system's cron settings.

### From source

```bash
go build -o tergum ./cmd/tergum
```

## Configuration

Main configuration file: `/etc/tergum/config.toml` (when installed from a package) or `config.toml` next to the executable.

See `config.example.toml` in the repository for a full example.

### restic

```toml
[restic]
path = "/usr/lib/tergum/restic"   # when installed from a package
repository = "/backup/restic-repo" # local repository
# repository = "sftp:user@host:/path/to/repo"  # SFTP repository
password = "repository-password"
auto_init = true                   # create the repository if it doesn't exist
```

For an SFTP repository, configure SSH:

```toml
[restic.ssh]
key_file = "/root/.ssh/id_rsa"
port = 22
# password = "key-passphrase"  # requires sshpass to be installed; prefer a passphrase-less key instead
# command = "ssh -i /path/to/key -p 2222"  # fully replaces key_file and port
```

If the key is passphrase-protected (`restic.ssh.password`), non-interactive passphrase entry requires
the `sshpass` utility (installed automatically as a recommended dependency of the `.deb`/`.rpm` package;
when building from source, install it via `apt install sshpass` / `dnf install sshpass`).
Without it the program will refuse to start and report a clear error. Using a passphrase-less key or
ssh-agent is more secure.

Additional environment variables (S3, Azure, etc.):

```toml
[restic.env]
AWS_ACCESS_KEY_ID = "key"
AWS_SECRET_ACCESS_KEY = "secret"
```

### Timeouts

```toml
[timeouts]
repository_check = "5m"      # repository check
restic_backup = "off"        # backup (off = no limit)
restic_maintenance = "30m"   # init, forget, prune, check
database_list = "5m"         # fetching the database list
database_dump = "2h"         # dumping a single database
email = "5m"                 # sending the report
```

### Directory backups

```toml
[[backup.directories]]
name = "Documents"
path = "/home/user/documents"
tag = "documents"
forget = { enabled = true, keep_last = 10, keep_daily = 7, keep_weekly = 4, keep_monthly = 12, keep_yearly = 2 }
prune = { enabled = true }

[[backup.directories]]
name = "Configuration"
path = "/etc/nginx"
tag = "nginx-config"
forget = { enabled = true, keep_last = 5 }
prune = { enabled = false }
```

- **tag** — the restic snapshot label; convenient for filtering when browsing and restoring.
- **forget** — snapshot retention policy (`keep_last`, `keep_daily`, `keep_weekly`, `keep_monthly`, `keep_yearly`, `keep_within`).
- **prune** — cleans up unused repository data after `forget`.

### Database backups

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
name = "MySQL all databases"
type = "mysql"
all_databases = true   # back up every database separately
username = "backup_user"
password = "backup_password"
host = "localhost"
tag = "mysql-all"
forget = { enabled = true, keep_last = 10 }
prune = { enabled = true }
```

Database dumps are stored in restic as `<tag>.sql` files (e.g. `postgresql-prod.sql`).

### Mailcow backups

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

For each entry the following sequence runs:

1. The official mailcow script `helper-scripts/backup_and_restore.sh backup <items>` runs with the environment variable `MAILCOW_BACKUP_LOCATION=backup_dir` (equivalent to `MAILCOW_BACKUP_LOCATION=/backup ./helper-scripts/backup_and_restore.sh backup all`). Mailcow creates another subdirectory holding the actual backup inside `backup_dir` (its name is different on every run).
2. The program locates that freshly created subdirectory (by diffing `backup_dir`'s contents before and after the run) and moves (renames) it onto the permanent path `restic_path`, replacing whatever was there before. This way restic always gets the same input path on every run, even though the name mailcow gives the subdirectory changes each time — letting restic find the parent snapshot and skip rescanning unchanged files.
3. The contents of `restic_path` are uploaded to restic like a regular directory. After a successful upload, they are deleted so full mailcow dumps don't pile up on disk between runs. If the upload to restic fails, the local copy is kept for manual inspection.
4. `forget`/`prune` run afterward if enabled.

- **script_dir** — the `helper-scripts` directory inside `mailcow-dockerized` that contains `backup_and_restore.sh`.
- **backup_dir** — the local directory (`MAILCOW_BACKUP_LOCATION`) where the script creates the backup subdirectory; it must already exist.
- **restic_path** — the permanent local path the backup is moved to before being uploaded to restic, e.g. `/backup/mailcow`; must be on the same filesystem as `backup_dir`.
- **items** — what to back up (the script argument after `backup`); defaults to `"all"`.

### Email reports

The `[email]` section is optional. Without it, the report is only printed to the console.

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

### Logging

```toml
[log]
level = "info"
file = "/var/log/tergum/tergum.log"
max_size = 100      # MB
max_backups = 5
max_age = 30        # days
compress = true
```

## Usage

Run with the default configuration (a package install's cron job uses `/etc/tergum/config.toml`):

```bash
tergum -config /etc/tergum/config.toml
```

Without the `-config` flag, the program looks for `config.toml` next to the executable.

## Browsing restic snapshots

For manual repository operations, use the bundled restic. The repository settings and password must match `/etc/tergum/config.toml`.

It's convenient to set the variables once:

```bash
RESTIC=/usr/lib/tergum/restic
export RESTIC_PASSWORD='repository-password'
REPO='/backup/restic-repo'
```

For an SFTP repository:

```bash
RESTIC=/usr/lib/tergum/restic
export RESTIC_PASSWORD='repository-password'
REPO='sftp:backup@backup-server.example.com:/backup/repo'
export RESTIC_SSH_COMMAND='ssh -i /root/.ssh/id_rsa'
```

### Listing all snapshots

```bash
$RESTIC -r "$REPO" snapshots

# only snapshots tagged "documents"
$RESTIC -r "$REPO" snapshots --tag documents

# the latest 5 snapshots
$RESTIC -r "$REPO" snapshots --latest 5

# JSON output
$RESTIC -r "$REPO" snapshots --json
```

Example output:

```
ID        Time                 Host             Tags        Paths
------------------------------------------------------------------------
a1b2c3d4  2026-06-03 02:15:01  backup-server    documents   /home/user/documents
e5f6g7h8  2026-06-03 02:18:44  backup-server    postgresql-prod  /postgresql-prod.sql
```

### Snapshot contents

```bash
# files in the latest snapshot
$RESTIC -r "$REPO" ls latest

# files in a specific snapshot
$RESTIC -r "$REPO" ls a1b2c3d4

# contents of a specific path
$RESTIC -r "$REPO" ls a1b2c3d4 /home/user/documents

# find a file by pattern
$RESTIC -r "$REPO" find "report.pdf"
$RESTIC -r "$REPO" find --tag documents "*.pdf"
```

### Viewing a database dump inside a snapshot

```bash
# the dump is stored as a file named after the tag
$RESTIC -r "$REPO" ls latest | grep postgresql-prod
$RESTIC -r "$REPO" cat e5f6g7h8 /postgresql-prod.sql | head -50
```

## Restoring files

### Restore an entire snapshot

```bash
# the latest snapshot tagged "documents"
$RESTIC -r "$REPO" restore latest --tag documents --target /tmp/restore

# a specific snapshot by ID
$RESTIC -r "$REPO" restore a1b2c3d4 --target /tmp/restore
```

Files will appear in `/tmp/restore`, preserving the original directory structure.

### Restore a single file or directory

```bash
# a single file
$RESTIC -r "$REPO" restore latest \
  --tag documents \
  --include /home/user/documents/report.pdf \
  --target /tmp/restore

# an entire directory
$RESTIC -r "$REPO" restore latest \
  --tag documents \
  --include /home/user/documents/2026 \
  --target /tmp/restore
```

### Restore a database dump

```bash
# extract the SQL dump from the snapshot
$RESTIC -r "$REPO" restore latest \
  --tag postgresql-prod \
  --include /postgresql-prod.sql \
  --target /tmp/db-restore

# restore it into PostgreSQL
psql -h localhost -U postgres -d mydb < /tmp/db-restore/postgresql-prod.sql
```

For MySQL:

```bash
$RESTIC -r "$REPO" restore latest \
  --tag mysql-dev \
  --include /mysql-dev.sql \
  --target /tmp/db-restore

mysql -h localhost -u root -p devdb < /tmp/db-restore/mysql-dev.sql
```

### Browsing without restoring (FUSE)

If FUSE is available on the system, you can mount the repository and browse files directly:

```bash
sudo mkdir -p /mnt/restic
$RESTIC -r "$REPO" mount /mnt/restic

# browse snapshots as directories
ls /mnt/restic/snapshots/
ls /mnt/restic/snapshots/latest/home/user/documents/

# unmount
$RESTIC -r "$REPO" umount /mnt/restic
```

## Report

Once a backup run finishes, a report is generated containing:

- Backup statistics (total, successful, failed)
- Detailed information for each directory and database (status, errors, duration)
- Repository integrity check results
- The list of snapshots in the repository
- A run log

The report is sent to the configured email addresses (if `[email]` is set) and printed to the console as plain text.

## Project structure

```
tergum/
├── cmd/tergum/          # Application entry point
├── internal/
│   ├── backup/          # restic backup module
│   ├── config/          # Configuration loading and validation
│   ├── database/        # Database dump module
│   ├── email/           # Email report delivery
│   ├── logger/          # Logging setup
│   ├── mailcow/         # Mailcow backup script runner
│   ├── orchestrator/    # Orchestrates the full backup run
│   └── report/          # Report generation
├── config.example.toml  # Example configuration
├── nfpm.yaml            # .deb / .rpm build config
├── tergum.cron          # cron.daily script
└── README.md
```

## Building packages

To build packages from source (Linux/WSL):

```bash
make install-nfpm
VERSION=1.0.1 make packages
```

See the `Makefile` for details (`make help`).
