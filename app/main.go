package main

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// Ensures gofmt doesn't remove the "net" and "os" imports above (feel free to remove this!)
var (
	_ = net.Listen
	_ = os.Exit
)

const CRLF = "\r\n"

func main() {
	// You can use print statements as follows for debugging, they'll be visible when running tests.
	fmt.Println("Logs from your program will appear here!")

	// TODO: Uncomment the code below to pass the first stage

	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221")
		os.Exit(1)
	}

	conn, err := l.Accept()
	if err != nil {
		fmt.Println("Error accepting connection: ", err.Error())
		os.Exit(1)
	}
	fmt.Printf("Accepted connection from: %v\n", conn.LocalAddr())

	buffer := make([]byte, 2048)
	n, err := conn.Read(buffer)
	if err != nil {
		fmt.Printf("Error reading socket: %v", err)
	}

	request := string(buffer[:n])
	fmt.Printf("Recieved Data: %q\n", request)
	lines := strings.Split(request, CRLF)
	path := strings.Split(lines[0], " ")[1]

	var res string
	switch path {
	case "/":
		res = "HTTP/1.1 200 OK\r\n\r\n"
	default:
		res = "HTTP/1.1 404 Not Found\r\n\r\n"
	}

	_, err = conn.Write([]byte(res))
	if err != nil {
		fmt.Println("Error writing to connectiong: ", err.Error())
		os.Exit(1)
	}
	conn.Close()
}
