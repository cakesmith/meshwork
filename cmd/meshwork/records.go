package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/cakesmith/meshwork/meshwork"
	"github.com/cakesmith/meshwork/plugins/remote"
	"github.com/cakesmith/meshwork/script"
	"io"
	"unicode/utf8"
)

// A line is one complete record, including every input to a join. Process
// records sequentially so a slow writer applies backpressure to the reader.
func streamRecords(ctx context.Context, plan script.Plan, r *meshwork.Runtime, newSession func() *script.Session, in io.Reader, out io.Writer, undo *compensation, log io.Writer) error {
	if closer, ok := in.(io.ReadCloser); ok {
		stop := context.AfterFunc(ctx, func() { _ = closer.Close() })
		defer stop()
	}
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), remote.MaxMessageBytes)
	enc := json.NewEncoder(out)
	for line := 1; scan.Scan(); line++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		inputs, err := decodeRecord(scan.Bytes(), plan.Boundary.Inputs)
		if err != nil {
			return fmt.Errorf("record %d: %w", line, err)
		}
		for n, v := range inputs {
			if err := r.Put("/script/"+n, v); err != nil {
				return err
			}
		}
		session := newSession()
		for !session.Complete() {
			advanced, err := session.Advance(ctx)
			if err != nil {
				return undo.rollback(ctx, fmt.Errorf("record %d: %w", line, err), log)
			}
			if !advanced {
				return undo.rollback(ctx, fmt.Errorf("record %d stalled", line), log)
			}
		}
		// Each completed record is independent of subsequent errors.
		undo.pending = nil
		result := map[string]json.RawMessage{}
		for n := range plan.Boundary.Outputs {
			tok, ok, err := r.Take("/script/" + n)
			if err != nil || !ok {
				return fmt.Errorf("record %d missing output %s", line, n)
			}
			result[n] = tok.Data
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return scan.Err()
}

func decodeRecord(data []byte, ports map[string]string) (map[string]meshwork.Token, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return nil, fmt.Errorf("expected JSON object")
	}
	tokens := map[string]meshwork.Token{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok || ports[name] == "" || tokens[name].Type != "" {
			return nil, fmt.Errorf("unknown or duplicate input %q", name)
		}
		raw, err := d.Token()
		v, ok := raw.(string)
		if err != nil || !ok {
			return nil, fmt.Errorf("expected string for %s", name)
		}
		tok, err := meshwork.NewToken(ports[name], v)
		if err != nil {
			return nil, err
		}
		tokens[name] = tok
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') {
		return nil, fmt.Errorf("incomplete record")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing input")
	}
	if len(tokens) != len(ports) {
		return nil, fmt.Errorf("record must contain all public inputs")
	}
	return tokens, nil
}
