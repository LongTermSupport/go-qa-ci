// Command hello prints the greeting.
package main

import (
	"fmt"
	"os"

	"example.com/consumer-fixture/greet"
)

func main() {
	if _, err := fmt.Fprintln(os.Stdout, greet.Hello("world")); err != nil {
		os.Exit(1)
	}
}
