// Package greet is the one package of the fixture consumer.
package greet

import (
	"fmt"
	"io"
)

// Hello is the greeting.
func Hello(name string) string {
	return "hello, " + name
}

// Run prints the greeting to w and returns the exit code of the command.
func Run(w io.Writer) int {
	if _, err := fmt.Fprintln(w, Hello("world")); err != nil {
		return 1
	}
	return 0
}
