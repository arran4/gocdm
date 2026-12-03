//go:build !windows

package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Raw input makes Ctrl-C/D/Escape explicit cancellation instead of process exit.
// Polling bounds cancellation latency without a blocked input goroutine. The
// caller's actual terminal state is restored on every return path.
func readTerminalResponse(ctx context.Context, fd int, style PromptStyle, label string, output io.Writer) (response string, result error) {
	if style != PromptVisible && style != PromptHidden {
		return "", fmt.Errorf("unsupported prompt style %d", style)
	}
	previous, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer func() {
		if err := term.Restore(fd, previous); err != nil {
			result = errors.Join(result, fmt.Errorf("restore authentication terminal: %w", err))
		}
	}()
	// Disable kernel echo before publishing a hidden prompt, so immediately
	// entered input cannot race terminal setup and appear on the screen.
	if _, err := io.WriteString(output, label); err != nil {
		return "", err
	}
	var contents []byte
	for {
		if err := ctx.Err(); err != nil {
			return "", errors.Join(ErrConversationCancelled, err)
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		ready, err := unix.Poll(poll, 100)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return "", err
		}
		if ready == 0 {
			continue
		}
		if poll[0].Revents&(unix.POLLERR|unix.POLLNVAL) != 0 {
			return "", fmt.Errorf("authentication terminal is unavailable")
		}
		if poll[0].Revents&unix.POLLIN == 0 {
			return "", errors.Join(ErrConversationCancelled, io.EOF)
		}
		var next [1]byte
		count, err := unix.Read(fd, next[:])
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return "", err
		}
		if count == 0 {
			return "", errors.Join(ErrConversationCancelled, io.EOF)
		}
		switch next[0] {
		case 3, 4, 27:
			return "", ErrConversationCancelled
		case '\r', '\n':
			return string(contents), nil
		case 8, 127:
			if len(contents) > 0 {
				_, width := utf8.DecodeLastRune(contents)
				contents = contents[:len(contents)-width]
				if style == PromptVisible {
					if _, err := io.WriteString(output, "\b \b"); err != nil {
						return "", err
					}
				}
			}
		case 21:
			if style == PromptVisible {
				for range string(contents) {
					if _, err := io.WriteString(output, "\b \b"); err != nil {
						return "", err
					}
				}
			}
			contents = nil
		default:
			if next[0] < 32 {
				continue
			}
			if len(contents) >= 4096 {
				return "", fmt.Errorf("authentication response exceeds 4096 bytes")
			}
			contents = append(contents, next[0])
			if style == PromptVisible {
				if _, err := output.Write(next[:]); err != nil {
					return "", err
				}
			}
		}
	}
}
