package application

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrUnauthorized = errors.New("invalid or missing access token")
	ErrForbidden    = errors.New("insufficient permissions")
)

func accessDenied(err error) bool {
	return errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrForbidden)
}

type FieldError struct{ Field, Error string }

type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "invalid request" }

type DependencyError struct {
	Service string
	Err     error
}

func (e *DependencyError) Error() string { return fmt.Sprintf("%s: %v", e.Service, e.Err) }
func (e *DependencyError) Unwrap() error { return e.Err }
