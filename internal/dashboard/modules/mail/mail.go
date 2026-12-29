package mail

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/arran4/gocdm/internal/dashboard"
)

func init() {
	dashboard.MustRegister("mail.local.v1", dashboard.Definition{Title: "Local mail", AccountOnly: true, Validate: dashboard.NoArgs, Read: collect}, "mail")
}

func collect(_ context.Context, s dashboard.Source, _ []string) []string {
	if s.Files == nil || s.Account == "" || strings.ContainsAny(s.Account, "/\\") {
		return nil
	}
	if strings.HasPrefix(s.Home, "/") {
		p := strings.TrimPrefix(path.Join(s.Home, "Maildir/new"), "/")
		if entries, e := fs.ReadDir(s.Files, p); e == nil {
			count := 0
			for _, f := range entries {
				if !f.IsDir() && !strings.HasPrefix(f.Name(), ".") {
					count++
				}
			}
			return []string{fmt.Sprintf("%d new (Maildir)", count)}
		}
	}
	for _, dir := range []string{"var/mail", "var/spool/mail"} {
		if info, e := fs.Stat(s.Files, path.Join(dir, s.Account)); e == nil && info.Mode().IsRegular() {
			if info.Size() > 0 {
				return []string{"Local mailbox has mail"}
			}
			return []string{"Local mailbox empty"}
		}
	}
	return nil
}
