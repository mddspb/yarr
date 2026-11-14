package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	gortlsdr "github.com/jpoirier/gortlsdr"
	zmq4 "github.com/pebbe/zmq4"
)

const (
	PacketSize = 10240 // Жесткий квант: 5120 комплексных отсчетов (CU8)
	BufCount   = 15   // Количество асинхронных буферов
)

// Глобальная очередь для передачи данных из C-колбэка в Go-воркер
var dataChan = make(chan []byte, BufCount)
var freeBuffers chan []byte
var droppedChunks uint64
var droppedBytes uint64
var sendErrors uint64

func rtlsdrCallback(buf []byte) {
	select {
	case owned := <-freeBuffers:
		if len(buf) > cap(owned) {
			freeBuffers <- owned
			atomic.AddUint64(&droppedChunks, 1)
			atomic.AddUint64(&droppedBytes, uint64(len(buf)))
			return
		}

		owned = owned[:len(buf)]
		copy(owned, buf)
		select {
		case dataChan <- owned:
		default:
			freeBuffers <- owned[:cap(owned)]
			atomic.AddUint64(&droppedChunks, 1)
			atomic.AddUint64(&droppedBytes, uint64(len(buf)))
		}
	default:
		atomic.AddUint64(&droppedChunks, 1)
		atomic.AddUint64(&droppedBytes, uint64(len(buf)))
	}
}

func main() {
	// 1. Объявляем CLI флаги
	freqFlag := flag.Int("freq", 162000000, "Центральная частота приема в Гц")
	rateFlag := flag.Int("rate", 1536000, "Частота дискретизации в Гц (рекомендуется 768000 или 1536000)")
	gainFlag := flag.String("gain", "AUTO", "Усиление тюнера в дБ * 10 или AUTO")
	streamAddrFlag := flag.String("stream", "ipc:///tmp/yarr_stream", "ZMQ адрес для публикации IQ потока")
	controlAddrFlag := flag.String("control", "ipc:///tmp/yarr_control", "ZMQ адрес для контура управления")

	flag.Parse()

	// 2. ДИНАМИЧЕСКИЙ РАСЧЕТ CHUNKSIZE
	// Округляем целевой размер 256 КиБ вниз до целого числа ZMQ-пакетов.
	const targetChunkSize = 262144
	packetsPerChunk := targetChunkSize / PacketSize // Сколько целых пакетов влезет
	if packetsPerChunk == 0 {
		packetsPerChunk = 1
	}
	computedChunkSize := packetsPerChunk * PacketSize

	dataChan = make(chan []byte, BufCount)
	freeBuffers = make(chan []byte, BufCount)
	for i := 0; i < BufCount; i++ {
		freeBuffers <- make([]byte, computedChunkSize)
	}

	log.Printf(
		"[YARR] Расчет буферов: PacketSize = %d B, ChunkSize = %d B (%d пакетов/чанк)",
		PacketSize, computedChunkSize, packetsPerChunk)

	// 3. Инициализация ZeroMQ контекста
	context, err := zmq4.NewContext()
	if err != nil {
		log.Fatalf("Ошибка контекста ZMQ: %v", err)
	}
	defer context.Term()

	pubSocket, err := context.NewSocket(zmq4.PUB)
	if err != nil {
		log.Fatalf("Ошибка создания PUB сокета: %v", err)
	}
	defer pubSocket.Close()
	_ = pubSocket.SetSndhwm(100)

	err = pubSocket.Bind(*streamAddrFlag)
	if err != nil {
		log.Fatalf("Ошибка bind PUB ZMQ: %v", err)
	}
	log.Printf("[YARR] Стрим-сокет поднят на %s\n", *streamAddrFlag)

	cmdSocket, err := context.NewSocket(zmq4.REP)
	if err != nil {
		log.Fatalf("Ошибка создания REP сокета: %v", err)
	}
	defer cmdSocket.Close()

	err = cmdSocket.Bind(*controlAddrFlag)
	if err != nil {
		log.Fatalf("Ошибка bind REP ZMQ: %v", err)
	}
	log.Printf("[YARR] Контроль-сокет поднят на %s\n", *controlAddrFlag)

	// 4. Инициализация RTL-SDR
	if gortlsdr.GetDeviceCount() == 0 {
		log.Fatal("RTL-SDR устройство не найдено.")
	}

	sdr, err := gortlsdr.Open(0)
	if err != nil {
		log.Fatalf("Ошибка открытия SDR: %v", err)
	}
	defer sdr.Close()

	// Применяем стартовые параметры из CLI флагов
	_ = sdr.SetSampleRate(*rateFlag)
	_ = sdr.SetCenterFreq(*freqFlag)

	// Настройка усиления (Gain / AGC)
	gainStr := strings.ToUpper(*gainFlag)
	if gainStr == "AUTO" || gainStr == "AGC" {
		_ = sdr.SetTunerGainMode(false)
		log.Println("[SDR] Включено автоматическое усиление (AGC)")
	} else {
		gainVal, err := strconv.Atoi(gainStr)
		if err == nil {
			_ = sdr.SetTunerGainMode(true)
			_ = sdr.SetTunerGain(gainVal)
			log.Printf("[SDR] Ручное усиление установлено на %.1f dB (%d)\n", float64(gainVal)/10.0, gainVal)
		} else {
			log.Println("[SDR] Неверный формат gain, активирован AGC")
			_ = sdr.SetTunerGainMode(false)
		}
	}
	_ = sdr.ResetBuffer()

	// Перехват системных сигналов завершения (Ctrl+C)
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	log.Println("[YARR] Приемник успешно инициализирован.")
	log.Printf("[YARR] Стартовая частота: %d Hz, Сэмплрейт: %d Hz\n", *freqFlag, *rateFlag)

	// 5. Горутина-воркер публикует пакеты напрямую из принадлежащих Go буферов.
	go func() {
		packetRemainder := make([]byte, 0, PacketSize)
		sendPacket := func(packet []byte) {
			if _, err := pubSocket.SendBytes(packet, zmq4.DONTWAIT); err != nil {
				atomic.AddUint64(&sendErrors, 1)
			}
		}

		for buf := range dataChan {
			owned := buf
			if len(packetRemainder) > 0 && len(buf) > 0 {
				n := PacketSize - len(packetRemainder)
				if n > len(buf) {
					n = len(buf)
				}
				packetRemainder = append(packetRemainder, buf[:n]...)
				buf = buf[n:]
				if len(packetRemainder) == PacketSize {
					sendPacket(packetRemainder)
					packetRemainder = packetRemainder[:0]
				}
			}

			for len(buf) >= PacketSize {
				sendPacket(buf[:PacketSize])
				buf = buf[PacketSize:]
			}

			if len(buf) > 0 {
				packetRemainder = append(packetRemainder, buf...)
			}

			freeBuffers <- owned[:cap(owned)]
		}
	}()

	// 6. Горутина-Управленец: Обработка команд через REP сокет
	go func() {
		log.Println("[YARR] Контур локального управления запущен...")
		for {
			msg, err := cmdSocket.Recv(0)
			if err != nil {
				continue
			}

			parts := strings.Split(strings.TrimSpace(msg), ":")
			if len(parts) == 0 {
				_, _ = cmdSocket.Send("ERROR: Empty command", 0)
				continue
			}

			switch parts[0] {
			case "SET_FREQ":
				if len(parts) < 2 {
					_, _ = cmdSocket.Send("ERROR: Missing frequency value", 0)
					continue
				}
				freq, err := strconv.ParseUint(parts[1], 10, 32)
				if err != nil {
					_, _ = cmdSocket.Send("ERROR: Invalid frequency format", 0)
					continue
				}

				err = sdr.SetCenterFreq(int(freq))
				if err != nil {
					_, _ = cmdSocket.Send(fmt.Sprintf("ERROR: Failed to set freq: %v", err), 0)
				} else {
					_ = sdr.ResetBuffer()
					_, _ = cmdSocket.Send(fmt.Sprintf("OK: Freq changed to %d", freq), 0)
					log.Printf("[REMOTE] Частота изменена на %d Hz\n", freq)
				}

			case "SET_RATE":
				if len(parts) < 2 {
					_, _ = cmdSocket.Send("ERROR: Missing sample rate value", 0)
					continue
				}
				rate, err := strconv.ParseUint(parts[1], 10, 32)
				if err != nil {
					_, _ = cmdSocket.Send("ERROR: Invalid sample rate format", 0)
					continue
				}

				err = sdr.SetSampleRate(int(rate))
				if err != nil {
					_, _ = cmdSocket.Send(fmt.Sprintf("ERROR: Failed to set sample rate: %v", err), 0)
				} else {
					_ = sdr.ResetBuffer()
					_, _ = cmdSocket.Send(fmt.Sprintf("OK: Sample rate changed to %d", rate), 0)
					log.Printf("[REMOTE] Частота дискретизации изменена на %d Hz\n", rate)
				}

			case "SET_GAIN":
				if len(parts) < 2 {
					_, _ = cmdSocket.Send("ERROR: Missing gain value", 0)
					continue
				}

				cmdGainStr := strings.ToUpper(parts[1])
				if cmdGainStr == "AUTO" || cmdGainStr == "AGC" {
					err = sdr.SetTunerGainMode(false)
					if err != nil {
						_, _ = cmdSocket.Send(fmt.Sprintf("ERROR: Failed to set AGC: %v", err), 0)
					} else {
						_, _ = cmdSocket.Send("OK: Tuner AGC enabled", 0)
						log.Println("[REMOTE] Включено автоматическое усиление (AGC)")
					}
				} else {
					gain, err := strconv.ParseInt(parts[1], 10, 32)
					if err != nil {
						_, _ = cmdSocket.Send("ERROR: Invalid gain format. Use 'AUTO' or integer", 0)
						continue
					}

					_ = sdr.SetTunerGainMode(true)
					err = sdr.SetTunerGain(int(gain))
					if err != nil {
						_, _ = cmdSocket.Send(fmt.Sprintf("ERROR: Failed to set gain: %v", err), 0)
					} else {
						_ = sdr.ResetBuffer()
						_, _ = cmdSocket.Send(fmt.Sprintf("OK: Gain set to %d", gain), 0)
						log.Printf("[REMOTE] Ручное усиление установлено на %.1f dB (%d)\n", float64(gain)/10.0, gain)
					}
				}

			default:
				_, _ = cmdSocket.Send("ERROR: Unknown command", 0)
			}
		}
	}()

	// 7. Запуск асинхронного чтения из USB с использованием вычисленного computedChunkSize
	go func() {
		log.Println("[YARR] Асинхронное чтение из USB запущено...")
		err = sdr.ReadAsync(rtlsdrCallback, nil, BufCount, computedChunkSize)
		if err != nil {
			log.Printf("[SDR] Асинхронный поток завершился: %v\n", err)
		}
	}()

	<-sigChan
	log.Println("\n[YARR] Получен сигнал остановки. Корректное завершение работы...")

	_ = sdr.CancelAsync()
	time.Sleep(100 * time.Millisecond)
	log.Printf(
		"[YARR] Потери: dropped_chunks=%d dropped_bytes=%d zmq_send_errors=%d",
		atomic.LoadUint64(&droppedChunks),
		atomic.LoadUint64(&droppedBytes),
		atomic.LoadUint64(&sendErrors),
	)

	log.Println("[YARR] Программа успешно завершила работу. Пока, капитан!")
}
