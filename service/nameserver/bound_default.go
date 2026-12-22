//go:build !android

package nameserver

import "github.com/miekg/dns"

func setBoundAddress(_ *dns.Server) {}
