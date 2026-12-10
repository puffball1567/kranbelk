package kranbelk

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	stdmail "net/mail"
	"strings"
	"testing"
	"time"
)

type smtpTestCapture struct {
	mailFrom   string
	recipients []string
	auth       string
	data       string
}

type smtpTestResult struct {
	capture smtpTestCapture
	err     error
}

func smtpTestCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private}, roots
}

func startSMTPTestServer(t *testing.T, certificate tls.Certificate, mode string) (int, <-chan smtpTestResult) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	results := make(chan smtpTestResult, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			results <- smtpTestResult{err: err}
			return
		}
		defer connection.Close()
		capture, err := serveSMTPTestConnection(connection, certificate, mode)
		results <- smtpTestResult{capture: capture, err: err}
	}()
	return listener.Addr().(*net.TCPAddr).Port, results
}

func serveSMTPTestConnection(connection net.Conn, certificate tls.Certificate, mode string) (smtpTestCapture, error) {
	var capture smtpTestCapture
	if mode == "drop-greeting" {
		return capture, nil
	}
	if err := connection.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return capture, err
	}
	reader := bufio.NewReader(connection)
	writer := bufio.NewWriter(connection)
	reply := func(line string) error {
		if _, err := writer.WriteString(line + "\r\n"); err != nil {
			return err
		}
		return writer.Flush()
	}
	read := func() (string, error) {
		line, err := reader.ReadString('\n')
		return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), err
	}
	if err := reply("220 smtp.test ready"); err != nil {
		return capture, err
	}
	line, err := read()
	if err != nil {
		return capture, err
	}
	if !strings.HasPrefix(line, "EHLO ") {
		return capture, fmt.Errorf("expected EHLO, got %q", line)
	}
	if mode == "drop-hello" {
		return capture, nil
	}
	if mode == "no-starttls" {
		return capture, reply("250 smtp.test")
	}
	if err := reply("250-smtp.test"); err != nil {
		return capture, err
	}
	if err := reply("250 STARTTLS"); err != nil {
		return capture, err
	}
	line, err = read()
	if err != nil {
		return capture, err
	}
	if line != "STARTTLS" {
		return capture, fmt.Errorf("expected STARTTLS, got %q", line)
	}
	if err := reply("220 ready for TLS"); err != nil {
		return capture, err
	}
	secure := tls.Server(connection, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
	if err := secure.Handshake(); err != nil {
		return capture, err
	}
	reader = bufio.NewReader(secure)
	writer = bufio.NewWriter(secure)
	line, err = read()
	if err != nil {
		return capture, err
	}
	if !strings.HasPrefix(line, "EHLO ") {
		return capture, fmt.Errorf("expected secure EHLO, got %q", line)
	}
	if err := reply("250-smtp.test"); err != nil {
		return capture, err
	}
	if err := reply("250 AUTH PLAIN"); err != nil {
		return capture, err
	}
	line, err = read()
	if err != nil {
		return capture, err
	}
	if strings.HasPrefix(line, "AUTH PLAIN ") {
		capture.auth = line
		if mode == "reject-auth" {
			return capture, reply("535 authentication refused")
		}
		if err := reply("235 authenticated"); err != nil {
			return capture, err
		}
		line, err = read()
		if err != nil {
			return capture, err
		}
	}
	if !strings.HasPrefix(line, "MAIL FROM:") {
		return capture, fmt.Errorf("expected MAIL, got %q", line)
	}
	if mode == "reject-mail" {
		return capture, reply("550 sender refused")
	}
	capture.mailFrom = line
	if err := reply("250 sender accepted"); err != nil {
		return capture, err
	}
	for {
		line, err = read()
		if err != nil {
			return capture, err
		}
		if !strings.HasPrefix(line, "RCPT TO:") {
			break
		}
		capture.recipients = append(capture.recipients, line)
		if mode == "reject-recipient" {
			return capture, reply("550 recipient refused")
		}
		if err := reply("250 recipient accepted"); err != nil {
			return capture, err
		}
	}
	if line != "DATA" {
		return capture, fmt.Errorf("expected DATA, got %q", line)
	}
	if mode == "reject-data" {
		return capture, reply("554 data refused")
	}
	if err := reply("354 send data"); err != nil {
		return capture, err
	}
	var data strings.Builder
	for {
		line, err = read()
		if err != nil {
			return capture, err
		}
		if line == "." {
			break
		}
		if strings.HasPrefix(line, "..") {
			line = line[1:]
		}
		data.WriteString(line + "\r\n")
	}
	capture.data = data.String()
	if mode == "reject-queue" {
		return capture, reply("554 queue refused")
	}
	if err := reply("250 queued"); err != nil {
		return capture, err
	}
	line, err = read()
	if err != nil {
		return capture, err
	}
	if line != "QUIT" {
		return capture, fmt.Errorf("expected QUIT, got %q", line)
	}
	if mode == "reject-quit" {
		return capture, reply("550 quit refused")
	}
	return capture, reply("221 bye")
}

func awaitSMTPTestResult(t *testing.T, results <-chan smtpTestResult) smtpTestResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(4 * time.Second):
		t.Fatal("SMTP test server did not finish")
		return smtpTestResult{}
	}
}

func TestSMTPMailTransportSecureDelivery(t *testing.T) {
	certificate, roots := smtpTestCertificate(t)
	port, results := startSMTPTestServer(t, certificate, "deliver")
	transport, err := createSMTPMailTransport("127.0.0.1", port, "user", "secret", 3*time.Second, roots)
	if err != nil {
		t.Fatal(err)
	}
	message := NewMailMessage("Sender <sender@example.test>", []string{"Alice <alice@example.test>", "bob@example.test"}, "報告 ready", "hello\n.line\r\n終わり")
	if err := sendMail(transport.Adapter(), context.Background(), message); err != nil {
		t.Fatal(err)
	}
	result := awaitSMTPTestResult(t, results)
	if result.err != nil {
		t.Fatal(result.err)
	}
	if !strings.Contains(result.capture.mailFrom, "sender@example.test") || len(result.capture.recipients) != 2 || !strings.Contains(result.capture.recipients[0], "alice@example.test") || !strings.Contains(result.capture.auth, "AUTH PLAIN ") {
		t.Fatalf("unexpected SMTP envelope: %#v", result.capture)
	}
	credentials, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(result.capture.auth, "AUTH PLAIN "))
	if err != nil || string(credentials) != "\x00user\x00secret" {
		t.Fatalf("unexpected credentials sent after TLS: %q, %v", credentials, err)
	}
	parsed, err := stdmail.ReadMessage(strings.NewReader(result.capture.data))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
	if err != nil || subject != message.Subject {
		t.Fatalf("subject encoding: %q, %v", subject, err)
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(parsed.Body))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(decoded); got != "hello\r\n.line\r\n終わり\r\n" {
		t.Fatalf("body encoding: %q", got)
	}
	if parsed.Header.Get("Content-Transfer-Encoding") != "quoted-printable" {
		t.Fatal("missing transfer encoding")
	}
}

func TestSMTPMailTransportTLSRequiredAndRefused(t *testing.T) {
	certificate, roots := smtpTestCertificate(t)
	message := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Hi", "Body")
	for _, mode := range []string{"no-starttls", "reject-mail", "reject-recipient", "reject-data", "reject-queue", "reject-quit", "drop-greeting", "drop-hello", "reject-auth"} {
		t.Run(mode, func(t *testing.T) {
			port, results := startSMTPTestServer(t, certificate, mode)
			username, password := "", ""
			if mode == "reject-auth" {
				username, password = "user", "secret"
			}
			transport, err := createSMTPMailTransport("127.0.0.1", port, username, password, 3*time.Second, roots)
			if err != nil {
				t.Fatal(err)
			}
			if err := sendMail(transport.Adapter(), context.Background(), message); err == nil {
				t.Fatal("SMTP failure was ignored")
			}
			if result := awaitSMTPTestResult(t, results); result.err != nil {
				t.Fatal(result.err)
			}
		})
	}
	port, results := startSMTPTestServer(t, certificate, "deliver")
	transport, err := createSMTPMailTransport("127.0.0.1", port, "", "", 3*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sendMail(transport.Adapter(), context.Background(), message); err == nil {
		t.Fatal("untrusted SMTP certificate was accepted")
	}
	_ = awaitSMTPTestResult(t, results)
}

func TestSMTPMailTransportOptionsAndCancellation(t *testing.T) {
	bad := []struct {
		host           string
		port           int
		user, password string
		timeout        time.Duration
	}{
		{"", 25, "", "", time.Second}, {"bad host", 25, "", "", time.Second},
		{"localhost", 0, "", "", time.Second}, {"localhost", 65536, "", "", time.Second},
		{"localhost", 25, "", "secret", time.Second}, {"localhost", 25, "bad\nuser", "", time.Second},
		{"localhost", 25, "", "", 0}, {"localhost", 25, "", "", 3 * time.Minute},
	}
	for i, option := range bad {
		if _, err := createSMTPMailTransport(option.host, option.port, option.user, option.password, option.timeout, nil); err == nil {
			t.Fatalf("invalid SMTP options %d accepted", i)
		}
	}
	transport, err := createSMTPMailTransport("127.0.0.1", 1, "", "", time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := transport.Send(context.Background(), nil); err == nil {
		t.Fatal("nil SMTP message accepted")
	}
	valid := NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Hi", "Body")
	if err := transport.Send(nil, valid); err == nil {
		t.Fatal("nil context accepted")
	}
	canceled, cancelBeforeDial := context.WithCancel(context.Background())
	cancelBeforeDial()
	if err := transport.Send(canceled, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context accepted: %v", err)
	}
	closedListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := closedListener.Addr().(*net.TCPAddr).Port
	closedListener.Close()
	transport, err = createSMTPMailTransport("127.0.0.1", closedPort, "", "", time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := transport.Send(context.Background(), valid); err == nil {
		t.Fatal("connection refusal was ignored")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	entered := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		fmt.Fprint(connection, "220 ready\r\n")
		bufio.NewReader(connection).ReadString('\n')
		close(entered)
		bufio.NewReader(connection).ReadString('\n')
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	transport, err = createSMTPMailTransport("127.0.0.1", port, "", "", time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	returned := make(chan error, 1)
	go func() {
		returned <- sendMail(transport.Adapter(), ctx, NewMailMessage("sender@example.test", []string{"alice@example.test"}, "Hi", "Body"))
	}()
	select {
	case <-entered:
		cancel()
	case <-time.After(time.Second):
		t.Fatal("SMTP client did not connect")
	}
	select {
	case err := <-returned:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SMTP cancellation did not interrupt read")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("test server did not stop")
	}
}
