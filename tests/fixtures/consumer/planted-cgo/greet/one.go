package greet

/*
static int one(void) { return 1; }
*/
import "C"

// One needs cgo: the planted defect is that the program calls it, so a build without cgo fails.
func One() int { return int(C.one()) }
