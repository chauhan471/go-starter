package mailer

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"go-starter/internal/apperror"
)

// Sender delivers a single email message.
type Sender interface {
	Send(ctx context.Context, to, message string) error
}

// SimulatedSender mimics email delivery with a configurable delay.
// Addresses ending in "@fail.test" fail deterministically for testing failure states.
type SimulatedSender struct {
	delay time.Duration
	log   *slog.Logger
}

// NewSimulatedSender creates a SimulatedSender with the given per-email delay.
func NewSimulatedSender(delay time.Duration, log *slog.Logger) *SimulatedSender {
	return &SimulatedSender{
		delay: delay,
		log:   log,
	}
}

// Send simulates sending an email to the recipient.
func (s *SimulatedSender) Send(ctx context.Context, to, message string) error {
	if s.delay > 0 {
		timer := time.NewTimer(s.delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(to)), "@fail.test") {
		return errors.New("simulated delivery failure")
	}

	if s.log != nil {
		s.log.Debug("simulated email sent",
			slog.String("to", to),
			slog.Int("message_bytes", len(message)),
		)
	}
	return nil
}

// ParseEmailsCSV parses a CSV stream and extracts a deduplicated slice of valid email addresses.
// It supports single-column lists and multi-column CSVs with an "email" header column.
func ParseEmailsCSV(r io.Reader) ([]string, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	records, err := reader.ReadAll()
	if err != nil {
		return nil, apperror.BadRequest("invalid CSV file format")
	}

	if len(records) == 0 {
		return nil, apperror.BadRequest("CSV file is empty")
	}

	emailCol := 0
	startRow := 0

	// Detect optional header row (e.g. "email", "emails", "email_address").
	firstRow := records[0]
	for idx, col := range firstRow {
		normalized := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(col, "\ufeff")))
		if normalized == "email" || normalized == "emails" || normalized == "email_address" {
			emailCol = idx
			startRow = 1
			break
		}
	}

	seen := make(map[string]struct{}, len(records))
	emails := make([]string, 0, len(records))
	var invalid []string

	for i := startRow; i < len(records); i++ {
		row := records[i]
		if len(row) <= emailCol {
			continue
		}

		raw := strings.TrimSpace(strings.TrimPrefix(row[emailCol], "\ufeff"))
		if raw == "" {
			continue
		}

		if !isValidEmail(raw) {
			invalid = append(invalid, fmt.Sprintf("row %d (%q)", i+1, raw))
			continue
		}

		lower := strings.ToLower(raw)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		emails = append(emails, lower)
	}

	if len(invalid) > 0 {
		return nil, apperror.BadRequest(fmt.Sprintf("invalid email address(es) in CSV: %s", strings.Join(invalid, ", ")))
	}

	if len(emails) == 0 {
		return nil, apperror.BadRequest("CSV file contains no email addresses")
	}

	return emails, nil
}

func isValidEmail(raw string) bool {
	if strings.ContainsAny(raw, " \t\r\n<>") {
		return false
	}
	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Address != raw {
		return false
	}
	at := strings.LastIndexByte(raw, '@')
	if at <= 0 || at >= len(raw)-1 {
		return false
	}
	domain := raw[at+1:]
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}
