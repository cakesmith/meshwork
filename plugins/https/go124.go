//go:build go1.24 && !go1.26

package https

import "crypto/tls"

func hybridGroups() []tls.CurveID { return []tls.CurveID{tls.X25519MLKEM768} }
