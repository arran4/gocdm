//go:build !linux || nopam

package cli

func PinPAMStartupThread() {}

func lockPAMThread() (func(), error) {
	return func() {}, nil
}
