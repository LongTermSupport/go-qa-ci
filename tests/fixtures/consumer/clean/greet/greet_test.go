package greet_test

import (
	"bytes"
	"errors"
	"testing"

	"example.com/consumer-fixture/greet"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestHello(t *testing.T) {
	if got := greet.Hello("world"); got != "hello, world" {
		t.Fatalf("got %q", got)
	}
}

func TestRunPrintsTheGreeting(t *testing.T) {
	var out bytes.Buffer
	if code := greet.Run(&out); code != 0 || out.String() != "hello, world\n" {
		t.Fatalf("code %d, output %q", code, out.String())
	}
}

func TestRunReportsAWriteFailure(t *testing.T) {
	if code := greet.Run(failingWriter{}); code != 1 {
		t.Fatalf("code %d", code)
	}
}
