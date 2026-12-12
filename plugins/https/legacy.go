//go:build !go1.24

package https

import "crypto/tls"

func hybridGroups() []tls.CurveID { return nil }
