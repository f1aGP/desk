// Package domain defines errors shared by reading, memory and the agent.
package domain

import "errors"

var ErrMissing = errors.New("记录不存在")

// InvalidInput describes an input validation error safe to return to the client.
type InvalidInput string

func (e InvalidInput) Error() string { return string(e) }
