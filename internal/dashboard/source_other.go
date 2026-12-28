//go:build !linux

package dashboard

import "time"

func HostSource() Source { return Source{Now: time.Now} }
