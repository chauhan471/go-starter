package mailer_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/mailer"
)

func TestParseEmailsCSV(t *testing.T) {
	t.Run("parses single-column CSV without header and deduplicates", func(t *testing.T) {
		csvData := "abc@abc.com\nxyz@abc.com\n\nABC@abc.com \n"
		emails, err := mailer.ParseEmailsCSV(strings.NewReader(csvData))
		require.NoError(t, err)
		assert.Equal(t, []string{"abc@abc.com", "xyz@abc.com"}, emails)
	})

	t.Run("parses multi-column CSV with email header", func(t *testing.T) {
		csvData := "name,email,role\nAlice,alice@example.com,admin\nBob,bob@example.com,user\n"
		emails, err := mailer.ParseEmailsCSV(strings.NewReader(csvData))
		require.NoError(t, err)
		assert.Equal(t, []string{"alice@example.com", "bob@example.com"}, emails)
	})

	t.Run("rejects invalid email addresses", func(t *testing.T) {
		csvData := "email\nvalid@example.com\nnot-an-email\n"
		_, err := mailer.ParseEmailsCSV(strings.NewReader(csvData))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not-an-email")
	})

	t.Run("rejects empty CSV", func(t *testing.T) {
		_, err := mailer.ParseEmailsCSV(strings.NewReader("email\n   \n"))
		require.Error(t, err)
	})
}

func TestSimulatedSender(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sender := mailer.NewSimulatedSender(1*time.Millisecond, log)

	t.Run("succeeds for normal domain", func(t *testing.T) {
		err := sender.Send(context.Background(), "user@example.com", "hello")
		require.NoError(t, err)
	})

	t.Run("fails deterministically for @fail.test", func(t *testing.T) {
		err := sender.Send(context.Background(), "bounce@fail.test", "hello")
		require.Error(t, err)
	})

	t.Run("respects cancelled context", func(t *testing.T) {
		slowSender := mailer.NewSimulatedSender(500*time.Millisecond, log)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := slowSender.Send(ctx, "user@example.com", "hello")
		require.ErrorIs(t, err, context.Canceled)
	})
}
