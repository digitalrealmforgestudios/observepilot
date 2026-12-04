// Package response maps domain errors and results to HTTP responses.
package response

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/domain"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// Status maps a domain error to an HTTP status code and error code.
func Status(err error) (int, string) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest, "invalid_request"
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrExpired):
		return http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, "conflict"
	case errors.Is(err, domain.ErrQuota):
		return http.StatusTooManyRequests, "quota_exceeded"
	case errors.Is(err, domain.ErrUnavailable):
		return http.StatusServiceUnavailable, "unavailable"
	}
	var he *echo.HTTPError
	if errors.As(err, &he) {
		return he.Code, http.StatusText(he.Code)
	}
	return http.StatusInternalServerError, "internal_error"
}

// Error writes an error body. Internal errors are not leaked to clients.
func Error(c echo.Context, err error) error {
	code, kind := Status(err)
	msg := err.Error()
	if code == http.StatusInternalServerError {
		msg = "internal server error"
	}
	var he *echo.HTTPError
	if errors.As(err, &he) {
		if m, ok := he.Message.(string); ok {
			msg = m
		}
	}
	return c.JSON(code, contract.ErrorResponse{Error: kind, Message: msg, RequestID: c.Response().Header().Get(echo.HeaderXRequestID)})
}

// OK writes a 200 JSON response or maps the error.
func OK(c echo.Context, v any, err error) error {
	if err != nil {
		return Error(c, err)
	}
	return c.JSON(http.StatusOK, v)
}

// Created writes a 201 JSON response or maps the error.
func Created(c echo.Context, v any, err error) error {
	if err != nil {
		return Error(c, err)
	}
	return c.JSON(http.StatusCreated, v)
}

// NoContent writes 204 or maps the error.
func NoContent(c echo.Context, err error) error {
	if err != nil {
		return Error(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
