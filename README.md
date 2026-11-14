# YARR — Yet Another Radio Router

**YARR** — Yet Another Radio Router: высокопроизводительный роутер и стример
сырых IQ-данных с приёмника RTL-SDR в сокет ZeroMQ (PUB). Для безопасной
передачи из асинхронного callback используется пул заранее выделенных буферов:
данные копируются один раз из памяти `librtlsdr`, после чего нарезаются на
ZMQ-пакеты без промежуточного накопительного копирования.

Главная особенность **YARR** — стабильный транспортный контракт: каждое сообщение ZeroMQ PUB содержит ровно **10240 байт CU8** (5120 комплексных отсчетов, I/Q по одному байту на компоненту, без заголовка). Размер USB-чанка `librtlsdr` — внутренняя деталь и не влияет на границы сообщений. Это делает YARR удобным источником данных для **AIS-catcher**, анализаторов RFFP и **OpenWebRX+**.

## 🏴‍☠️ Архитектура и преимущества
* **Пул буферов:** Приёмник выделяет 15 буферов размером 256000 байт (25 пакетов по 10240 байт), округляя целевой размер 256 КиБ вниз до целого числа пакетов. Callback быстро копирует данные из повторно используемой памяти `librtlsdr` в свободный буфер; если свободных буферов нет, чанк отбрасывается и учитывается в статистике.
* **Жесткое квантование:** Внутренний воркер нарезает поток на пакеты строго по 10240 байт, что без остатка укладывается в геометрию видеокадров детекции VGA (полосы 640x8) и строки экстракции Трактов анализа.
* **Локальное управление на лету:** Параллельный контур управления (ZMQ REP) позволяет менять частоту, сэмплрейт и усиление без остановки асинхронного сбора данных USB.
* **Ограниченные аллокации:** Буферы чанков переиспользуются, поэтому на каждый чанк не создаётся новая Go-аллокация. При перегрузке возможны потери чанков; их счётчики выводятся при завершении.

---

## 🛠️ Требования к системе

Перед сборкой необходимо установить Си-библиотеки и заголовочные файлы:

### Для Ubuntu / Debian / Raspberry Pi OS:
```bash
sudo apt update
sudo apt install -y librtlsdr-dev libzmq3-dev build-essential gcc column
```

---

## 📦 Быстрый старт и сборка

1. Клонируйте репозиторий.
2. Перейдите в каталог проекта и скачайте зависимости Go:
   ```bash
   cd yarr
   go mod tidy
   ```
3. Скомпилируйте проект под текущую архитектуру с помощью `Makefile`:
   ```bash
   make build
   ```
   *Готовый оптимизированный бинарник появится в папке `bin/yarr`.*
4. Для сборки Debian-пакета установите `dpkg` (если он ещё не установлен) и выполните:
   ```bash
   make package VERSION=1.2.3
   ```
   *Пакет появится в `dist/` и будет содержать `/usr/bin/yarr`. Пакетный
   менеджер установит runtime-зависимости `librtlsdr0` и `libzmq5`.*
   Установка пакета:
   ```bash
   sudo apt install ./dist/yarr_1.2.3_amd64.deb
   ```

### Дополнительные команды `Makefile`:
* `make run` — запуск приложения напрямую из исходного кода.
* `make package VERSION=1.2.3` — сборка `.deb` для текущей архитектуры.
* `make clean` — очистка скомпилированных файлов.
* `make build-arm64` — кросс-компиляция для 64-битных платформ ARM (требуется пакет `gcc-aarch64-linux-gnu`).
* `make build-arm32` — кросс-компиляция для 32-битных ARM (требуется пакет `gcc-arm-linux-gnueabihf`).

При публикации тега `v*` release workflow дополнительно собирает `.deb` для
`amd64`, `arm64` и `armhf` и прикладывает их к GitHub Release вместе с
отдельными бинарными файлами.

---

## 🚀 Параметры запуска (CLI Флаги)

При запуске бинарника доступны следующие параметры:

```text
  -freq int
        Центральная частота приема в Гц (по умолчанию 162000000)
  -rate int
        Частота дискретизации (Sample Rate) в Гц (по умолчанию 1536000)
  -gain string
        Усиление тюнера в дБ * 10 (например, 400 для 40dB) или AUTO (по умолчанию "AUTO")
  -stream string
        ZMQ IPC/TCP адрес для публикации IQ потока (по умолчанию "ipc:///tmp/yarr_stream")
  -control string
        ZMQ IPC/TCP адрес для контура управления (по умолчанию "ipc:///tmp/yarr_control")
```

Пример кастомного запуска:
```bash
./bin/yarr -freq 161975000 -rate 2048000 -gain 400
```

---

## 📡 Передача данных и управление через ZeroMQ

Приёмник вещает чистый бинарный поток IQ-данных (без оверхеда и метаданных в кадре) в сокет `stream`. Подключиться и слушать его можно как встроенными средствами вашего софта, так и штатными утилитами вроде `zmcat`:

```bash
# Просмотр сырого потока
zmcat ipc:///tmp/yarr_stream
```

### Управление параметрами приёма на лету
Управлять железом можно, отправляя текстовые команды в конечную точку `ipc:///tmp/yarr_control`. Это можно делать напрямую из Bash:

```bash
# Установить частоту 161.975 МГц
echo -n "SET_FREQ:161975000" | zmcat ipc:///tmp/yarr_control

# Установить частоту дискретизации 2.048 Мвыб/с
echo -n "SET_RATE:2048000" | zmcat ipc:///tmp/yarr_control

# Установить ручное усиление 40.0 дБ
echo -n "SET_GAIN:400" | zmcat ipc:///tmp/yarr_control

# Вернуть автоматическое управление усилением (AGC)
echo -n "SET_GAIN:AUTO" | zmcat ipc:///tmp/yarr_control
```

---

## ⚓️ Интеграция с внешним софтом

### 1. Запуск в связке с AIS-catcher
Благодаря нормированию пакетов по 10240 байт, встроенный ZMQ-клиент `AIS-catcher` идеально сопрягается с YARR:
```bash
AIS-catcher -v -z ipc:///tmp/yarr_stream,format=cu8,rate=1152000
```
*Или альтернативный вариант через конвейер ввода:*
```bash
zmcat ipc:///tmp/yarr_stream | AIS-catcher -v -z -,format=cu8,rate=1152000
```

### 2. Подключение к OpenWebRX+
Чистый бинарный поток позволяет безболезненно скармливать данные в стандартный ввод `stdin` серверов водопадов:
```bash
zmcat ipc:///tmp/yarr_stream | openwebrx [параметры_вашего_входа_stdin]
```

---

## ⚙️ Системная оптимизация Linux (Production 24/7)

### 1. Настройка прав доступа к USB (udev-правила)
Чтобы запускать YARR от имени обычного пользователя (или через безопасный systemd-сервис без root-прав), откройте доступ к USB-чипам:

```bash
sudo nano /etc/udev/rules.d/20-rtlsdr.rules
```
Добавьте строку:
```udev
SUBSYSTEM=="usb", ATTRS{idVendor}=="0bda", ATTRS{idProduct}=="2832", MODE="0666", GROUP="plugdev"
```
Перезагрузите правила и переподключите устройство:
```bash
sudo udevadm control --reload-rules && sudo udevadm trigger
```

### 2. Отключение конфликтных ТВ-драйверов ядра
Блокируем стандартный ТВ-драйвер Linux, перехватывающий свисток:
```bash
sudo nano /etc/modprobe.d/blacklist-rtlsdr.conf
```
Внесите строки:
```text
blacklist dvb_usb_rtl2832u
blacklist rtl2832
blacklist dvb_usb_v2
blacklist dvb_core
```

### 3. Увеличение лимитов памяти USB (usbfs)
Для исключения ошибок переполнения буфера при пиковых нагрузках CPU, увеличим лимит памяти `usbfs` до 256 МБ.

* **Вариант А (Обычный ПК / Ubuntu / Debian):** В файле `/etc/default/grub` добавьте в конец строки `GRUB_CMDLINE_LINUX_DEFAULT` параметр `usbcore.usbfs_memory_mb=256`. Выполните `sudo update-grub`.
* **Вариант Б (Raspberry Pi OS):** В конец единственной строки файла `/boot/firmware/cmdline.txt` (или `/boot/cmdline.txt`) добавьте через пробел `usbcore.usbfs_memory_mb=256`.

**Перезагрузите систему:** `sudo reboot`

---

## 🚀 Автозапуск через systemd
Для обеспечения отказоустойчивости создайте файл сервиса:
```bash
sudo nano /etc/systemd/system/yarr.service
```
Конфигурация:
```ini
[Unit]
Description=YARR SDR Radio Router
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/yarr -freq 162000000 -rate 1152000 -gain AUTO -stream ipc:///tmp/yarr_stream -control ipc:///tmp/yarr_control
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal
SyslogIdentifier=yarr

[Install]
WantedBy=multi-user.target
```
Активация сервиса:
```bash
sudo cp bin/yarr /usr/local/bin/
sudo systemctl daemon-reload
sudo systemctl enable --now yarr
```
Просмотр логов в реальном времени: `sudo journalctl -u yarr -f`
