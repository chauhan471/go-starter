package apperror

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// FieldError describes a validation failure on a specific request field.
type FieldError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// AppError represents a structured application error that maps cleanly to an HTTP response.
type AppError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
	Err     error  `json:"-"`
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s (%v)", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	return e.Err
}

// BadRequest builds a 400 Bad Request error.
func BadRequest(message string) *AppError {
	return &AppError{
		Status:  http.StatusBadRequest,
		Code:    "bad_request",
		Message: message,
	}
}

// Unauthorized builds a 401 Unauthorized error.
func Unauthorized(message string) *AppError {
	return &AppError{
		Status:  http.StatusUnauthorized,
		Code:    "unauthorized",
		Message: message,
	}
}

// Forbidden builds a 403 Forbidden error.
func Forbidden(message string) *AppError {
	return &AppError{
		Status:  http.StatusForbidden,
		Code:    "forbidden",
		Message: message,
	}
}

// NotFound builds a 404 Not Found error.
func NotFound(message string) *AppError {
	return &AppError{
		Status:  http.StatusNotFound,
		Code:    "not_found",
		Message: message,
	}
}

// Conflict builds a 409 Conflict error.
func Conflict(message string) *AppError {
	return &AppError{
		Status:  http.StatusConflict,
		Code:    "conflict",
		Message: message,
	}
}

// UnprocessableEntity builds a 422 Unprocessable Entity error.
func UnprocessableEntity(message string) *AppError {
	return &AppError{
		Status:  http.StatusUnprocessableEntity,
		Code:    "unprocessable_entity",
		Message: message,
	}
}

// ValidationFailed builds a 400 Bad Request error with field-level details.
func ValidationFailed(details []FieldError) *AppError {
	return &AppError{
		Status:  http.StatusBadRequest,
		Code:    "validation_error",
		Message: "request validation failed",
		Details: details,
	}
}

// ServiceUnavailable builds a 503 Service Unavailable error.
func ServiceUnavailable(message string, err error) *AppError {
	return &AppError{
		Status:  http.StatusServiceUnavailable,
		Code:    "service_unavailable",
		Message: message,
		Err:     err,
	}
}

// Internal builds a 500 Internal Server Error, wrapping err for server-side logging.
func Internal(message string, err error) *AppError {
	if message == "" {
		message = "internal server error"
	}
	return &AppError{
		Status:  http.StatusInternalServerError,
		Code:    "internal_error",
		Message: message,
		Err:     err,
	}
}

// FromError normalizes arbitrary errors (AppError, pgx, validation, JSON) into an *AppError.
func FromError(err error) *AppError {
	if err == nil {
		return nil
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return &AppError{
			Status:  http.StatusNotFound,
			Code:    "not_found",
			Message: "resource not found",
			Err:     err,
		}
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return mapPgError(pgErr)
	}

	var valErrs validator.ValidationErrors
	if errors.As(err, &valErrs) {
		return ValidationFailed(extractFieldErrors(valErrs))
	}

	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) || errors.Is(err, io.EOF) {
		return &AppError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_json",
			Message: "invalid JSON request body",
			Err:     err,
		}
	}

	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return &AppError{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    "payload_too_large",
			Message: "request body exceeds size limit",
			Err:     err,
		}
	}

	return Internal("internal server error", err)
}

func mapPgError(pgErr *pgconn.PgError) *AppError {
	switch pgErr.Code {
	case "23505": // unique_violation
		return &AppError{
			Status:  http.StatusConflict,
			Code:    "conflict",
			Message: "resource already exists",
			Err:     pgErr,
		}
	case "23503": // foreign_key_violation
		return &AppError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_reference",
			Message: "referenced resource does not exist",
			Err:     pgErr,
		}
	case "23502": // not_null_violation
		return &AppError{
			Status:  http.StatusBadRequest,
			Code:    "missing_field",
			Message: "missing required database field",
			Err:     pgErr,
		}
	case "23514": // check_violation
		return &AppError{
			Status:  http.StatusBadRequest,
			Code:    "constraint_violation",
			Message: "value violates data constraint",
			Err:     pgErr,
		}
	case "22P02": // invalid_text_representation
		return &AppError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_input",
			Message: "invalid input format",
			Err:     pgErr,
		}
	default:
		return Internal("database error", pgErr)
	}
}

func extractFieldErrors(errs validator.ValidationErrors) []FieldError {
	out := make([]FieldError, 0, len(errs))
	for _, fe := range errs {
		out = append(out, FieldError{
			Field:  toSnakeField(fe.Field()),
			Reason: formatValidationTag(fe),
		})
	}
	return out
}

func formatValidationTag(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "email":
		return "must be a valid email address"
	case "uuid", "uuid4":
		return "must be a valid UUID"
	case "min":
		return fmt.Sprintf("must have minimum length/value of %s", fe.Param())
	case "max":
		return fmt.Sprintf("must have maximum length/value of %s", fe.Param())
	case "gte":
		return fmt.Sprintf("must be greater than or equal to %s", fe.Param())
	case "lte":
		return fmt.Sprintf("must be less than or equal to %s", fe.Param())
	case "gt":
		return fmt.Sprintf("must be greater than %s", fe.Param())
	case "lt":
		return fmt.Sprintf("must be less than %s", fe.Param())
	case "oneof":
		return fmt.Sprintf("must be one of [%s]", fe.Param())
	case "url":
		return "must be a valid URL"
	default:
		if fe.Param() != "" {
			return fmt.Sprintf("failed %s=%s validation", fe.Tag(), fe.Param())
		}
		return fmt.Sprintf("failed %s validation", fe.Tag())
	}
}

func toSnakeField(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				prev := s[i-1]
				if prev >= 'a' && prev <= 'z' {
					b.WriteByte('_')
				}
			}
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
