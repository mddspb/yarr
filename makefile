# Название итогового бинарника
BINARY_NAME=yarr
VERSION?=0.0.0
DIST_DIR=dist

# Параметры сборки Go (отключаем отладку и оптимизируем размер -w -s)
LDFLAGS=-ldflags="-w -s"

.PHONY: all build package clean run help build-arm64 build-arm32

# Цель по умолчанию
all: build

## build: Сборка бинарника под текущую систему
build:
	@echo "==> Сборка под текущую архитектуру..."
	mkdir -p bin
	CGO_ENABLED=1 go build $(LDFLAGS) -o bin/$(BINARY_NAME) main.go
	@echo "==> Готово! Бинарник находится в bin/$(BINARY_NAME)"

## package: Сборка Debian-пакета для текущей архитектуры (VERSION=1.2.3)
package: build
	sh scripts/package-deb.sh bin/$(BINARY_NAME) $(VERSION) $$(dpkg --print-architecture) $(DIST_DIR)
	@echo "==> Debian-пакет находится в $(DIST_DIR)/"

## build-arm64: Кросс-компиляция для Raspberry Pi 4/5 / Orange Pi (64-bit OS)
build-arm64:
	@echo "==> Кросс-компиляция для ARM64 (Linux)..."
	@echo "Примечание: Требуется пакеты: gcc-aarch64-linux-gnu, librtlsdr-dev:arm64, libzmq3-dev:arm64"
	mkdir -p bin
	CGO_ENABLED=1 \
	CC=aarch64-linux-gnu-gcc \
	GOOS=linux \
	GOARCH=arm64 \
	CGO_CFLAGS="-I/usr/aarch64-linux-gnu/include" \
	CGO_LDFLAGS="-L/usr/lib/aarch64-linux-gnu -lrtlsdr -lzmq" \
	go build $(LDFLAGS) -o bin/$(BINARY_NAME)-arm64 main.go
	@echo "==> Готово! Бинарник находится в bin/$(BINARY_NAME)-arm64"

## build-arm32: Кросс-компиляция для 32-битных ARM платформ (Raspberry Pi 2/3, 32-bit OS)
build-arm32:
	@echo "==> Кросс-компиляция для ARM32 (Linux armv7hf)..."
	@echo "Примечание: Требуется пакеты: gcc-arm-linux-gnueabihf, librtlsdr-dev:armhf, libzmq3-dev:armhf"
	mkdir -p bin
	CGO_ENABLED=1 \
	CC=arm-linux-gnueabihf-gcc \
	GOOS=linux \
	GOARCH=arm \
	GOARM=7 \
	CGO_CFLAGS="-I/usr/arm-linux-gnueabihf/include" \
	CGO_LDFLAGS="-L/usr/lib/arm-linux-gnueabihf -lrtlsdr -lzmq" \
	go build $(LDFLAGS) -o bin/$(BINARY_NAME)-arm32 main.go
	@echo "==> Готово! Бинарник находится в bin/$(BINARY_NAME)-arm32"

## run: Запуск приложения из исходников
run:
	CGO_ENABLED=1 go run main.go

## clean: Очистка скомпилированных файлов
clean:
	@echo "==> Очистка папки bin/..."
	rm -rf bin/
	go clean

## help: Вывод списка доступных команд
help:
	@echo "Доступные команды:"
	@sed -n 's/^##//p' $(MAKEFILE_LIST) | column -t -s ':' |  sed -e 's/^/ /'
