import sys
import zmq
from rtlsdr import RtlSdr

# Конфигурация частот для AIS (Каналы 87B и 88B)
# Обычно выбирают центральную частоту между ними
FREQ = 162000000       # 162.0 МГц
SAMPLE_RATE = 1536000  # 1.536 МГц (кратна шагу AIS, отлично для декодера)
GAIN = 'auto'          # Или числовое значение, например, 40

def main():
    # 1. Настройка ZeroMQ
    context = zmq.Context()
    socket = context.socket(zmq.PUB)
    # Используем IPC (межпроцессные сокеты) для нулевого оверхеда в рамках хоста
    socket.bind("ipc:///tmp/ais_iq_stream")
    
    # 2. Инициализация и настройка RTL-SDR
    sdr = RtlSdr()
    try:
        sdr.sample_rate = SAMPLE_RATE
        sdr.center_freq = FREQ
        sdr.gain = GAIN
        
        print(f"SDR настроен: Freq={sdr.center_freq}Hz, Rate={sdr.sample_rate}Hz, Gain={sdr.gain}", file=sys.stderr)
        print("Трансляция в ZeroMQ запущена...", file=sys.stderr)
        
        # Callback-функция, которая вызывается libusb при наполнении буфера данными
        def callback(bytes_chunk, rtlsdr_obj):
            # Отправляем сырые байты напрямую в сокет без обработки
            # flags=zmq.NOBLOCK предотвращает зависание, если подписчики не успевают читать
            try:
                socket.send(bytes_chunk, flags=zmq.NOBLOCK)
            except zmq.Again:
                # Этот эксепшн срабатывает, если буфер ZMQ переполнен (подписчик «тормозит»)
                pass

        # Запуск бесконечного асинхронного чтения из SDR
        # 131072 байт (128КБ) — оптимальный размер блока для стабильного потока
        sdr.read_bytes_async(callback, num_bytes=131072)

    except KeyboardInterrupt:
        print("\nОстановка стрима...", file=sys.stderr)
    finally:
        # Корректно закрываем ресурсы
        sdr.cancel_read_async()
        sdr.close()
        socket.close()
        context.term()

if __name__ == "__main__":
    main()
