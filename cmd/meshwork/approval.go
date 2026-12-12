package main

import (
	"bufio"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/cakesmith/meshwork/internal/signing"
)

// The approver signs a canonical document. The authority reconstructs it
// from its own checkpoint and clock, never trusting the returned preview.
type reviewRequest struct{ Run, Plan, Port, Preview string }
type signedReview struct {
	Issued    int64
	Signature []byte
}

func (r reviewRequest) message(issued int64) []byte {
	b, _ := json.Marshal(struct {
		Domain  string
		Request reviewRequest
		Issued  int64
	}{"meshwork.review.v1", r, issued})
	return b
}
func reviewFor(s *waitStore) (reviewRequest, error) {
	tok, ok := s.state.Marking.Tokens["/script/preview"]
	var preview string
	if !ok || tok.Type != "Text" || tok.Decode(&preview) != nil {
		return reviewRequest{}, fmt.Errorf("waiting preview required")
	}
	return reviewRequest{s.state.Run, s.state.Marking.PlanHash, "approval", preview}, nil
}

func approvalKey(path string) (crypto.PublicKey, string, error) {
	if path == "" {
		return nil, "", nil
	}
	data, e := readPEM(path, "PUBLIC KEY")
	if e != nil {
		return nil, "", e
	}
	key, e := x509.ParsePKIXPublicKey(data)
	return key, fmt.Sprintf("signed-v1:%x", sha256.Sum256(data)), e
}
func readPEM(path, kind string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(b)
	if block == nil || block.Type != kind || len(rest) != 0 {
		return nil, fmt.Errorf("expected one %s", kind)
	}
	return block.Bytes, nil
}
func verifyReview(store *waitStore, key crypto.PublicKey, path string, now time.Time) (string, error) {
	r, e := reviewFor(store)
	if e != nil {
		return "", e
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return "", e
	}
	var proof signedReview
	if json.Unmarshal(data, &proof) != nil || proof.Issued > now.Unix() || proof.Issued <= now.Add(-24*time.Hour).Unix() || !signing.Verify(key, r.message(proof.Issued), proof.Signature) {
		return "", fmt.Errorf("invalid or expired signed approval")
	}
	return store.state.Marking.Tokens["/script/preview"].Hash, nil
}
func writeNew(path string, data []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	return f.Close()
}
func runApproval(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: meshwork approval keygen|sign [flags]")
	}
	flags := flag.NewFlagSet("approval", flag.ContinueOnError)
	dir := flags.String("dir", "", "new signer directory")
	alg := flags.String("algorithm", "ml-dsa-65", "ml-dsa-65 or ed25519")
	private := flags.String("key", "", "reviewer private key")
	request := flags.String("request", "", "request JSON")
	dest := flags.String("out", "", "new proof file")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected approval arguments")
	}
	switch args[0] {
	case "keygen":
		if *dir == "" {
			return fmt.Errorf("keygen requires -dir")
		}
		key, e := signing.Generate(*alg)
		if e != nil {
			return e
		}
		priv, e := x509.MarshalPKCS8PrivateKey(key)
		if e != nil {
			return e
		}
		pub, e := x509.MarshalPKIXPublicKey(key.Public())
		if e != nil {
			return e
		}
		if e = os.Mkdir(*dir, 0700); e != nil {
			return e
		}
		if e = writeNew(filepath.Join(*dir, "private.pem"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv})); e != nil {
			return e
		}
		return writeNew(filepath.Join(*dir, "public.pem"), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
	case "sign":
		if *private == "" || *dest == "" || *request == "" {
			return fmt.Errorf("sign requires -key, -request and -out")
		}
		b, e := os.ReadFile(*request)
		if e != nil {
			return e
		}
		var r reviewRequest
		if json.Unmarshal(b, &r) != nil || r.Run == "" || r.Plan == "" || r.Port != "approval" {
			return fmt.Errorf("invalid request")
		}
		if _, e = fmt.Fprintf(out, "Run %q\nPlan %q\nPreview %q\nType yes to sign this approval\n", r.Run, r.Plan, r.Preview); e != nil {
			return e
		}
		line := bufio.NewScanner(in)
		if !line.Scan() || line.Text() != "yes" {
			return fmt.Errorf("approval declined")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		der, e := readPEM(*private, "PRIVATE KEY")
		if e != nil {
			return e
		}
		k, e := x509.ParsePKCS8PrivateKey(der)
		if e != nil {
			return e
		}
		key, ok := k.(crypto.Signer)
		if !ok {
			return fmt.Errorf("unsupported key")
		}
		issued := time.Now().Unix()
		sig, e := key.Sign(rand.Reader, r.message(issued), crypto.Hash(0))
		if e != nil {
			return e
		}
		if !signing.Verify(key.Public(), r.message(issued), sig) {
			return fmt.Errorf("unsupported signing algorithm")
		}
		data, e := json.Marshal(signedReview{issued, sig})
		if e != nil {
			return e
		}
		return writeNew(*dest, data)
	}
	return fmt.Errorf("unknown approval operation")
}
