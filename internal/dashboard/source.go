package dashboard

import (
	"context"
	"io/fs"
	"time"
)

type Source struct {
	Files         fs.FS
	Now           func() time.Time
	Wait          func(context.Context) bool
	Disk          func(string) (uint64, uint64, error)
	Service       func(context.Context, string) (string, error)
	Account, Home string
	History       func(context.Context, string, int) []string
	Journal       func(context.Context, bool) []string
	Network       func(context.Context, bool) (string, string, error)
}
