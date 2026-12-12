package main

import (
	"flag"
	"fmt"
	"github.com/cakesmith/meshwork/plugins/https"
	"io"
)

func runCert(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: meshwork cert init|issue|renew|inspect -dir DIR [options]")
	}
	f := flag.NewFlagSet("cert", flag.ContinueOnError)
	dir := f.String("dir", "", "identity or CA directory")
	ca := f.String("ca", "", "offline CA directory")
	role := f.String("role", "", "worker or authority")
	hosts := f.String("hosts", "127.0.0.1,localhost", "comma-separated IP or DNS names")
	alg := f.String("algorithm", "ml-dsa-65", "ml-dsa-65 or ed25519")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if *dir == "" || f.NArg() != 0 {
		return fmt.Errorf("expected -dir DIR")
	}
	switch args[0] {
	case "init":
		return https.InitCA(*dir, *alg)
	case "issue", "renew":
		if *ca == "" {
			return fmt.Errorf("expected -ca DIR")
		}
		return https.Issue(*ca, *dir, *role, *hosts, *alg, args[0] == "renew")
	case "inspect":
		info, e := https.Inspect(*dir)
		if e != nil {
			return e
		}
		_, e = fmt.Fprintln(out, info)
		return e
	}
	return fmt.Errorf("unknown cert command")
}
