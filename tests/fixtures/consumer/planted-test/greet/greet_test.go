package greet_test

import (
	"testing"

	"example.com/consumer-fixture/greet"
)

// The planted defect: a test that fails.
func TestHello(t *testing.T) {
	if got := greet.Hello("world"); got != "goodbye, world" {
		t.Fatalf("got %q", got)
	}
}
