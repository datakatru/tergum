# Сборка и упаковка tergum

BINARY      := tergum
CMD         := ./cmd/tergum
DIST        := dist
NFPM_CONFIG := nfpm.yaml

GOPATH := $(shell go env GOPATH 2>/dev/null)
GOBIN  := $(shell go env GOBIN 2>/dev/null)
ifeq ($(GOBIN),)
GOBIN := $(GOPATH)/bin
endif
ifneq ($(wildcard $(GOBIN)/nfpm),)
NFPM := $(GOBIN)/nfpm
else
NFPM := nfpm
endif

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "0.1.0")

RESTIC_VERSION ?= 0.19.0

GOOS        ?= linux
GOARCH      ?= amd64
CGO_ENABLED ?= 0

# Соответствие GOARCH и суффикса в имени релиза restic
ifeq ($(GOARCH),amd64)
RESTIC_ARCH := amd64
else ifeq ($(GOARCH),arm64)
RESTIC_ARCH := arm64
else ifeq ($(GOARCH),386)
RESTIC_ARCH := 386
else
$(error неподдерживаемая GOARCH для restic: $(GOARCH). Поддерживаются: amd64, arm64, 386)
endif

RESTIC_URL := https://github.com/restic/restic/releases/download/v$(RESTIC_VERSION)/restic_$(RESTIC_VERSION)_linux_$(RESTIC_ARCH).bz2

LDFLAGS := -s -w

GO_BUILD := CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)"

.PHONY: all help build build-local clean test fmt vet lint \
        install-nfpm fetch-restic deb rpm packages \
        linux-amd64 linux-arm64

all: build

help: ## Показать справку
	@grep -E '^[a-zA-Z0-9_.-]+:.*##' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

build: ## Собрать бинарник в dist/ (GOOS/GOARCH, по умолчанию linux/amd64)
	@mkdir -p $(DIST)
	$(GO_BUILD) -o $(DIST)/$(BINARY) $(CMD)
	@echo "Собрано: $(DIST)/$(BINARY) ($(GOOS)/$(GOARCH))"

build-local: ## Собрать бинарник для текущей ОС
	@mkdir -p $(DIST)
	go build -buildvcs=false -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY) $(CMD)
	@echo "Собрано: $(DIST)/$(BINARY)"

linux-amd64: ## Кросс-сборка linux/amd64
	$(MAKE) build GOOS=linux GOARCH=amd64

linux-arm64: ## Кросс-сборка linux/arm64
	$(MAKE) build GOOS=linux GOARCH=arm64

clean: ## Удалить артефакты сборки
	rm -rf $(DIST)

test: ## Запустить тесты
	go test ./...

fmt: ## Форматировать код
	go fmt ./...

vet: ## Статический анализ
	go vet ./...

lint: fmt vet ## fmt + vet

install-nfpm: ## Установить nfpm (go install)
	go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest
	@echo "Установлено: $(GOBIN)/nfpm"
	@echo 'Добавьте в PATH при необходимости: export PATH="$(GOBIN):$$PATH"'

fetch-restic: ## Скачать restic в dist/ (RESTIC_VERSION, GOARCH)
	@mkdir -p $(DIST)
	@echo "Загрузка restic $(RESTIC_VERSION) (linux/$(RESTIC_ARCH))..."
	@curl -fsSL "$(RESTIC_URL)" -o "$(DIST)/restic.bz2"
	@bzip2 -dc "$(DIST)/restic.bz2" > "$(DIST)/restic"
	@chmod +x "$(DIST)/restic"
	@rm -f "$(DIST)/restic.bz2"
	@echo "Скачан: $(DIST)/restic"

deb: build fetch-restic ## Собрать .deb (требуется nfpm)
	@test -x "$(NFPM)" || { \
		echo "nfpm не найден: $(NFPM)"; \
		echo "Выполните: make install-nfpm"; \
		echo 'Или: export PATH="$(GOBIN):$$PATH"'; \
		exit 1; \
	}
	VERSION=$(VERSION) ARCH=$(GOARCH) RESTIC_VERSION=$(RESTIC_VERSION) "$(NFPM)" pkg --config $(NFPM_CONFIG) --packager deb --target $(DIST)/

rpm: build fetch-restic ## Собрать .rpm (требуется nfpm)
	@test -x "$(NFPM)" || { \
		echo "nfpm не найден: $(NFPM)"; \
		echo "Выполните: make install-nfpm"; \
		echo 'Или: export PATH="$(GOBIN):$$PATH"'; \
		exit 1; \
	}
	VERSION=$(VERSION) ARCH=$(GOARCH) RESTIC_VERSION=$(RESTIC_VERSION) "$(NFPM)" pkg --config $(NFPM_CONFIG) --packager rpm --target $(DIST)/

packages: deb rpm ## Собрать .deb и .rpm
