package smtptask

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

// TaskName is the registered task identifier for the SMTP email task.
const TaskName = "smtp.send"

// Configuration keys for the SMTP task (server settings may be shared in workflow Config;
// message fields may be set per step).
const (
	ConfigHost               = "smtpHost"               // SMTP server hostname (required)
	ConfigPort               = "smtpPort"               // SMTP server port (default: 587)
	ConfigUsername           = "smtpUsername"           // SMTP authentication username (optional)
	ConfigPassword           = "smtpPassword"           // SMTP authentication password (optional)
	ConfigUseTLS             = "smtpUseTls"             // Use implicit TLS (default: true when port == 465)
	ConfigInsecureSkipVerify = "smtpInsecureSkipVerify" // Skip TLS certificate verification (dev/test only)
	ConfigTimeoutSec         = "smtpTimeoutSec"         // Connection/send timeout in seconds (default: 30)

	ConfigFrom        = "from"        // Sender email address (required)
	ConfigTo          = "to"          // Recipient email address(es): string or []string (required)
	ConfigCC          = "cc"          // CC recipient address(es): string or []string (optional)
	ConfigBCC         = "bcc"         // BCC recipient address(es): string or []string (optional)
	ConfigSubject     = "subject"     // Email subject line (required)
	ConfigBody        = "body"        // Email body text/HTML (falls back to step JSON input if omitted)
	ConfigContentType = "contentType" // MIME content type (default: "text/plain; charset=UTF-8")
)

const (
	defaultSMTPPort        = 587
	defaultSMTPTimeout     = 30 * time.Second
	defaultSMTPContentType = "text/plain; charset=UTF-8"
)

// Config holds the resolved configuration for a single SMTP send invocation.
type Config struct {
	Host               string
	Port               int
	Username           string
	Password           string
	UseTLS             bool
	InsecureSkipVerify bool
	Timeout            time.Duration
	From               string
	To                 []string
	CC                 []string
	BCC                []string
	Subject            string
	Body               string
	ContentType        string
}

// AllRecipients returns the combined envelope recipient list (To + CC + BCC).
func (c Config) AllRecipients() []string {
	all := make([]string, 0, len(c.To)+len(c.CC)+len(c.BCC))
	all = append(all, c.To...)
	all = append(all, c.CC...)
	all = append(all, c.BCC...)
	return all
}

// Response is the JSON output produced by the SMTP task.
type Response struct {
	Sent       bool     `json:"sent"`
	From       string   `json:"from"`
	Recipients []string `json:"recipients"`
	Subject    string   `json:"subject"`
}

// Sender delivers a formatted RFC 5322 email message using the resolved Config.
type Sender func(ctx context.Context, cfg Config, msg []byte) error

// Task sends an email message via SMTP using the default net/smtp sender.
var Task workflow.TaskFunc = New(nil)

// New creates an SMTP TaskFunc using the provided Sender.
// If sender is nil, the default net/smtp sender is used.
func New(sender Sender) workflow.TaskFunc {
	if sender == nil {
		sender = defaultSMTPSender
	}

	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		cfg, err := resolveSMTPConfig(ctx, input)
		if err != nil {
			return nil, err
		}

		msg, err := buildMIMEMessage(cfg)
		if err != nil {
			return nil, err
		}

		if err := sender(ctx, cfg, msg); err != nil {
			return nil, fmt.Errorf("smtp task: send message: %w", err)
		}

		resp := Response{
			Sent:       true,
			From:       cfg.From,
			Recipients: cfg.AllRecipients(),
			Subject:    cfg.Subject,
		}
		encoded, err := json.Marshal(resp)
		if err != nil {
			return nil, fmt.Errorf("smtp task: marshal response: %w", err)
		}
		return encoded, nil
	}
}

func resolveSMTPConfig(ctx context.Context, input json.RawMessage) (Config, error) {
	host, ok := workflow.GetConfigString(ctx, ConfigHost)
	if !ok || strings.TrimSpace(host) == "" {
		return Config{}, fmt.Errorf("smtp task: missing required config %q", ConfigHost)
	}

	port, ok := workflow.GetConfigInt(ctx, ConfigPort)
	if !ok || port <= 0 {
		port = defaultSMTPPort
	}

	username, _ := workflow.GetConfigString(ctx, ConfigUsername)
	password, _ := workflow.GetConfigString(ctx, ConfigPassword)

	useTLS, hasUseTLS := workflow.GetConfigBool(ctx, ConfigUseTLS)
	if !hasUseTLS && port == 465 {
		useTLS = true
	}
	insecureSkipVerify, _ := workflow.GetConfigBool(ctx, ConfigInsecureSkipVerify)

	timeout := defaultSMTPTimeout
	if sec, hasTimeout := workflow.GetConfigInt(ctx, ConfigTimeoutSec); hasTimeout && sec > 0 {
		timeout = time.Duration(sec) * time.Second
	}

	from, ok := workflow.GetConfigString(ctx, ConfigFrom)
	if !ok || strings.TrimSpace(from) == "" {
		return Config{}, fmt.Errorf("smtp task: missing required config %q", ConfigFrom)
	}

	to, err := resolveAddressList(ctx, ConfigTo)
	if err != nil {
		return Config{}, err
	}
	if len(to) == 0 {
		return Config{}, fmt.Errorf("smtp task: missing required config %q", ConfigTo)
	}

	cc, err := resolveAddressList(ctx, ConfigCC)
	if err != nil {
		return Config{}, err
	}
	bcc, err := resolveAddressList(ctx, ConfigBCC)
	if err != nil {
		return Config{}, err
	}

	subject, ok := workflow.GetConfigString(ctx, ConfigSubject)
	if !ok || strings.TrimSpace(subject) == "" {
		return Config{}, fmt.Errorf("smtp task: missing required config %q", ConfigSubject)
	}

	body, hasBody := workflow.GetConfigString(ctx, ConfigBody)
	if !hasBody && len(input) > 0 && string(bytes.TrimSpace(input)) != "null" {
		body = string(input)
	}

	contentType, ok := workflow.GetConfigString(ctx, ConfigContentType)
	if !ok || strings.TrimSpace(contentType) == "" {
		contentType = defaultSMTPContentType
	}

	return Config{
		Host:               strings.TrimSpace(host),
		Port:               port,
		Username:           username,
		Password:           password,
		UseTLS:             useTLS,
		InsecureSkipVerify: insecureSkipVerify,
		Timeout:            timeout,
		From:               strings.TrimSpace(from),
		To:                 to,
		CC:                 cc,
		BCC:                bcc,
		Subject:            subject,
		Body:               body,
		ContentType:        contentType,
	}, nil
}

func resolveAddressList(ctx context.Context, key string) ([]string, error) {
	raw, exists := workflow.GetConfig(ctx, key)
	if !exists || raw == nil {
		return nil, nil
	}
	var addrs []string
	switch v := raw.(type) {
	case string:
		for _, part := range strings.Split(v, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				addrs = append(addrs, trimmed)
			}
		}
	case []string:
		for _, a := range v {
			if trimmed := strings.TrimSpace(a); trimmed != "" {
				addrs = append(addrs, trimmed)
			}
		}
	case []any:
		for _, item := range v {
			if trimmed := strings.TrimSpace(fmt.Sprint(item)); trimmed != "" {
				addrs = append(addrs, trimmed)
			}
		}
	default:
		return nil, fmt.Errorf("smtp task: unsupported %q config type %T", key, raw)
	}
	return addrs, nil
}

func buildMIMEMessage(cfg Config) ([]byte, error) {
	if hasCRLF(cfg.From) || hasCRLF(cfg.Subject) || hasCRLF(cfg.ContentType) {
		return nil, fmt.Errorf("smtp task: header values must not contain CR/LF")
	}
	for _, addr := range cfg.AllRecipients() {
		if hasCRLF(addr) {
			return nil, fmt.Errorf("smtp task: recipient %q must not contain CR/LF", addr)
		}
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", cfg.From)
	fmt.Fprintf(&buf, "To: %s\r\n", strings.Join(cfg.To, ", "))
	if len(cfg.CC) > 0 {
		fmt.Fprintf(&buf, "Cc: %s\r\n", strings.Join(cfg.CC, ", "))
	}
	fmt.Fprintf(&buf, "Subject: %s\r\n", cfg.Subject)
	buf.WriteString("MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: %s\r\n", cfg.ContentType)
	buf.WriteString("\r\n")
	buf.WriteString(cfg.Body)
	return buf.Bytes(), nil
}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func defaultSMTPSender(ctx context.Context, cfg Config, msg []byte) error {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	tlsCfg := &tls.Config{
		ServerName:         cfg.Host,
		InsecureSkipVerify: cfg.InsecureSkipVerify,
	}

	dialer := &net.Dialer{Timeout: cfg.Timeout}
	var (
		conn net.Conn
		err  error
	)
	if cfg.UseTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("dial %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("new smtp client: %w", err)
	}
	defer func() { _ = client.Close() }()

	if !cfg.UseTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		}
	}

	if cfg.Username != "" {
		auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}

	if err := client.Mail(cfg.From); err != nil {
		return fmt.Errorf("mail from: %w", err)
	}
	for _, rcpt := range cfg.AllRecipients() {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("rcpt to %q: %w", rcpt, err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("close body: %w", err)
	}

	return client.Quit()
}
