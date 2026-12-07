//go:build !linux || nopam

package cli

func lockPAMThread() (func(), error) {
	return func() {}, nil
}
