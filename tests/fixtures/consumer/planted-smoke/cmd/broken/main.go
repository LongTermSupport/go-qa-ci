// Command broken builds, and fails every run: the release smoke run must refuse it.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "broken")
	os.Exit(1)
}
