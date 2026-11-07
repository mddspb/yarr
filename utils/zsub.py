#!/usr/bin/env python3
import sys
import zmq

def main():
    if len(sys.argv) < 2:
        print("Использование: ./zsub.py <адрес_сокета>", file=sys.stderr)
        print("Пример: ./zsub.py ipc:///tmp/yarr_stream", file=sys.stderr)
        sys.exit(1)

    socket_address = sys.argv[1]
    context = zmq.Context()
    socket = context.socket(zmq.SUB)
    
    try:
        socket.connect(socket_address)
        # Подписываемся на ВСЕ сообщения (пустой префикс)
        socket.setsockopt_string(zmq.SUBSCRIBE, "")
        
        # Бесконечный цикл чтения
        while True:
            message = socket.recv()
            # Декодируем байты в текст, игнорируя битые символы
            print(message.decode('utf-8', errors='ignore'), end='', flush=True)
            
    except KeyboardInterrupt:
        # Корректный выход по Ctrl+C без вываливания ошибки в консоль
        pass
    finally:
        socket.close()
        context.term()

if __name__ == "__main__":
    main()
