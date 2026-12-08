//go:build !linux

package cli

import "fmt"

func verifyLoginVT(Streams, string) error {
	return fmt.Errorf("direct Linux virtual terminal ownership is unavailable on this platform")
}
