package errs

import "fmt"

type Error struct {
	Code, Message string
	Status        int
}

func (e *Error) Error() string { return e.Message }
func Invalid(format string, args ...any) error {
	return &Error{Code: "invalid_input", Message: fmt.Sprintf(format, args...), Status: 422}
}
func NotFound() error {
	return &Error{Code: "not_found", Message: "任务不存在或已过期", Status: 404}
}
