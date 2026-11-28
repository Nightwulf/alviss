// Alviss is a native desktop client for REST and RESTful APIs.
package main

import (
	"os"

	"nightwulf.org/alviss/bridge"
)

func main() {
	os.Exit(bridge.Run())
}
