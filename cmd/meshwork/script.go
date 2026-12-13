package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cakesmith/meshwork/meshwork"
	"github.com/cakesmith/meshwork/plugins/command"
	"github.com/cakesmith/meshwork/plugins/https"
	"github.com/cakesmith/meshwork/plugins/remote"
	meshscript "github.com/cakesmith/meshwork/script"
)

const scriptWorkerTokenEnv = "MESHWORK_SCRIPT_WORKER_TOKEN"

type stringFlags []string

func (values *stringFlags) String() string { return strings.Join(*values, ",") }
func (values *stringFlags) Set(value string) error {
	*values = append(*values, value)
	return nil
}

func scriptCatalog() meshscript.Catalog {
	text := meshscript.Port{Name: "text", Type: "Text"}
	return meshscript.Catalog{
		"trim": {
			Inputs:  []meshscript.Port{text},
			Outputs: []meshscript.Port{{Name: "result", Type: "Text"}},
		},
		"copy": {
			Inputs: []meshscript.Port{text},
			Outputs: []meshscript.Port{
				{Name: "left", Type: "Text"},
				{Name: "right", Type: "Text"},
			},
		},
		"release": {
			Inputs: []meshscript.Port{
				text,
				{Name: "approval", Type: "Approval"},
			},
			Outputs: []meshscript.Port{{Name: "result", Type: "Text"}},
		},
		"verify": {
			Inputs: []meshscript.Port{
				{Name: "actual", Type: "Text"},
				{Name: "expected", Type: "Text"},
			},
			Outputs: []meshscript.Port{{Name: "approval", Type: "Approval"}},
		},
		"equal": {
			Inputs: []meshscript.Port{
				{Name: "left", Type: "Text"},
				{Name: "right", Type: "Text"},
			},
			Outputs: []meshscript.Port{{Name: "same", Type: "Bool"}},
		},
	}
}

func scriptImplementations() map[string]meshwork.Compute {
	return map[string]meshwork.Compute{
		"trim": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			var value string
			if err := input["text"].Decode(&value); err != nil {
				return nil, err
			}
			return scriptSingle("result", "Text", strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n")))
		},
		"copy": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			return map[string]meshwork.Token{
				"left":  input["text"],
				"right": input["text"],
			}, nil
		},
		"release": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			var approvedHash string
			if err := input["approval"].Decode(&approvedHash); err != nil {
				return nil, err
			}
			if approvedHash != input["text"].Hash {
				return nil, fmt.Errorf("approval belongs to different content")
			}
			return map[string]meshwork.Token{"result": input["text"]}, nil
		},
		"verify": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			if input["actual"].Hash != input["expected"].Hash {
				return nil, fmt.Errorf("actual text differs from expected text")
			}
			return scriptSingle("approval", "Approval", input["actual"].Hash)
		},
		"equal": func(_ context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
			return scriptSingle("same", "Bool", input["left"].Hash == input["right"].Hash)
		},
	}
}

func scriptSingle(port, typ string, value any) (map[string]meshwork.Token, error) {
	token, err := meshwork.NewToken(typ, value)
	if err != nil {
		return nil, err
	}
	return map[string]meshwork.Token{port: token}, nil
}

func scriptCommand(argv []string) meshwork.Compute {
	return func(ctx context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
		var value string
		if err := input["input"].Decode(&value); err != nil {
			return nil, err
		}
		command := exec.CommandContext(ctx, argv[0], argv[1:]...)
		command.Stdin = strings.NewReader(value)
		command.Stderr = os.Stderr
		data, err := command.Output()
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("command produced non-UTF-8 text")
		}
		return scriptSingle("output", "Text", string(data))
	}
}

func runScript(ctx context.Context, args []string, in io.Reader, out, log io.Writer) (runErr error) {
	flags := flag.NewFlagSet("script", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	undoFile := flags.String("compensate", "", "trusted JSON undo rules by step")
	var retries stringFlags
	flags.Var(&retries, "retry", "OPERATION=TOTAL_ATTEMPTS, safe-to-repeat operations only")
	stream := flags.Bool("stream", false, "read one complete JSON input object per line")
	approver := flags.String("approver", "", "public key required for a signed approval")
	proof := flags.String("proof", "", "signed response for a waiting review")
	stateDir := flags.String("state", "", "save or resume a wait in a private run directory")
	checkDesign := flags.Bool("check", false, "check for structurally disconnected workflows without executing")
	planOnly := flags.Bool("plan", false, "print the expanded graph without executing")
	trace := flags.Bool("trace", false, "print committed operations to stderr")
	tlsDir := flags.String("tls", "", "mutual TLS identity directory")
	remoteOperation := flags.String("remote", "", "execute every occurrence of OPERATION over HTTP")
	endpoint := flags.String("endpoint", "", "existing script-worker origin")
	listen := flags.String("authority-listen", "127.0.0.1:0", "authority input listen address")
	advertise := flags.String("authority-advertise", "", "authority origin reachable from the worker")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 0 {
		return fmt.Errorf("usage: meshwork script [options] FILE [name=value ...]")
	}
	catalog := scriptCatalog()
	if name := *remoteOperation; name != "" {
		if _, builtIn := catalog[name]; !builtIn {
			if !command.ValidName(name) || *tlsDir == "" || *endpoint == "" {
				return fmt.Errorf("named command exports require -tls and -endpoint")
			}
			catalog[name] = meshscript.Signature{Inputs: []meshscript.Port{{Name: "input", Type: "Text"}}, Outputs: []meshscript.Port{{Name: "output", Type: "Text"}}}
		}
	}
	compile := meshscript.CompileFile
	if *checkDesign {
		compile = meshscript.CheckFile
	}
	plan, err := compile(flags.Arg(0), catalog)
	if err != nil {
		return err
	}
	if *checkDesign && !*planOnly {
		if flags.NArg() != 1 {
			return fmt.Errorf("-check accepts a script file without input values")
		}
		return nil
	}
	policies, err := retryPolicies(plan, retries)
	if err != nil {
		return err
	}
	undo, err := loadCompensation(*undoFile, plan, policies)
	if err != nil {
		return err
	}
	implementations := scriptImplementations()
	for identity, argv := range plan.Commands {
		implementations[identity] = scriptCommand(argv)
	}
	deployment := remote.Deployment{
		DefaultExecutor: "local",
		Executors:       map[string]remote.Executor{"local": {Type: "native"}},
		Transitions:     map[string]string{},
	}
	if *tlsDir != "" && (*endpoint == "" || !strings.HasPrefix(*endpoint, "https://")) {
		return fmt.Errorf("-tls requires an explicit HTTPS -endpoint")
	}
	if strings.HasPrefix(*endpoint, "https://") && *tlsDir == "" {
		return fmt.Errorf("HTTPS worker requires -tls for mutual authentication and callbacks")
	}
	deployment.TLSDir = *tlsDir
	deployment.Authority.Listen = *listen
	deployment.Authority.Advertise = *advertise
	if *endpoint != "" && *remoteOperation == "" {
		return fmt.Errorf("--endpoint requires --remote")
	}
	if *remoteOperation != "" {
		for i := range plan.Graph.Transitions {
			transition := &plan.Graph.Transitions[i]
			if transition.Implementation != *remoteOperation {
				continue
			}
			deployment.Transitions[transition.Name] = "worker"
			transition.InputTransports = scriptHTTPPorts(transition.InputPorts)
			transition.OutputTransports = scriptHTTPPorts(transition.OutputPorts)
		}
		if len(deployment.Transitions) == 0 {
			return fmt.Errorf("script does not use operation %s", *remoteOperation)
		}
	}
	if *planOnly {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			meshscript.Plan
			Remote map[string]string `json:"remote,omitempty"`
		}{Plan: plan, Remote: deployment.Transitions})
	}

	initial, err := scriptArguments(flags.Args()[1:], plan.Boundary.Inputs)
	if err != nil {
		return err
	}
	key, policy, err := approvalKey(*approver)
	if err != nil {
		return err
	}
	if *proof != "" && key == nil {
		return fmt.Errorf("-proof requires -approver")
	}
	if key != nil {
		if *stateDir == "" || plan.Boundary.Inputs["approval"] != "Approval" || plan.Boundary.Outputs["preview"] != "Text" || *remoteOperation == "release" {
			return fmt.Errorf("signed review requires -state, public approval and preview, and local release")
		}
		if _, ok := initial["approval"]; ok {
			return fmt.Errorf("raw approval disabled")
		}
	}
	if *stream && (*stateDir != "" || len(initial) > 0) {
		return fmt.Errorf("-stream expects complete records on stdin, without -state or arguments")
	}
	if !*stream && *stateDir == "" && len(initial) == 0 && len(plan.Boundary.Inputs) == 1 {
		data, err := io.ReadAll(in)
		if err != nil {
			return err
		}
		for name := range plan.Boundary.Inputs {
			initial[name] = string(data)
		}
	}

	var worker *http.Server
	var workerListener net.Listener
	workerTokenEnv := scriptWorkerTokenEnv
	if *remoteOperation != "" {
		workerEndpoint := *endpoint
		if workerEndpoint == "" {
			workerEndpoint, worker, workerListener, workerTokenEnv, err = startTemporaryScriptWorker(
				*remoteOperation, implementations[*remoteOperation],
			)
			if err != nil {
				return err
			}
			defer func() {
				_ = worker.Close()
				_ = workerListener.Close()
				_ = os.Unsetenv(workerTokenEnv)
			}()
		}
		deployment.Executors["worker"] = remote.Executor{
			Type: "http-json", Endpoint: workerEndpoint, TokenEnv: workerTokenEnv,
		}
	}
	authority, err := remote.Prepare(ctx, plan.Graph, deployment, implementations)
	if err != nil {
		return err
	}
	defer authority.Close()
	runtime, err := authority.NewRuntime(meshwork.RealClock{})
	if err != nil {
		return err
	}
	put := func(name, value string) error {
		if !utf8.ValidString(value) {
			return fmt.Errorf("invalid UTF-8 for %s", name)
		}
		token, err := meshwork.NewToken(plan.Boundary.Inputs[name], value)
		if err != nil {
			return err
		}
		return runtime.Put("/script/"+name, token)
	}
	reader := bufio.NewReader(in)
	shown := map[string]bool{}
	newSession := func() *meshscript.Session {
		session := meshscript.NewSession(plan, runtime, func(transition meshwork.AtomicTransition) {
			undo.record(transition, runtime)
			if !*trace {
				return
			}
			where := "local"
			if deployment.Transitions[transition.Name] != "" {
				where = "http-json"
			}
			_, _ = fmt.Fprintf(log, "committed %s [%s]\n", transition.Implementation, where)
		})
		session.Retry = policies
		if *trace {
			session.OnRetry = func(name string, next int, delay time.Duration) {
				fmt.Fprintf(log, "retry %s attempt %d in %s\n", name, next, delay)
			}
		}
		return session
	}
	if *stream {
		return streamRecords(ctx, plan, runtime, newSession, in, out, undo, log)
	}
	session := newSession()
	var store *waitStore
	if *stateDir != "" {
		store, err = openWait(*stateDir, *endpoint+"|"+policy+undo.policy)
		if err != nil {
			return err
		}
		defer store.close()
		if *proof != "" && !store.resumed {
			return fmt.Errorf("proof needs an existing wait")
		}
		if store.resumed {
			if *proof != "" {
				hash, e := verifyReview(store, key, *proof, time.Now())
				if e != nil {
					return e
				}
				initial["approval"] = hash
			}
			prior, e := session.Restore(store.state.Marking)
			if e != nil {
				return e
			}
			for n := range prior {
				if _, ok := initial[n]; ok {
					return fmt.Errorf("input %s already supplied", n)
				}
			}
			for n := range plan.Boundary.Outputs {
				_, shown[n] = runtime.Token("/script/" + n)
			}
			for n, v := range initial {
				if err := put(n, v); err != nil {
					return err
				}
			}
			for n := range prior {
				initial[n] = ""
			}
			undo.pending = store.state.Pending
			if err := store.claim(); err != nil {
				return err
			}
		}
	}
	if store == nil || !store.resumed {
		for n, v := range initial {
			if err := put(n, v); err != nil {
				return err
			}
		}
	}
	// Once a resume is claimed, a terminal error compensates its
	// successful effects, including those from earlier saved waits.
	defer func() {
		if runErr != nil && len(undo.pending) > 0 {
			runErr = undo.rollback(ctx, runErr, log)
		}
	}()
	for !session.Complete() {
		progress, err := session.Advance(ctx)
		if err != nil {
			return err
		}
		if err := emitScriptOutputs(plan, runtime, shown, out); err != nil {
			return err
		}
		if progress {
			continue
		}
		name := nextScriptInput(plan.Boundary.Inputs, initial)
		if name == "" {
			return fmt.Errorf("script stalled with every public input supplied")
		}
		if store != nil {
			store.state.Pending = undo.pending
			if err := store.save(session); err != nil {
				return err
			}
			// A durable wait now owns these receipts even if printing fails.
			undo.pending = nil
			if key != nil && name == "approval" {
				req, e := reviewFor(store)
				if e != nil {
					return e
				}
				b, e := json.Marshal(req)
				if e != nil {
					return e
				}
				if e = os.WriteFile(filepath.Join(store.dir, "request.json"), b, 0600); e != nil {
					return e
				}
			}
			_, err := fmt.Fprintf(log, "waiting for %s in %s\n", name, *stateDir)
			return err
		}
		value, err := readScriptInput(name, plan.Boundary.Inputs[name], runtime, shown, reader, log)
		if err != nil {
			return err
		}
		initial[name] = value
		if err := put(name, value); err != nil {
			return err
		}
	}
	return emitScriptOutputs(plan, runtime, shown, out)
}

func scriptArguments(args []string, inputs map[string]string) (map[string]string, error) {
	values := map[string]string{}
	for _, argument := range args {
		name, value, ok := strings.Cut(argument, "=")
		if !ok || inputs[name] == "" {
			return nil, fmt.Errorf("expected a declared name=value input, got %q", argument)
		}
		if _, exists := values[name]; exists {
			return nil, fmt.Errorf("duplicate input %s", name)
		}
		values[name] = value
	}
	return values, nil
}

func emitScriptOutputs(plan meshscript.Plan, runtime *meshwork.Runtime, shown map[string]bool, out io.Writer) error {
	names := sortedScriptNames(plan.Boundary.Outputs)
	for _, name := range names {
		if shown[name] {
			continue
		}
		token, exists := runtime.Token("/script/" + name)
		if !exists {
			continue
		}
		shown[name] = true
		if len(plan.Boundary.Outputs) == 1 && token.Type == "Text" {
			var value string
			if err := token.Decode(&value); err != nil {
				return err
			}
			if _, err := io.WriteString(out, value); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(out, "%s = %s\n", name, token.Data); err != nil {
			return err
		}
	}
	return nil
}

func nextScriptInput(inputs map[string]string, supplied map[string]string) string {
	for _, name := range sortedScriptNames(inputs) {
		if _, ok := supplied[name]; !ok && inputs[name] == "Text" {
			return name
		}
	}
	for _, name := range sortedScriptNames(inputs) {
		if _, exists := supplied[name]; !exists {
			return name
		}
	}
	return ""
}

func readScriptInput(
	name, typ string,
	runtime *meshwork.Runtime,
	shown map[string]bool,
	reader *bufio.Reader,
	log io.Writer,
) (string, error) {
	preview, hasPreview := runtime.Token("/script/preview")
	approval := typ == "Approval" && hasPreview && shown["preview"]
	if approval {
		_, _ = fmt.Fprintf(log, "waiting for %s; type yes to accept preview %s\n", name, preview.Hash[:12])
	} else {
		_, _ = fmt.Fprintf(log, "waiting for %s (%s)\n", name, typ)
	}
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", fmt.Errorf("input ended while waiting for %s", name)
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if approval {
		if line != "yes" {
			return "", fmt.Errorf("preview declined")
		}
		return preview.Hash, nil
	}
	return line, nil
}

func sortedScriptNames(values map[string]string) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func scriptHTTPPorts(ports []string) map[string]string {
	result := map[string]string{}
	for _, port := range ports {
		result[port] = "http-json"
	}
	return result
}

func startTemporaryScriptWorker(
	operation string,
	implementation meshwork.Compute,
) (string, *http.Server, net.Listener, string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", nil, nil, "", err
	}
	secret := hex.EncodeToString(random[:])
	tokenEnv := "MESHWORK_SCRIPT_TEMP_" + strings.ToUpper(hex.EncodeToString(random[:6]))
	if err := os.Setenv(tokenEnv, secret); err != nil {
		return "", nil, nil, "", err
	}
	handler, err := remote.ExecutorHandler(map[string]meshwork.Compute{operation: implementation}, secret)
	if err != nil {
		_ = os.Unsetenv(tokenEnv)
		return "", nil, nil, "", err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = os.Unsetenv(tokenEnv)
		return "", nil, nil, "", err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	return "http://" + listener.Addr().String(), server, listener, tokenEnv, nil
}

func runScriptWorker(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("script-worker", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	listen := flags.String("listen", "127.0.0.1:8081", "worker listen address")
	tlsDir := flags.String("tls", "", "worker mutual TLS identity directory")
	origin := flags.String("authority-origin", "", "only accepted HTTPS callback origin")
	manifest := flags.String("exports", "", "operator-owned JSON command exports (mutual TLS required)")
	var operations stringFlags
	flags.Var(&operations, "operation", "educational built-in operation to export (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || (len(operations) == 0 && *manifest == "") {
		return fmt.Errorf("usage: meshwork script-worker --operation NAME [--operation NAME ...] [--listen HOST:PORT]")
	}
	available := scriptImplementations()
	exports := map[string]meshwork.Compute{}
	if *manifest != "" {
		if *tlsDir == "" || *origin == "" {
			return fmt.Errorf("command exports require -tls and -authority-origin")
		}
		named, e := command.Load(*manifest)
		if e != nil {
			return e
		}
		for name, fn := range named {
			if available[name] != nil {
				return fmt.Errorf("export shadows built-in %s", name)
			}
			exports[name] = fn
		}
	}
	for _, operation := range operations {
		implementation := available[operation]
		if implementation == nil {
			return fmt.Errorf("unknown educational operation %s", operation)
		}
		exports[operation] = implementation
	}
	var handler http.Handler
	var profile *https.Profile
	var err error
	if *tlsDir != "" {
		profile, err = https.Open(*tlsDir, https.Worker)
		if err != nil {
			return err
		}
		handler, err = remote.SecureExecutorHandler(exports, os.Getenv(scriptWorkerTokenEnv), profile, *origin)
	} else {
		if *origin != "" {
			return fmt.Errorf("-authority-origin requires -tls")
		}
		handler, err = remote.ExecutorHandler(exports, os.Getenv(scriptWorkerTokenEnv))
	}
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	if profile != nil {
		server.TLSConfig = profile.Server
		err = server.ServeTLS(ln, "", "")
	} else {
		err = server.Serve(ln)
	}
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func retryPolicies(plan meshscript.Plan, settings []string) (map[string]meshscript.RetryPolicy, error) {
	policies := map[string]meshscript.RetryPolicy{}
	for _, raw := range settings {
		op, count, ok := strings.Cut(raw, "=")
		n, err := strconv.Atoi(count)
		if !ok || err != nil || n < 2 || n > 10 {
			return nil, fmt.Errorf("expected -retry OPERATION=2..10")
		}
		matched := false
		for _, t := range plan.Graph.Transitions {
			if op != t.Name && op != t.Implementation {
				continue
			}
			if t.Implementation == "verify" || t.Implementation == "release" {
				return nil, fmt.Errorf("approval decisions cannot be retried")
			}
			if _, exists := policies[t.Name]; exists {
				return nil, fmt.Errorf("duplicate retry policy for %s", t.Name)
			}
			policies[t.Name] = meshscript.RetryPolicy{Attempts: n, InitialDelay: 100 * time.Millisecond, Retryable: func(error) bool { return true }}
			matched = true
		}
		if !matched {
			return nil, fmt.Errorf("unknown retry target %s", op)
		}
	}
	return policies, nil
}
