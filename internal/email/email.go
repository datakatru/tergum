package email

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net/smtp"
	"strings"
	"time"

	"tergum/internal/config"
)

// Sender отправляет email сообщения.
type Sender struct {
	cfg config.EmailConfig
}

// NewSender создаёт новый экземпляр Sender.
func NewSender(cfg config.EmailConfig) *Sender {
	return &Sender{cfg: cfg}
}

// encodeHeader кодирует заголовок с не-ASCII символами по RFC 2047.
func encodeHeader(value string) string {
	// Проверяем, есть ли не-ASCII символы
	hasNonASCII := false
	for _, r := range value {
		if r > 127 {
			hasNonASCII = true
			break
		}
	}

	if !hasNonASCII {
		return value
	}

	// Кодируем заголовок в формате =?UTF-8?Q?...?=
	encoded := mime.QEncoding.Encode("UTF-8", value)
	return encoded
}

// buildMessage формирует сырое сообщение (заголовки + тело) в детерминированном
// порядке заголовков.
func (s *Sender) buildMessage(subject, body string, html bool) string {
	contentType := "text/plain; charset=UTF-8"
	if html {
		contentType = "text/html; charset=UTF-8"
	}

	headers := []struct{ key, value string }{
		{"From", s.cfg.From},
		{"To", strings.Join(s.cfg.To, ", ")},
		{"Subject", encodeHeader(subject)},
		{"MIME-Version", "1.0"},
		{"Content-Type", contentType},
	}

	var sb strings.Builder
	for _, h := range headers {
		fmt.Fprintf(&sb, "%s: %s\r\n", h.key, h.value)
	}
	sb.WriteString("\r\n")
	sb.WriteString(body)

	return sb.String()
}

// deliver отправляет уже сформированное сообщение через готовый SMTP-клиент
// (общая часть для STARTTLS и прямого TLS соединения).
func deliver(client *smtp.Client, auth smtp.Auth, from string, to []string, message string) error {
	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("ошибка аутентификации: %w", err)
		}
	}

	if err := client.Mail(from); err != nil {
		return fmt.Errorf("ошибка установки отправителя: %w", err)
	}

	for _, rcpt := range to {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("ошибка установки получателя %s: %w", rcpt, err)
		}
	}

	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("ошибка получения writer: %w", err)
	}

	if _, err := writer.Write([]byte(message)); err != nil {
		return fmt.Errorf("ошибка записи сообщения: %w", err)
	}

	if err := writer.Close(); err != nil {
		return fmt.Errorf("ошибка закрытия writer: %w", err)
	}

	return client.Quit()
}

// Send отправляет отчёт на указанные email адреса.
func (s *Sender) Send(subject, body string, html bool) error {
	smtpCfg := s.cfg.SMTP
	addr := fmt.Sprintf("%s:%d", smtpCfg.Host, smtpCfg.Port)
	message := s.buildMessage(subject, body, html)

	var auth smtp.Auth
	if smtpCfg.Username != "" && smtpCfg.Password != "" {
		auth = smtp.PlainAuth("", smtpCfg.Username, smtpCfg.Password, smtpCfg.Host)
	}

	if !smtpCfg.TLS {
		return smtp.SendMail(addr, auth, s.cfg.From, s.cfg.To, []byte(message))
	}

	// Для порта 587 используется STARTTLS, для остальных (напр. 465) - прямое TLS.
	if smtpCfg.Port == 587 {
		client, err := smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("ошибка подключения к SMTP серверу: %w", err)
		}
		defer client.Close()

		tlsConfig := &tls.Config{ServerName: smtpCfg.Host}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("ошибка выполнения STARTTLS: %w", err)
		}

		return deliver(client, auth, s.cfg.From, s.cfg.To, message)
	}

	tlsConfig := &tls.Config{ServerName: smtpCfg.Host}
	conn, err := tls.Dial("tcp", addr, tlsConfig)
	if err != nil {
		return fmt.Errorf("ошибка подключения к SMTP серверу: %w", err)
	}
	defer conn.Close()

	client, err := smtp.NewClient(conn, smtpCfg.Host)
	if err != nil {
		return fmt.Errorf("ошибка создания SMTP клиента: %w", err)
	}
	defer client.Close()

	return deliver(client, auth, s.cfg.From, s.cfg.To, message)
}

// SendReport отправляет HTML-отчёт на адреса, указанные в cfg, с ограничением
// по времени. При timeout <= 0 отправка выполняется без ограничения.
func SendReport(cfg config.EmailConfig, timeout time.Duration, subject, body string) error {
	send := NewSender(cfg).Send
	sendHTML := func() error { return send(subject, body, true) }

	if timeout <= 0 {
		return sendHTML()
	}

	done := make(chan error, 1)
	go func() { done <- sendHTML() }()

	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return context.DeadlineExceeded
	}
}
