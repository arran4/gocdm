//go:build windows

package auth

import (
	"context"
	"fmt"
	"io"
)

func readTerminalResponse(context.Context, int, PromptStyle, string, io.Writer) (string, error) {
	return "", fmt.Errorf("interactive PAM terminal input is unsupported on Windows")
}
