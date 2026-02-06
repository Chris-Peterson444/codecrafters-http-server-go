package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const CRLF = "\r\n"

type Method string

const (
	GET  Method = "GET"
	POST Method = "POST"
)

type ConnClosedError struct {
	msg string
}

func (e *ConnClosedError) Error() string {
	return e.msg
}

var RESP_NOTFOUND *Response = &Response{
	Proto:      "HTTP/1.1",
	StatusCode: 404,
	Message:    "Not Found",
}

var RESP_OK *Response = &Response{
	Proto:      "HTTP/1.1",
	StatusCode: 200,
	Message:    "OK",
}

type Request struct {
	Type       string
	URL        string
	Proto      string
	ProtoMajor int
	ProtoMinor int
	Headers    map[string]string
	Body       []byte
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
	sb.WriteString(string(r.Body))
	return sb.String()
}

func newIncomingRequest(conn net.Conn) (*Request, error) {
	var request Request

	reader := bufio.NewReader(conn)

	// Read first line.
	requestLine, err := reader.ReadString('\n')
	requestLine = strings.Trim(requestLine, CRLF)

	requestLineParts := strings.Split(requestLine, " ")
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

	// Read headers.
	request.Headers = make(map[string]string)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.Trim(line, CRLF)
		if line == "" {
			break
		}
		h := strings.SplitN(line, ":", 2)
		key := h[0]
		value := strings.TrimSpace(h[1])
		request.Headers[key] = value
	}

	// Read body, if any.
	contentLengthHeader, ok := request.Headers["Content-Length"]
	if ok {

		length, err := strconv.Atoi(strings.TrimSpace(contentLengthHeader))
		if err != nil {
			return nil, fmt.Errorf("cannot convert content length to int: %v", err)
		}

		body := make([]byte, length)
		_, err = reader.Read(body)
		if err != nil {
			return nil, fmt.Errorf("cannot read body: %v", err)
		}

		request.Body = body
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
	Body       []byte
}

func (m *Response) String() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%v %v %v\r\n", m.Proto, m.StatusCode, m.Message))
	for key, value := range m.Headers {
		sb.WriteString(fmt.Sprintf("%v: %v\r\n", key, value))
	}
	sb.WriteString("\r\n")
	// sb.WriteString(string(m.Body))
	return sb.String()
}

func (m *Response) Build() []byte {
	var bb bytes.Buffer
	bb.WriteString(fmt.Sprintf("%v %v %v\r\n", m.Proto, m.StatusCode, m.Message))
	for key, value := range m.Headers {
		bb.WriteString(fmt.Sprintf("%v: %v\r\n", key, value))
	}
	bb.WriteString("\r\n")
	bb.Write(m.Body)
	return bb.Bytes()
}

type handleFunc func(req *Request, conn net.Conn) *Response

type Server struct {
	fileDir  string
	handlers map[string]handleFunc
	listener net.Listener
	address  string
	port     string

	err error
}

type serverOption func(s *Server)

func WithFileDir(dir string) serverOption {
	return func(s *Server) {
		s.fileDir = dir
	}
}

func WithPort(p int) serverOption {
	return func(s *Server) {
		if p < 0 {
			s.err = fmt.Errorf("port cannot be negative: %d", p)
			return
		}
		s.port = strconv.Itoa(p)
	}
}

func NewServer(options ...serverOption) *Server {
	server := &Server{
		fileDir:  "",
		handlers: make(map[string]handleFunc),
		address:  "0.0.0.0",
		port:     "8080",
	}

	for _, opt := range options {
		opt(server)
	}

	server.handlers["/"] = rootHandler

	return server
}

func (s *Server) registerHandler(url string, handler handleFunc) error {
	if s == nil {
		return errors.New(`cannot register handler to nil server`)
	}
	if s.handlers == nil {
		s.handlers = make(map[string]handleFunc)
	}
	// TODO: Log this better.
	if _, ok := s.handlers[url]; ok {
		fmt.Printf("warning: overwriting existing handler for endpoint %q\n", url)
	}

	s.handlers[url] = handler
	return nil
}

func handleConnection(server *Server, conn net.Conn) {
	for {
		err := server.handleConnection(conn)
		var closeErr *ConnClosedError
		if errors.As(err, &closeErr) {
			return
		}
		if err != nil {
			fmt.Println("Error handling connection: ", err.Error())
		}
	}
}

func (s *Server) ListenAndServe() error {
	if s.err != nil {
		return s.err
	}
	address := s.address + ":" + s.port
	l, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("Failed to bind to port %v", s.port)
	}

	for {
		conn, err := l.Accept()
		if err != nil {
			fmt.Println("Error accepting connection: ", err.Error())
		} else {
			fmt.Printf("Accepted connection from: %v\n", conn.LocalAddr())
			go handleConnection(s, conn)
		}
	}
}

func echoHandler(req *Request, conn net.Conn) *Response {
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
		Body: []byte(message),
	}
	return response
}

func userAgentHandler(req *Request, conn net.Conn) *Response {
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
		Body: []byte(message),
	}
	return response
}

func filesHandlerPOST(req *Request, conn net.Conn, serverFilesPath string) *Response {
	urlSections := strings.Split(req.URL, "/")
	if len(urlSections) != 3 {
		return RESP_NOTFOUND
	}
	file := urlSections[2]
	path := filepath.Join(serverFilesPath, file)
	err := os.WriteFile(path, req.Body, 0777)
	if err != nil {
		fmt.Printf("error writing file: %v\n", err)
		return RESP_NOTFOUND
	}
	response := &Response{
		Proto:      "HTTP/1.1",
		StatusCode: 201,
		Message:    "Created",
	}
	return response
}

func filesHandlerGET(req *Request, conn net.Conn, serverFilesPath string) *Response {
	urlSections := strings.Split(req.URL, "/")
	if len(urlSections) != 3 {
		return RESP_NOTFOUND
	}
	file := urlSections[2]
	path := filepath.Join(serverFilesPath, file)
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("error reading file: %v\n", err)
		return RESP_NOTFOUND
	}
	response := &Response{
		Proto:      "HTTP/1.1",
		StatusCode: 200,
		Message:    "OK",
		Headers: map[string]string{
			"Content-Type":   "application/octet-stream",
			"Content-Length": strconv.Itoa(len(data)),
		},
		Body: data,
	}
	return response
}

func (s *Server) filesHandler(req *Request, conn net.Conn) *Response {
	switch req.Type {
	case "GET":
		return filesHandlerGET(req, conn, s.fileDir)
	case "POST":
		return filesHandlerPOST(req, conn, s.fileDir)
	default:
		return RESP_NOTFOUND
	}
}

func rootHandler(_ *Request, conn net.Conn) *Response {
	return RESP_OK
}

func defaultHandler(_ *Request, conn net.Conn) *Response {
	return RESP_NOTFOUND
}

func send(conn net.Conn, resp *Response) error {
	fmt.Printf("about to send: %q\n", resp.String())
	_, err := conn.Write(resp.Build())
	if err != nil {
		return fmt.Errorf("Error writing to connection: %v", err.Error())
	}
	return nil
}

func (s *Server) handleConnection(conn net.Conn) error {
	req, err := newIncomingRequest(conn)
	if err != nil {
		conn.Close()
		return &ConnClosedError{
			msg: fmt.Sprintf("Error creating request: %v", err),
		}
	}
	urlSections := strings.Split(req.URL, "/")
	path := ""

	if len(urlSections) < 2 || urlSections[1] == "" {
		path = "/"
	} else {
		path = urlSections[1]
	}

	var handler handleFunc
	handler, ok := s.handlers[path]
	if !ok {
		handler = defaultHandler
	}

	resp := handler(req, conn)

	// TODO: Actual compression.
	value, ok := req.Headers["Accept-Encoding"]
	if ok {
		encodings := strings.Split(strings.TrimSpace(value), ", ")
		if slices.Contains(encodings, "gzip") {
			var compressed bytes.Buffer
			gz := gzip.NewWriter(&compressed)

			if _, err := gz.Write(resp.Body); err != nil {
				return fmt.Errorf("error writing to compressed body: %v", err)
			}
			if err := gz.Close(); err != nil {
				return fmt.Errorf("error closing compressed body: %v", err)
			}

			resp.Body = compressed.Bytes()
			resp.Headers["Content-Length"] = strconv.Itoa(len(resp.Body))
			resp.Headers["Content-Encoding"] = "gzip"
		}
	}

	var doClose bool
	if value, ok := req.Headers["Connection"]; ok && value == "close" {
		doClose = true
		resp.Headers["Connection"] = "close"
	}

	err = send(conn, resp)
	if err != nil {
		return err
	}

	if doClose {
		conn.Close()
		return &ConnClosedError{}
	}

	return nil
}

func main() {
	// You can use print statements as follows for debugging, they'll be visible when running tests.
	fmt.Println("Logs from your program will appear here!")

	var directory string
	flag.StringVar(&directory, "directory", "/", "directory for files")

	flag.Parse()

	fmt.Printf("Will look for files in %q\n", directory)

	server := NewServer(
		WithPort(4221),
		WithFileDir(directory),
	)
	server.registerHandler("echo", echoHandler)
	server.registerHandler("user-agent", userAgentHandler)
	server.registerHandler("files", server.filesHandler)

	err := server.ListenAndServe()
	if err != nil {
		fmt.Printf("error during execution: %v", err)
		os.Exit(1)
	}
}
