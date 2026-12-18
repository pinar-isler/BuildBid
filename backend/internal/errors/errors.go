package errors

import (
	"net/http"

	"buildbid/backend/internal/messages"
	"github.com/gofiber/fiber/v2"
)

// Fixed API error codes.
const (
	CodeValidationFailed      = "VALIDATION_FAILED"
	CodeAuthInvalidCreds      = "AUTH_INVALID_CREDENTIALS"
	CodeAuthUnauthorized      = "AUTH_UNAUTHORIZED"
	CodeAuthForbidden         = "AUTH_FORBIDDEN"
	CodeEmailNotVerified      = "EMAIL_NOT_VERIFIED"
	CodeNotFound              = "NOT_FOUND"
	CodeConflict              = "CONFLICT"
	CodeFileTooLarge          = "FILE_TOO_LARGE"
	CodeFileTypeNotAllowed    = "FILE_TYPE_NOT_ALLOWED"
	CodeFileCorrupt           = "FILE_CORRUPT"
	CodeExtractionFailed      = "EXTRACTION_FAILED"
	CodeExtractionNeedsRev    = "EXTRACTION_NEEDS_REVIEW"
	CodeExtractionUnavailable = "EXTRACTION_UNAVAILABLE"
	CodeTenderNotOpen         = "TENDER_NOT_OPEN"
	CodeDeadlinePassed        = "DEADLINE_PASSED"
	CodeInvalidTransition     = "INVALID_STATE_TRANSITION"
	CodeReviewIncomplete      = "REVIEW_INCOMPLETE"
	CodeRateLimited           = "RATE_LIMITED"
	CodeInternalError         = "INTERNAL_ERROR"
)

// FieldDetail describes a field-level validation or domain issue.
type FieldDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ErrorBody is the serialized error payload inside the error envelope.
type ErrorBody struct {
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	Details   []FieldDetail `json:"details,omitempty"`
	RequestID string        `json:"request_id"`
}

// ErrorEnvelope wraps ErrorBody at the top level of error responses.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// SuccessEnvelope is the standard response format for successful requests.
type SuccessEnvelope struct {
	Data    any    `json:"data"`
	Message string `json:"message"`
	Meta    any    `json:"meta,omitempty"`
}

// AppError represents a structured domain or transport error.
type AppError struct {
	Status  int
	Code    string
	Message string
	Details []FieldDetail
	Err     error
}

// Error implements the error interface.
func (e *AppError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap returns the wrapped underlying error if present.
func (e *AppError) Unwrap() error {
	return e.Err
}

// New creates an AppError with the given HTTP status, code, and message.
func New(status int, code, message string) *AppError {
	return &AppError{
		Status:  status,
		Code:    code,
		Message: message,
	}
}

// WithDetails attaches field-level details to an AppError.
func (e *AppError) WithDetails(details ...FieldDetail) *AppError {
	e.Details = append(e.Details, details...)
	return e
}

// Wrap attaches an underlying error for internal logging without exposing raw details to clients.
func (e *AppError) Wrap(err error) *AppError {
	e.Err = err
	return e
}

// BadRequest returns a 400 VALIDATION_FAILED error.
func BadRequest(message string, details ...FieldDetail) *AppError {
	if message == "" {
		message = messages.ErrValidationFailed
	}
	return New(http.StatusBadRequest, CodeValidationFailed, message).WithDetails(details...)
}

// NotFound returns a 404 NOT_FOUND error.
func NotFound(message string) *AppError {
	if message == "" {
		message = messages.ErrInternal
	}
	return New(http.StatusNotFound, CodeNotFound, message)
}

// Conflict returns a 409 CONFLICT error.
func Conflict(message string) *AppError {
	return New(http.StatusConflict, CodeConflict, message)
}

// Internal returns a 500 INTERNAL_ERROR error wrapping the underlying error.
func Internal(message string, err error) *AppError {
	if message == "" {
		message = messages.ErrInternal
	}
	return New(http.StatusInternalServerError, CodeInternalError, message).Wrap(err)
}

// WriteSuccess writes a standard { data, message } JSON response.
func WriteSuccess(c *fiber.Ctx, status int, data any, message string) error {
	return c.Status(status).JSON(SuccessEnvelope{
		Data:    data,
		Message: message,
	})
}

// WriteList writes a standard { data, message, meta } JSON response.
func WriteList(c *fiber.Ctx, status int, data any, meta any, message string) error {
	return c.Status(status).JSON(SuccessEnvelope{
		Data:    data,
		Message: message,
		Meta:    meta,
	})
}
