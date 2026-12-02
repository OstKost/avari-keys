// test_vless_node_add_probe is a disposable-guest-only fixture for the VLESS
// node-add staging runner. It mirrors the Gate compatibility harness: a TLS
// 1.3 Reality fallback destination, a separate local HTTP target, and a real
// SOCKS5 HTTP request through the Master-issued Xray profile.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const targetBody = "local-vless-target"
const hysteriaTargetBody = "local-hysteria-target"

type loggingListener struct{ net.Listener }

func (l loggingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		fmt.Println("REALITY_DEST_TLS_ACCEPT peer=loopback")
	}
	return c, err
}

func main() {
	if len(os.Args) < 2 {
		fail("usage: vless-probe serve|probe [flags]")
	}
	switch os.Args[1] {
	case "serve":
		serve()
	case "probe":
		probe(os.Args[2:])
	default:
		fail("unknown command")
	}
}

func serve() {
	tlsListener, err := net.Listen("tcp", "127.0.0.1:443")
	if err != nil {
		fail("bind TLS fixture: " + err.Error())
	}
	tlsTarget := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Println("REALITY_DEST_REQUEST method=GET path=/")
		_, _ = io.WriteString(w, "local-reality-destination")
	}))
	tlsTarget.Listener = loggingListener{Listener: tlsListener}
	tlsTarget.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	tlsTarget.StartTLS()
	defer tlsTarget.Close()

	httpListener, err := net.Listen("tcp", "127.0.0.1:18082")
	if err != nil {
		fail("bind HTTP fixture: " + err.Error())
	}
	httpTarget := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			fmt.Println("LOCAL_HTTP_TARGET_GET")
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(targetBody)))
		_, _ = io.WriteString(w, targetBody)
	}))
	httpTarget.Listener = httpListener
	httpTarget.Start()
	defer httpTarget.Close()

	hyListener, err := net.Listen("tcp", "127.0.0.1:18081")
	if err != nil {
		fail("bind Hysteria HTTP fixture: " + err.Error())
	}
	hyTarget := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			fmt.Println("LOCAL_HYSTERIA_TARGET_GET")
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(hysteriaTargetBody)))
		_, _ = io.WriteString(w, hysteriaTargetBody)
	}))
	hyTarget.Listener = hyListener
	hyTarget.Start()
	defer hyTarget.Close()

	fmt.Println("TLS_TARGET_READY addr=127.0.0.1:443 min_version=TLS1.3 source=Go-httptest")
	fmt.Println("HTTP_TARGET_READY addr=127.0.0.1:18082 source=Go-httptest")
	fmt.Println("HYSTERIA_HTTP_TARGET_READY addr=127.0.0.1:18081 source=Go-httptest")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
}

func probe(args []string) {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	socksAddr := fs.String("socks", "127.0.0.1:21081", "local Xray SOCKS5 listener")
	targetAddr := fs.String("target", "127.0.0.1:18082", "loopback HTTP target")
	expectedBody := fs.String("body", targetBody, "expected loopback response body")
	timeout := fs.Duration("timeout", 7*time.Second, "bounded end-to-end probe timeout")
	_ = fs.Parse(args)
	deadline := time.Now().Add(*timeout)
	stage := "socks-connect"
	conn, err := net.DialTimeout("tcp", *socksAddr, minDuration(time.Until(deadline), 2*time.Second))
	if err != nil {
		probeError(stage, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)

	stage = "socks-auth"
	if _, err = conn.Write([]byte{5, 1, 0}); err != nil {
		probeError(stage, err)
	}
	methodReply := make([]byte, 2)
	if _, err = io.ReadFull(conn, methodReply); err != nil {
		probeError(stage, err)
	}
	if methodReply[0] != 5 || methodReply[1] != 0 {
		probeError(stage, fmt.Errorf("SOCKS method reply %v", methodReply))
	}

	stage = "socks-request"
	host, portText, err := net.SplitHostPort(*targetAddr)
	if err != nil {
		probeError(stage, err)
	}
	ip := net.ParseIP(host).To4()
	port, err := strconv.Atoi(portText)
	if err != nil || ip == nil || port < 1 || port > 65535 {
		probeError(stage, errors.New("test target must be an IPv4 loopback endpoint"))
	}
	request := []byte{5, 1, 0, 1, ip[0], ip[1], ip[2], ip[3], byte(port >> 8), byte(port)}
	if _, err = conn.Write(request); err != nil {
		probeError(stage, err)
	}
	connectReply := make([]byte, 10)
	if _, err = io.ReadFull(conn, connectReply); err != nil {
		probeError(stage, err)
	}
	if connectReply[1] != 0 {
		probeError(stage, fmt.Errorf("SOCKS CONNECT status %d", connectReply[1]))
	}

	stage = "send-http-request"
	if _, err = fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", *targetAddr); err != nil {
		probeError(stage, err)
	}
	stage = "read-http-response"
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		probeError(stage, err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		probeError(stage, err)
	}
	if response.StatusCode != http.StatusOK || string(body) != *expectedBody {
		probeError("http-response", fmt.Errorf("status=%d body=%q", response.StatusCode, body))
	}
	fmt.Printf("PROBE_HTTP status=%d body=%s\n", response.StatusCode, *expectedBody)
}

func probeError(stage string, err error) {
	typ := "RuntimeError"
	var netErr net.Error
	switch {
	case errors.Is(err, io.EOF):
		typ = "EOFError"
	case errors.As(err, &netErr) && netErr.Timeout():
		typ = "TimeoutError"
	case strings.Contains(strings.ToLower(err.Error()), "connection reset"):
		typ = "ConnectionResetError"
	case strings.Contains(strings.ToLower(err.Error()), "broken pipe"):
		typ = "BrokenPipeError"
	}
	detail := strings.ReplaceAll(err.Error(), "\n", " ")
	if len(detail) > 160 {
		detail = detail[:160]
	}
	fmt.Fprintf(os.Stderr, "VLESS_PROBE_ERROR=%s type=%s detail=%s\n", stage, typ, detail)
	os.Exit(1)
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, "VLESS_FIXTURE_ERROR="+message)
	os.Exit(1)
}
