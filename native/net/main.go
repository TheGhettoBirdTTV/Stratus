// Command net runs the transport for the Android app, which starts one for each identity.
package main

import (
	"os"
	"strata/net/transport"
)

func main() { transport.Run(os.Stdin, os.Stdout) }
