package greet_test

import (
	"testing"

	"example.com/consumer-fixture/greet"
)

func TestHello(t *testing.T) {
	if got := greet.Hello("world"); got != "hello, world" {
		t.Fatalf("got %q", got)
	}
}
