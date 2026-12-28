package services

import (
	"crypto/tls"
	"fmt"
	"log"
	"net/smtp"

	"area-social-fighiera/internal/config"
)

// SendEmail sends a mail using standard SMTP config. If config is missing, it logs the email to the console.
func SendEmail(cfg *config.Config, to string, subject string, body string) error {
	// If SMTP is not configured, simulate it and log to console
	if cfg.SMTPHost == "" || cfg.SMTPUser == "" {
		log.Printf("📧 [SIMULADOR DE EMAIL] Destinatario: %s\nAsunto: %s\nContenido: %s\n-------------------------------------", to, subject, body)
		return nil
	}

	sender := cfg.SMTPSender
	if sender == "" {
		sender = cfg.SMTPUser
	}

	// Prepare email headers
	headers := make(map[string]string)
	headers["From"] = sender
	headers["To"] = to
	headers["Subject"] = subject
	headers["MIME-Version"] = "1.0"
	headers["Content-Type"] = `text/html; charset="UTF-8"`

	// Join headers and body
	message := ""
	for k, v := range headers {
		message += fmt.Sprintf("%s: %s\r\n", k, v)
	}
	message += "\r\n" + body

	auth := smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPHost)

	addr := fmt.Sprintf("%s:%s", cfg.SMTPHost, cfg.SMTPPort)

	// Send using TLS config if using common ports like 465, or STARTTLS for 587
	if cfg.SMTPPort == "465" {
		tlsconfig := &tls.Config{
			InsecureSkipVerify: true,
			ServerName:         cfg.SMTPHost,
		}

		conn, err := tls.Dial("tcp", addr, tlsconfig)
		if err != nil {
			return fmt.Errorf("error al conectar vía TLS a SMTP: %w", err)
		}
		defer conn.Close()

		c, err := smtp.NewClient(conn, cfg.SMTPHost)
		if err != nil {
			return fmt.Errorf("error al instanciar cliente SMTP TLS: %w", err)
		}
		defer c.Close()

		if err = c.Auth(auth); err != nil {
			return fmt.Errorf("error de autenticación SMTP TLS: %w", err)
		}

		if err = c.Mail(sender); err != nil {
			return fmt.Errorf("error SMTP MAIL: %w", err)
		}

		if err = c.Rcpt(to); err != nil {
			return fmt.Errorf("error SMTP RCPT: %w", err)
		}

		w, err := c.Data()
		if err != nil {
			return fmt.Errorf("error SMTP DATA: %w", err)
		}

		_, err = w.Write([]byte(message))
		if err != nil {
			return fmt.Errorf("error escribiendo mensaje SMTP: %w", err)
		}

		err = w.Close()
		if err != nil {
			return fmt.Errorf("error al cerrar flujo SMTP: %w", err)
		}

		c.Quit()
	} else {
		// Use standard smtp.SendMail for port 587 (uses STARTTLS automatically)
		err := smtp.SendMail(addr, auth, sender, []string{to}, []byte(message))
		if err != nil {
			return fmt.Errorf("error enviando correo SMTP standard (587): %w", err)
		}
	}

	log.Printf("✅ Correo enviado con éxito a %s. Asunto: %s", to, subject)
	return nil
}
