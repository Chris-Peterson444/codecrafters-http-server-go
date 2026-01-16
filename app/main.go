package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

const CRLF = "\r\n"

type Method string

const (
	GET  Method = "GET"
	POST Method = "POST"
)

type Request struct {
	Type       string
	URL        string
	Proto      string
	ProtoMajor int
	ProtoMinor int
	Headers    map[string]string
	Body       string
}

func (r *Request) String() string {
	var sb strings.Builder
	// Request line.
	sb.WriteString(fmt.Sprintf("%v\n%v\n%v\n\r\n", r.Type, r.URL, r.Proto))
	// Headers section
	sb.WriteString("\n")
	for key, value := range r.Headers {
		sb.WriteString(fmt.Sprintf("%v: %v\r\n", key, value))
	}
	sb.WriteString("\r\n\n")
	sb.WriteString(r.Body)
	return sb.String()
}

func newRequest(conn net.Conn) (*Request, error) {
	buffer := make([]byte, 2048)
	n, err := conn.Read(buffer)
	if err != nil {
		fmt.Printf("Error reading socket: %v", err)
	}
	// TODO: Handle Content-Length header.
	var request Request
	data := string(buffer[:n])
	fmt.Printf("Recieved Data: %q\n", data)
	lines := strings.Split(data, CRLF)
	requestLineParts := strings.Split(lines[0], " ")
	if len(requestLineParts) != 3 {
		return nil, fmt.Errorf("expected 3 components of request, recieved %d", len(requestLineParts))
	}
	request.Type = requestLineParts[0]
	request.URL = requestLineParts[1]
	request.Proto = requestLineParts[2]

	if !strings.HasPrefix(request.Proto, "HTTP/") {
		return nil, fmt.Errorf("invalid HTTP prototype: %q", request.Proto)
	}

	version := strings.Split(request.Proto, "/")[1]
	nums := strings.Split(version, ".")
	request.ProtoMajor, err = strconv.Atoi(nums[0])
	if err != nil {
		return nil, fmt.Errorf("error getting prototype major version: %v", err)
	}
	if len(nums) == 2 {
		request.ProtoMinor, err = strconv.Atoi(nums[1])
		if err != nil {
			return nil, fmt.Errorf("error getting prototype minor version: %v", err)
		}
	}

	request.Headers = make(map[string]string)
	for i := 1; i < len(lines); i++ {
		if lines[i] == "" {
			continue
		}
		header := strings.SplitN(lines[i], ":", 2)
		request.Headers[header[0]] = header[1]
	}

	fmt.Printf("Creating the following request: \n%q\n", request.String())

	return &request, nil
}

type Response struct {
	Proto      string
	ProtoMajor int
	ProtoMinor int
	StatusCode int
	Message    string
	Headers    map[string]string
	Body       string
}

func (m *Response) String() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%v %v %v\r\n", m.Proto, m.StatusCode, m.Message))
	for key, value := range m.Headers {
		sb.WriteString(fmt.Sprintf("%v: %v\r\n", key, value))
	}
	sb.WriteString("\r\n")
	sb.WriteString(m.Body)
	return sb.String()
}

func echoHandler(req *Request, conn net.Conn) error {
	path := strings.Split(req.URL, "/")
	message := path[len(path)-1]
	response := &Response{
		Proto:      "HTTP/1.1",
		StatusCode: 200,
		Message:    "OK",
		Headers: map[string]string{
			"Content-Type":   "text/plain",
			"Content-Length": strconv.Itoa(len(message)),
		},
		Body: message,
	}
	_, err := conn.Write([]byte(response.String()))
	if err != nil {
		return fmt.Errorf("Error writing echo response: %v", err.Error())
	}
	return nil
}

func userAgentHandler(req *Request, conn net.Conn) error {
	message := req.Headers["User-Agent"]
	message = strings.Trim(message, " ")
	response := &Response{
		Proto:      "HTTP/1.1",
		StatusCode: 200,
		Message:    "OK",
		Headers: map[string]string{
			"Content-Type":   "text/plain",
			"Content-Length": strconv.Itoa(len(message)),
		},
		Body: message,
	}
	_, err := conn.Write([]byte(response.String()))
	if err != nil {
		return fmt.Errorf("Error writing echo response: %v", err.Error())
	}
	return nil
}

func filesHandler(req *Request, conn net.Conn) error {
	urlSections := strings.Split(req.URL, "/")
	_ = urlSections[len(urlSections)-1]

	// response := &Response{
	// 	Proto:      "HTTP/1.1",
	// 	StatusCode: 200,
	// 	Message:    "OK",
	// 	Headers: map[string]string{
	// 		"Content-Type":   "text/plain",
	// 		"Content-Length": strconv.Itoa(len(message)),
	// 	},
	// 	Body: message,
	// }
	// _, err := conn.Write([]byte(response.String()))
	// if err != nil {
	// 	return fmt.Errorf("Error writing echo response: %v", err.Error())
	// }
	return nil
}

func handleConnection(conn net.Conn) error {
	req, err := newRequest(conn)
	if err != nil {
		fmt.Println("Error creating request: ", err.Error())
		os.Exit(1)
	}

	var res string
	switch {
	case strings.HasPrefix(req.URL, "/echo/"):
		return echoHandler(req, conn)
	case req.URL == "/user-agent":
		return userAgentHandler(req, conn)
	case strings.HasPrefix(req.URL, "/files/"):
		return filesHandler(req, conn)
	case req.URL == "/":
		res = "HTTP/1.1 200 OK\r\n\r\n"
	default:
		res = "HTTP/1.1 404 Not Found\r\n\r\n"
	}

	_, err = conn.Write([]byte(res))
	if err != nil {
		return fmt.Errorf("Error writing to connection: %v", err.Error())
	}
	conn.Close()

	return nil
}

func serve(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Error accepting connection: ", err.Error())
			os.Exit(1)
		}
		fmt.Printf("Accepted connection from: %v\n", conn.LocalAddr())

		go func() {
			err = handleConnection(conn)
			if err != nil {
				fmt.Println("Error handling connection: ", err.Error())
				// os.Exit(1)
			}
		}()
	}
}

func main() {
	// You can use print statements as follows for debugging, they'll be visible when running tests.
	fmt.Println("Logs from your program will appear here!")

	var directory string
	flag.StringVar(&directory, "directory", "/", "directory for files")

	flag.Parse()

	fmt.Printf("Will look for files in %q\n", directory)

	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221")
		os.Exit(1)
	}

	serve(l)
}
