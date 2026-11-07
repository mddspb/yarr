#!/usr/bin/env python3
import sys
import time
import zmq

def main():
    if len(sys.argv) < 2:
        print("Использование: echo -n \"данные\" | ./zpub.py <адрес_сокета>", file=sys.stderr)
        print("Пример: echo -n \"SET_FREQ:161\" | ./zpub.py ipc:///tmp/yarr_control", file=sys.stderr)
        sys.exit(1)

    socket_address = sys.argv[1]
    
    # Читаем всё, что пришло на вход (из stdin)
    input_data = sys.stdin.read()
    if not input_data:
        return

    context = zmq.Context()
    socket = context.socket(zmq.PUB)
    
    try:
        socket.connect(socket_address)
        # Важно: даем ZMQ около 150мс на установку IPC-соединения, 
        # иначе сообщение может уйти «в никуда» до того, как сокет привяжется.
        time.sleep(0.15)
        
        socket.send(input_data.encode('utf-8'))
    finally:
        socket.close()
        context.term()

if __name__ == "__main__":
    main()
