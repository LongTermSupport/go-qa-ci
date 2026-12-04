// Command hello prints the greeting.
package main

import (
	"os"

	"example.com/consumer-fixture/greet"
)

func main() {
	os.Exit(greet.Run(os.Stdout))
}
