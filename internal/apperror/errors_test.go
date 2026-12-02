package apperror_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/apperror"
)

func TestFromError(t *testing.T) {
	t.Run("nil error returns nil", func(t *testing.T) {
		assert.Nil(t, apperror.FromError(nil))
	})

	t.Run("AppError passes through", func(t *testing.T) {
		orig := apperror.NotFound("item not found")
		got := apperror.FromError(orig)
		assert.Equal(t, orig, got)
	})

	t.Run("pgx.ErrNoRows maps to 404", func(t *testing.T) {
		got := apperror.FromError(pgx.ErrNoRows)
		assert.Equal(t, http.StatusNotFound, got.Status)
		assert.Equal(t, "not_found", got.Code)
	})

	t.Run("pgconn unique violation maps to 409", func(t *testing.T) {
		got := apperror.FromError(&pgconn.PgError{Code: "23505"})
		assert.Equal(t, http.StatusConflict, got.Status)
		assert.Equal(t, "conflict", got.Code)
	})

	t.Run("pgconn foreign key violation maps to 400", func(t *testing.T) {
		got := apperror.FromError(&pgconn.PgError{Code: "23503"})
		assert.Equal(t, http.StatusBadRequest, got.Status)
		assert.Equal(t, "invalid_reference", got.Code)
	})

	t.Run("validator errors map to 400 with field details", func(t *testing.T) {
		type payload struct {
			FullName string `validate:"required,min=3"`
			Email    string `validate:"required,email"`
		}

		v := validator.New()
		err := v.Struct(payload{FullName: "ab", Email: "bad-email"})
		require.Error(t, err)

		got := apperror.FromError(err)
		assert.Equal(t, http.StatusBadRequest, got.Status)
		assert.Equal(t, "validation_error", got.Code)

		details, ok := got.Details.([]apperror.FieldError)
		require.True(t, ok)
		require.Len(t, details, 2)
		assert.Equal(t, "full_name", details[0].Field)
		assert.Equal(t, "email", details[1].Field)
	})

	t.Run("json syntax error maps to 400", func(t *testing.T) {
		var dst map[string]any
		err := json.Unmarshal([]byte(`{"bad": `), &dst)
		require.Error(t, err)

		got := apperror.FromError(err)
		assert.Equal(t, http.StatusBadRequest, got.Status)
		assert.Equal(t, "invalid_json", got.Code)
	})

	t.Run("unknown error maps to 500 without leaking message", func(t *testing.T) {
		got := apperror.FromError(errors.New("sensitive sql connection failure"))
		assert.Equal(t, http.StatusInternalServerError, got.Status)
		assert.Equal(t, "internal_error", got.Code)
		assert.Equal(t, "internal server error", got.Message)
	})
}
