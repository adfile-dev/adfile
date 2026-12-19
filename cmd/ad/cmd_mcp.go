package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gobwas/cli"
	"github.com/lmittmann/tint"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"adfile.dev/adfile"
	"adfile.dev/adfile/internal/color"
	"adfile.dev/adfile/internal/diff"
	"adfile.dev/adfile/internal/flagvars"
	"adfile.dev/adfile/internal/git"
)

type mcpCommand struct {
	config *config

	// projects are the directories of the projects that are served,
	// each a path or a pattern of paths.
	//
	// Zero means the project the command works in.
	projects []string

	// listen is the address the agents are answered at over HTTP, empty
	// for standard input and output, and token what they are to send
	// there.
	listen string
	token  string

	// allowApply lets the agents that are served change the accounts.
	allowApply bool

	// logLevel is the lowest level of logs that are printed. The HTTP
	// requests are logged at debug.
	//
	// Zero means info.
	logLevel slog.Level
}

// defineProjectsFlag defines the flag that names the directories of the
// projects a command serves.
func defineProjectsFlag(p *[]string, fs *flag.FlagSet) {
	conv := func(s string) (string, error) {
		return s, nil
	}
	fs.Var(flagvars.SliceVar(p, conv),
		"projects",
		"`directories` of the projects to serve, with commas between,"+
			" each a path or a pattern of paths, as 'clients/*', which"+
			" is read here. The project of the current directory,"+
			" unless given",
	)
}

func defineLevelFlag(p *slog.Level, fs *flag.FlagSet) {
	fs.Var((*levelFlag)(p),
		"log-level",
		"lowest `level` of logs to print on stderr: debug, info, warn or"+
			" error; off prints none",
	)
}

// newLogger returns the logger of a command that serves agents, on
// standard error: in colour where a person reads it, on a terminal that
// wants colour, and plain where it is kept.
func newLogger(cfg *config, level slog.Level) *slog.Logger {
	return slog.New(tint.NewHandler(cfg.stderr, &tint.Options{
		Level:      level,
		TimeFormat: time.TimeOnly,
		NoColor:    !isTerminal(cfg.stderr) || !colorEnabled(),
	}))
}

// levelFlag is --log-level: a slog level, or off, above every level.
type levelFlag slog.Level

// levelOff is above every slog level, so nothing is logged.
const levelOff = levelFlag(slog.LevelError + 8)

// String implements [flag.Value].
func (l *levelFlag) String() string {
	if *l >= levelOff {
		return "off"
	}
	return strings.ToLower(slog.Level(*l).String())
}

// Set implements [flag.Value].
func (l *levelFlag) Set(s string) error {
	switch strings.ToLower(s) {
	case "debug":
		*l = levelFlag(slog.LevelDebug)
	case "info":
		*l = levelFlag(slog.LevelInfo)
	case "warn":
		*l = levelFlag(slog.LevelWarn)
	case "error":
		*l = levelFlag(slog.LevelError)
	case "off":
		*l = levelOff
	default:
		return fmt.Errorf(
			"unexpected log level: %q",
			s,
		)
	}
	return nil
}

func (c *mcpCommand) Summary() string {
	return "Serve the configuration to an agent over MCP"
}

func (c *mcpCommand) Synopsis() string {
	return "[<options>]"
}

func (c *mcpCommand) Description() string {
	return description("cmd_mcp.txt")
}

func (c *mcpCommand) DefineFlags(fs *flag.FlagSet) {
	defineProjectsFlag(&c.projects, fs)
	fs.StringVar(&c.listen,
		"listen", "",
		"`address` of this machine to answer agents at over HTTP, as"+
			" 127.0.0.1:7777; standard input and output unless given",
	)
	fs.BoolVar(&c.allowApply,
		"allow-apply", false,
		"let the agent apply a plan to the accounts, which it then does"+
			" without this command asking anybody; without the option"+
			" it changes no account",
	)
	defineLevelFlag(&c.logLevel, fs)
	fs.StringVar(&c.token,
		"mcp-token", "",
		"token the agents send with --listen; one is made for the run"+
			" unless given",
	)
}

func (c *mcpCommand) Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return cli.Exitf(2,
			"unexpected argument %q: pass --projects",
			args[0],
		)
	}
	files, err := c.config.servedFiles(c.projects)
	if err != nil {
		return err
	}
	// Where an agent started the command, whoever is at the terminal is
	// not who writes to standard input, and a question there would be in
	// the middle of what the agent shows. A person who runs it by hand has
	// the terminal for standard input, and is asked as by any command.
	// With an address to listen on, standard input is nobody's, and the
	// person who started the command is at the terminal.
	cfg := *c.config
	if c.listen == "" && !isTerminal(cfg.stdin) {
		cfg.term = nil
	}
	var ln net.Listener
	if c.listen != "" {
		var err error
		ln, err = listenLocal(c.listen)
		if err != nil {
			return err
		}
		defer ln.Close()
	}
	// What is asked is logged on standard error, which is nobody's
	// stream: the protocol leaves it to the server for this.
	served, err := newServed(ctx, &cfg, files, newLogger(&cfg, c.logLevel))
	if err != nil {
		return err
	}
	for _, t := range served.projects {
		// The settings are open, and no tool asks a person anything.
		t.config.term = nil
		t.mayApply = func(context.Context) bool {
			return c.allowApply
		}
	}
	if ln != nil {
		return c.serve(ctx, ln, served)
	}
	// The stream is closed when the server is done with it, which is
	// what ends a read of it that nothing answers.
	in, ok := cfg.stdin.(io.ReadCloser)
	if !ok {
		in = io.NopCloser(cfg.stdin)
	}
	server := served.server()
	served.warnRevisions(ctx)
	err = server.Run(ctx, &mcp.IOTransport{
		Reader: in,
		Writer: keepOpen{cfg.stdout},
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// listenLocal listens on an address of this machine and no other: what is
// served is for the agents here, and an agent elsewhere is the tunnel's.
func listenLocal(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, cli.Exitf(2,
			"--listen: %v",
			err,
		)
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, cli.Exitf(2,
			"--listen: %q is not an address of this machine alone: use 127.0.0.1, [::1] or localhost",
			host,
		)
	}
	return net.Listen("tcp", addr)
}

// mcpPath is where the server is under the address it listens on.
const mcpPath = "/mcp"

// serve answers agents over HTTP on a listener until ctx is done.
func (c *mcpCommand) serve(ctx context.Context, ln net.Listener, served *served) error {
	cfg := c.config
	token := c.token
	if token == "" {
		token = rand.Text()
	}
	fmt.Fprintf(cfg.stderr,
		"Serving MCP at http://%s%s until stopped.\n",
		ln.Addr(), mcpPath,
	)
	if c.token == "" {
		// The token is a secret that is made here to be given to an
		// agent, and is nothing once the command stops: it is shown, as
		// there is no other way to have it.
		fmt.Fprintf(cfg.stderr,
			"An agent sends this header, which is good for this run:\n"+
				"  Authorization: Bearer %s\n",
			token,
		)
	} else {
		fmt.Fprintln(cfg.stderr,
			"An agent sends the header `Authorization: Bearer <token>`, with the token of ADFILE_MCP_TOKEN.",
		)
	}
	srv := &http.Server{
		Handler: served.handler(token),
	}
	served.warnRevisions(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// What is being answered is given up with the context it runs
		// under; there is nothing to wait for.
		srv.Close()
	}()
	err := srv.Serve(ln)
	if ctx.Err() != nil {
		<-stopped
		return nil
	}
	return err
}

// handler returns the tools as an HTTP handler, which answers a request
// that has the token, comes from this machine by its name, and is not a
// web page's.
func (sv *served) handler(token string) http.Handler {
	server := sv.server()
	// The library refuses a request whose Host is not this machine's,
	// which is how a web page that has a name resolve here is told.
	var h http.Handler = mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server {
			return server
		},
		&mcp.StreamableHTTPOptions{
			Stateless:                    true,
			JSONResponse:                 true,
			PropagateRequestCancellation: true,
		},
	)
	// A page in a browser on this machine is not an agent, whatever it
	// was made to send.
	h = http.NewCrossOriginProtection().Handler(h)

	mux := http.NewServeMux()
	mux.Handle(mcpPath, h)
	return sv.logHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(sent), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "the token is missing or is not this server's", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

// logHTTP logs each request that next answered, those it refused too: a
// line with what was asked, by whom, and what it was answered with. No
// header is logged, as one of them is the token.
func (sv *served) logHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		next.ServeHTTP(rec, r)
		sv.log.LogAttrs(r.Context(), slog.LevelDebug, "http",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Int("bytes", rec.bytes),
			slog.Duration("duration", time.Since(start).Round(time.Millisecond)),
			slog.String("remote", r.RemoteAddr),
		)
	})
}

// responseRecorder is a response that remembers its status and how much
// of it was written.
type responseRecorder struct {
	http.ResponseWriter

	status int
	bytes  int
}

// WriteHeader implements [http.ResponseWriter].
func (r *responseRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Write implements [http.ResponseWriter].
func (r *responseRecorder) Write(p []byte) (int, error) {
	n, err := r.ResponseWriter.Write(p)
	r.bytes += n
	return n, err
}

// Unwrap returns the response that is recorded, for what flushes it or
// sets its deadlines.
func (r *responseRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// logged are the arguments of the tools that are logged as they came: the
// names of files and what a command would have as flags. An argument that
// is not listed is the configuration, as the content of a file is, and
// only its size is logged.
var logged = map[string]bool{
	"by":        true,
	"commit":    true,
	"dry_run":   true,
	"limit":     true,
	"name":      true,
	"plan":      true,
	"platforms": true,
	"project":   true,
	"revision":  true,
	"since":     true,
	"until":     true,
	"utc":       true,
}

// loggedArguments returns what is logged of the arguments a tool was
// called with, in the order of their names.
func loggedArguments(data json.RawMessage) []slog.Attr {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(data, &args); err != nil {
		return nil
	}
	var attrs []slog.Attr
	for _, name := range slices.Sorted(maps.Keys(args)) {
		var v any
		if err := json.Unmarshal(args[name], &v); err != nil {
			continue
		}
		if logged[name] {
			attrs = append(attrs, slog.Any(name, v))
			continue
		}
		// A text has the size it is of, and anything else the size it
		// came in.
		size := len(args[name])
		if s, ok := v.(string); ok {
			size = len(s)
		}
		attrs = append(attrs, slog.Int(name+"_bytes", size))
	}
	return attrs
}

// shown are the tools whose answer is the plan, which is shown under
// the line of their call where the debug level is logged.
var shown = map[string]bool{
	"plan":  true,
	"apply": true,
}

// callDetail is what a call of a tool did that is shown under its line
// of the log, where the debug level is logged.
type callDetail struct {
	// name is the file the call wrote, and before and after what it
	// said and says.
	name   string
	before string
	after  string
}

// callDetailKey is the key of a call's [callDetail] in its context.
type callDetailKey struct{}

// wrote keeps what a call of a tool wrote in a file, for the log to
// show how the file differs. It does nothing where the call is not
// logged.
func wrote(ctx context.Context, name, before, after string) {
	d, _ := ctx.Value(callDetailKey{}).(*callDetail)
	if d == nil {
		return
	}
	d.name, d.before, d.after = name, before, after
}

// logDetail writes under the line of a call what it did: how the file
// it wrote differs, or the plan it answered with. It is the
// configuration, which is in no line of the log, and is written where
// a person asked for the debug level and nowhere else. Each line starts
// with a bar, so that it is told from the lines of the log.
func (sv *served) logDetail(tool string, d *callDetail, res mcp.Result) {
	var text string
	switch {
	case d.name != "":
		text = diff.Unified(diff.UnifiedRequest{
			Name: d.name,
			Old:  d.before,
			New:  d.after,
		})
	case shown[tool]:
		r, ok := res.(*mcp.CallToolResult)
		if !ok || r == nil {
			return
		}
		for _, c := range r.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				text += strings.TrimRight(t.Text, "\n") + "\n"
			}
		}
	}
	if text == "" {
		return
	}
	bar := "│ "
	if color.Enabled(sv.stderr) {
		bar = color.Sprintf(color.Grey, "%s", bar)
	}
	// The lines are written at once, so that those of another call are
	// not among them.
	var b strings.Builder
	for line := range strings.Lines(text) {
		b.WriteString(bar)
		b.WriteString(line)
	}
	io.WriteString(sv.stderr, b.String())
}

// logMCP logs each message of the protocol that next answered: its
// method, the tool where it calls one with the arguments that are
// [logged], and whether it failed. What a tool gave is in no line of
// the log: it is the configuration. Where the debug level is logged,
// what the call did is shown under its line ([served.logDetail]).
func (sv *served) logMCP(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		start := time.Now()
		var detail *callDetail
		if sv.log.Enabled(ctx, slog.LevelDebug) {
			detail = new(callDetail)
			ctx = context.WithValue(ctx, callDetailKey{}, detail)
		}
		res, err := next(ctx, method, req)

		attrs := []slog.Attr{
			slog.String("method", method),
		}
		if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
			attrs = append(attrs,
				slog.String("tool", p.Name),
				slog.Attr{
					Key:   "args",
					Value: slog.GroupValue(loggedArguments(p.Arguments)...),
				},
			)
		}
		failed := err != nil
		// A call that failed before its tool ran, as one of a tool there
		// is not, has a result that is nil of its type.
		if r, ok := res.(*mcp.CallToolResult); ok && r != nil && r.IsError {
			failed = true
		}
		attrs = append(attrs,
			slog.Bool("failed", failed),
			slog.Duration("duration", time.Since(start).Round(time.Millisecond)),
		)
		if err != nil {
			attrs = append(attrs, slog.String("error", err.Error()))
		}
		sv.log.LogAttrs(ctx, slog.LevelInfo, "mcp", attrs...)
		if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && detail != nil {
			sv.logDetail(p.Name, detail, res)
		}
		return res, err
	}
}

// keepOpen is a writer that closing does nothing to: standard output is
// the program's, and not the server's to close.
type keepOpen struct {
	io.Writer
}

// Close implements [io.Closer].
func (keepOpen) Close() error {
	return nil
}

// tools is what an agent is given to do with a project: its files, the
// commands a person has that change no account, and apply, for an
// agent a person allowed to change one.
type tools struct {
	// config is the project's settings, its profile's: settings is
	// what gives it them anew, with mu held, once their file was
	// written.
	config   *config
	settings *settings

	// name is what an agent calls the project: the name its
	// configuration file had when the command started. file is that
	// file.
	name string
	file string

	// log is where each request and each call of a tool is logged.
	log *slog.Logger

	// mu has a tool that writes a file run alone, and those that only
	// read run together: a plan reads several files, which are then all
	// of before a write or all of after. The platforms, which the tools
	// share, keep their own tokens in order.
	mu sync.RWMutex

	// history is the revisions of the project's files, nil where none
	// are kept.
	history adfile.History

	// mayApply reports whether the agent a request is of may change the
	// accounts, which a person says for each agent, and agent returns
	// its grant, which is zero where it has none. Both are optional.
	//
	// Zero means no agent may, and none has a grant.
	mayApply func(ctx context.Context) bool
	agent    func(ctx context.Context) grant

	// enters reports whether the agent a request is of was let in to
	// the project. It is optional.
	//
	// Zero means every agent is.
	enters func(ctx context.Context) bool

	// allows reports whether the agent a request is of may call a tool
	// of the project, as its grant has it. It is optional.
	//
	// Zero means what a tool says itself.
	allows func(ctx context.Context, tool string) bool
}

// instructions is what a model is told of the tools together.
const instructions = "adfile manages ad campaigns declared in YAML: the" +
	" configuration is adfile.yaml and the files of adfile.d, and" +
	" adfile.lock has the ids of what the accounts already have. To change" +
	" a campaign, read the file it is in, edit it or write it whole, and" +
	" call plan to see what that would do to the accounts. pull is the" +
	" other way: it writes in the files what the accounts have, to keep" +
	" what was changed there. schema returns" +
	" the JSON Schema of the files: every field they may have, and" +
	" list_assets the image files an ad may be made with. Only" +
	" apply changes" +
	" an account, and only where a person allowed this agent to: show" +
	" the person the plan and have their word before calling it. Where" +
	" it is not allowed, a person runs `ad apply`. Several projects may" +
	" be served, each a configuration of its own with its own accounts:" +
	" list_projects names them, and every other tool takes the name as" +
	" project, which may be left out where there is one project."

// notAllowed is what apply answers an agent that may not change the
// accounts.
const notAllowed = "This agent is not allowed to change the accounts," +
	" and nothing is applied. A person allows it when the agent is" +
	" paired, with `ad tunnel pair` or `ad tunnel serve --pair-code`," +
	" or with `ad mcp --allow-apply` for an agent on the same machine;" +
	" otherwise they run `ad apply`" +
	" themselves, which makes the plan as it is shown."

// server returns the tools of the projects as one server of the
// protocol.
func (sv *served) server() *mcp.Server {
	s := mcp.NewServer(
		&mcp.Implementation{
			Name:    "adfile",
			Version: releaseVersion(),
		},
		&mcp.ServerOptions{
			Instructions: instructions,
		},
	)
	s.AddReceivingMiddleware(sv.logMCP)
	// Every tool says all of what it is, as those that list agents' tools
	// ask: whether it only reads, and whether it reaches anything beyond
	// this machine, which the accounts are and the files are not.
	yes, no := true, false
	readAccounts := &mcp.ToolAnnotations{
		ReadOnlyHint:  true,
		OpenWorldHint: &yes,
	}
	readFiles := &mcp.ToolAnnotations{
		ReadOnlyHint:  true,
		OpenWorldHint: &no,
	}
	// A file is replaced whole, so what it said is gone, and written
	// again with the same content it is the same file.
	writeFiles := &mcp.ToolAnnotations{
		DestructiveHint: &yes,
		IdempotentHint:  true,
		OpenWorldHint:   &no,
	}
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "plan",
			Title: "Plan",
			Description: "Shows the difference between the configuration" +
				" files and the live ad accounts: what would be created," +
				" changed or removed if the plan were applied. It reads" +
				" the accounts and changes nothing. When called with no" +
				" arguments, the result ends with the plan's id, which" +
				" apply takes.",
			Annotations: readAccounts,
		},
		route(sv, (*tools).plan),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "pull",
			Title: "Pull",
			Description: "Writes in the configuration files what the" +
				" live ad accounts have: every field that plan shows" +
				" as changed is given the account's value, so that the" +
				" plan no longer changes it. Use it to keep a change" +
				" that was made in an account, and call plan first to" +
				" see what differs. It reads the accounts, writes the" +
				" files and changes nothing in an account; what the" +
				" plan creates or removes is not written. The result" +
				" is what was written, by file, and what was left." +
				" With dry_run it only shows that and writes nothing." +
				" With commit, the files are then saved as a revision.",
			Annotations: &mcp.ToolAnnotations{
				DestructiveHint: &yes,
				IdempotentHint:  true,
				OpenWorldHint:   &yes,
			},
		},
		route(sv, (*tools).pull),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "stats",
			Title: "Statistics",
			Description: "Returns performance statistics for a period:" +
				" impressions, clicks, cost and conversions, one JSON" +
				" object per campaign, ad group or ad. It reads the" +
				" accounts and changes nothing.",
			Annotations: readAccounts,
		},
		route(sv, (*tools).stats),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "list_accounts",
			Title: "List accounts",
			Description: "Lists the ad accounts that the credentials on" +
				" the user's machine can access, one JSON object per" +
				" account: its platform, id and name, and its name in" +
				" the configuration if it is configured there. Platforms" +
				" with no credentials are reported after the list. It" +
				" reads the platforms and changes nothing.",
			Annotations: readAccounts,
		},
		route(sv, (*tools).listAccounts),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "list_files",
			Title: "List files",
			Description: "Lists the configuration's files, one name per" +
				" line: the main configuration file, the files in its" +
				" drop-in directory and the lock file.",
			Annotations: readFiles,
		},
		route(sv, (*tools).listFiles),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "list_assets",
			Title: "List assets",
			Description: "Lists the project's assets, the image files" +
				" that ads are made with, one JSON object per file: its" +
				" path relative to the main configuration file, the name" +
				" the configuration gives it under assets if it has one," +
				" its url if one is declared, its format (png, jpeg, gif" +
				" or webp), its width and height in pixels and its size" +
				" in bytes. It lists the files the configuration names" +
				" and every file in the assets directory, named or not." +
				" It returns no image, and no tool adds a file: a person" +
				" does.",
			Annotations: readFiles,
		},
		route(sv, (*tools).listAssets),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "read_file",
			Title: "Read a file",
			Description: "Returns the content of a configuration file, by" +
				" its name as list_files returns it.",
			Annotations: readFiles,
		},
		route(sv, (*tools).readFile),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "write_file",
			Title: "Write a file",
			Description: "Replaces the whole content of a configuration" +
				" file, or creates a new .yaml file in the drop-in" +
				" directory. The lock file cannot be written. After" +
				" writing, the configuration is validated and any errors" +
				" are returned. It changes no ad account.",
			Annotations: writeFiles,
		},
		route(sv, (*tools).writeFile),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "edit_file",
			Title: "Edit a file",
			Description: "Changes part of a configuration file: replaces" +
				" each old_text with its new_text, in order. Each" +
				" old_text must match the file exactly, indentation" +
				" included, and occur exactly once; if any edit cannot" +
				" be applied, the file is not changed. It returns the" +
				" lines that changed. After writing, the configuration" +
				" is validated and any errors are returned. It creates" +
				" no file and changes no ad account.",
			Annotations: &mcp.ToolAnnotations{
				DestructiveHint: &yes,
				OpenWorldHint:   &no,
			},
		},
		route(sv, (*tools).editFile),
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "list_projects",
			Title: "List projects",
			Description: "Lists the projects this agent may use, as one" +
				" JSON object: for each project, its name, which the" +
				" other tools take as project, the profile of" +
				" credentials it is worked on with, the accounts its" +
				" configuration names with their platforms, whether" +
				" revisions of its files are kept, and whether this" +
				" agent is allowed to apply plans there. It reads the" +
				" files and changes nothing.",
			Annotations: readFiles,
		},
		sv.listProjects,
	)
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "schema",
			Title: "Schema",
			Description: "Returns the JSON Schema (draft 2020-12) of a" +
				" configuration file: every section and field that" +
				" the main configuration file and the files of its" +
				" drop-in directory may have, with its type, allowed" +
				" values, whether it is required, and a description." +
				" Each platform's blocks are under $defs, for example" +
				" google.campaign. Three keywords are adfile's own:" +
				" x-immutable marks a field that cannot be changed" +
				" once the object exists, x-computed one that the" +
				" platform fills in, and x-asset a string that names" +
				" an asset; readOnly marks a field that is never sent" +
				" to the platform. With path, only the schema of the" +
				" value at that path is returned, which is much" +
				" shorter. The configuration is read strictly" +
				" and an unknown field is an error, so call this" +
				" before writing a field that the files do not" +
				" already have. It reads no file and no account.",
			Annotations: readFiles,
		},
		sv.schema,
	)
	// The past of the files is a tool wherever the project is, also
	// where none is kept, and says so there when it is called: the tools
	// are the same on every machine, which those that list an agent's
	// tools once, for all who use it, take them to be.
	for _, t := range sv.projects {
		t.history = t.openHistory()
	}
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  "list_revisions",
			Title: "List revisions",
			Description: "Lists past revisions of the configuration's" +
				" files, newest first, one JSON object per revision:" +
				" its id, date, author, message and the files it" +
				" changed. read_file with a revision's id returns a" +
				" file as it was in that revision. Files with changes" +
				" not saved in any revision are listed after the" +
				" revisions. Revisions exist only where the project is" +
				" in a git repository.",
			Annotations: readFiles,
		},
		route(sv, (*tools).listRevisions),
	)
	// The one tool that changes an account. It is a tool everywhere, as
	// the others are, and says so where a person has not allowed it.
	mcp.AddTool(s,
		&mcp.Tool{
			Name:  applyTool,
			Title: "Apply",
			Description: "Applies a plan to the live ad accounts: creates," +
				" changes and removes exactly what the plan showed. It" +
				" takes the plan id that plan returns when called with" +
				" no arguments, and applies nothing if the plan has" +
				" changed since. Objects removed from the" +
				" configuration are permanently deleted from the" +
				" accounts, which cannot be undone; an object that" +
				" stays in the configuration with paused: true is" +
				" paused and kept. A new object runs once it is" +
				" created unless the configuration says paused:" +
				" true. It is refused unless the user has allowed" +
				" this agent to change the accounts. With commit, the" +
				" applied configuration and its lock file are then" +
				" saved as a revision.",
			Annotations: &mcp.ToolAnnotations{
				DestructiveHint: &yes,
				OpenWorldHint:   &yes,
			},
		},
		route(sv, (*tools).apply),
	)
	return s
}

// warnRevisions logs a warning of each project whose revisions cannot
// be saved: that is said when the command starts, and not at an agent's
// first apply. It is asked again at each, as what is in the way may be
// put right while the command runs. It is called once the server is
// made, and after what the command tells a person at its start, which
// is before any line of the log.
func (sv *served) warnRevisions(ctx context.Context) {
	for _, t := range sv.projects {
		if t.history == nil {
			continue
		}
		err := t.history.CanSave(ctx, adfile.SaveRevisionRequest{})
		if err != nil {
			sv.log.LogAttrs(ctx, slog.LevelWarn, "revisions cannot be saved",
				slog.String("project", t.name),
				slog.String("error", err.Error()),
			)
		}
	}
}

// openHistory returns the history of the project, nil where none is
// kept: its directory is in no git repository.
func (t *tools) openHistory() adfile.History {
	h, err := git.Open(git.OpenRequest{
		Dir:   filepath.Dir(t.file),
		Match: t.isFile,
		Files: t.files,
		Trace: git.LoggerTrace(t.log.With(
			slog.String("project", t.name),
		)),
	})
	if errors.Is(err, adfile.ErrNoHistory) {
		return nil
	}
	if err != nil {
		t.log.LogAttrs(context.Background(), slog.LevelWarn, "no history",
			slog.String("error", err.Error()),
		)
		return nil
	}
	return h
}

// The arguments of each tool. A field's jsonschema tag is what a model is
// told of it.
type (
	// projectArgument is the argument every tool of a project has.
	projectArgument struct {
		Project string `json:"project,omitempty" jsonschema:"the name of the project, as list_projects returns it; it may be left out when this agent may use exactly one project"`
	}

	planArguments struct {
		projectArgument

		Platforms []string `json:"platforms,omitempty" jsonschema:"read only these platforms: google, reddit, openai or meta; by default every platform in the configuration"`
	}

	pullArguments struct {
		projectArgument

		Platforms []string `json:"platforms,omitempty" jsonschema:"read only these platforms: google, reddit, openai or meta; by default every platform in the configuration"`
		DryRun    bool     `json:"dry_run,omitempty" jsonschema:"only show what would be written, and write nothing"`
		Commit    bool     `json:"commit,omitempty" jsonschema:"after writing, save the configuration and its lock file as a revision, a git commit; it needs the project to be in a git repository, and nothing is written if a revision cannot be saved. The revision is of the files whole, so it has what else was changed in them since the latest one. Not with dry_run"`
		Message   string   `json:"message,omitempty" jsonschema:"with commit, one line saying why the accounts' values are kept, used as the first line of the revision's message; by default a line that says it was a pull"`
	}

	statsArguments struct {
		projectArgument

		By    string `json:"by,omitempty" jsonschema:"the level of each row: campaign, group or ad; by default campaign"`
		Since string `json:"since,omitempty" jsonschema:"the start of the period: a time ago (2d), a date (2026-11-01), a date and time (2026-11-01 15:00), or yesterday; by default 30 days before until"`
		Until string `json:"until,omitempty" jsonschema:"the end of the period, not included, in the same formats as since; by default now"`
		UTC   bool   `json:"utc,omitempty" jsonschema:"interpret since and until in UTC instead of the machine's time zone"`

		Platforms []string `json:"platforms,omitempty" jsonschema:"read only these platforms: google, reddit, openai or meta; by default every platform in the configuration"`
	}

	listAccountsArguments struct {
		projectArgument

		Platforms []string `json:"platforms,omitempty" jsonschema:"ask only these platforms: google, reddit, openai or meta; by default every platform"`
	}

	listFilesArguments struct {
		projectArgument
	}

	listAssetsArguments struct {
		projectArgument
	}

	readFileArguments struct {
		projectArgument

		Name     string `json:"name" jsonschema:"the file's name as list_files returns it, for example adfile.d/google.yaml"`
		Revision string `json:"revision,omitempty" jsonschema:"a revision id from list_revisions, to read the file as it was in that revision; by default the current file"`
	}

	listRevisionsArguments struct {
		projectArgument

		Name  string `json:"name,omitempty" jsonschema:"list only the revisions that changed this file, named as list_files returns it; by default those of any file"`
		Limit int    `json:"limit,omitempty" jsonschema:"the maximum number of revisions to list, up to 100; by default 20"`
	}

	writeFileArguments struct {
		projectArgument

		Name    string `json:"name" jsonschema:"the file's name as list_files returns it, or the name of a new .yaml file in the drop-in directory"`
		Content string `json:"content" jsonschema:"the complete new content of the file"`
	}

	editFileArguments struct {
		projectArgument

		Name  string         `json:"name" jsonschema:"the file's name as list_files returns it"`
		Edits []editArgument `json:"edits" jsonschema:"the replacements, applied in order, each to the file as the ones before it left it"`
	}

	editArgument struct {
		OldText string `json:"old_text" jsonschema:"the exact text to replace, with its indentation; it must occur exactly once in the file, so include enough of the lines around it to make it unique"`
		NewText string `json:"new_text" jsonschema:"the text to put in its place; empty deletes old_text"`
	}

	listProjectsArguments struct{}

	schemaArguments struct {
		Platforms []string `json:"platforms,omitempty" jsonschema:"include the blocks of only these platforms: google, reddit, openai or meta; by default every platform"`
		Path      string   `json:"path,omitempty" jsonschema:"return only the schema of the value at this path in a configuration file, for example campaigns.x.google or groups.x.google.keywords[].match; any name stands for a campaign, group, ad, account or asset, and [] for the elements of a list; by default the whole file"`
	}

	applyArguments struct {
		projectArgument

		Plan    string `json:"plan" jsonschema:"the id of the plan to apply, which the result of plan ends with when plan is called with no arguments"`
		Commit  bool   `json:"commit,omitempty" jsonschema:"after applying, save the configuration and its lock file as a revision, a git commit; it needs the project to be in a git repository, and nothing is applied if a revision cannot be saved"`
		Message string `json:"message,omitempty" jsonschema:"with commit, one line saying why the change was made, used as the first line of the revision's message; by default a line that names the plan"`
	}
)

// result is what a tool gave, as texts a model reads one after another.
func result(texts ...string) *mcp.CallToolResult {
	res := &mcp.CallToolResult{}
	for _, text := range texts {
		res.Content = append(res.Content, &mcp.TextContent{
			Text: text,
		})
	}
	return res
}

// command is a command of this program, as a tool runs one.
type command interface {
	DefineFlags(fs *flag.FlagSet)
	Run(ctx context.Context, args []string) error
}

// run runs a command as a person would have with these flags, each a name
// and a value, and no terminal: what it printed is the result, and what
// it failed with is a failure the model reads. The command is one that
// changes nothing, and runs beside others that do not.
func (t *tools) run(ctx context.Context, cmd func(*config) command, flags ...string) (*mcp.CallToolResult, any, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	ran, err := t.runCommand(ctx, cmd, flags...)
	if err != nil {
		return nil, nil, err
	}
	return ran.result(), nil, nil
}

// ran is a command as a tool ran it: what it printed, and what it
// failed with.
type ran struct {
	stdout string
	stderr string
	err    error
}

// result returns what the command printed and failed with as texts a
// model reads, a failure where it failed.
func (r ran) result() *mcp.CallToolResult {
	var texts []string
	for _, text := range []string{r.stdout, r.stderr} {
		if text != "" {
			texts = append(texts, text)
		}
	}
	if r.err != nil {
		texts = append(texts, r.err.Error())
	}
	res := result(texts...)
	res.IsError = r.err != nil
	return res
}

// runCommand runs a command with flags, each a name and a value, and no
// terminal. It is called with the lock held, for reading or for writing
// as the command does. The error is of a flag that was not taken, and
// not of the command.
func (t *tools) runCommand(ctx context.Context, cmd func(*config) command, flags ...string) (ran, error) {
	return runCommand(ctx, *t.config, cmd, flags...)
}

// runCommand runs a command with a configuration of its own and flags,
// each a name and a value, and no terminal.
func runCommand(ctx context.Context, cfg config, cmd func(*config) command, flags ...string) (ran, error) {
	var stdout, stderr bytes.Buffer
	cfg.stdout = &stdout
	cfg.stderr = &stderr

	c := cmd(&cfg)
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	c.DefineFlags(fs)
	for i := 0; i < len(flags); i += 2 {
		if err := fs.Set(flags[i], flags[i+1]); err != nil {
			return ran{}, fmt.Errorf(
				"%s: %w",
				flags[i], err,
			)
		}
	}
	err := c.Run(ctx, nil)
	return ran{
		stdout: stdout.String(),
		stderr: stderr.String(),
		err:    err,
	}, nil
}

func (t *tools) plan(ctx context.Context, _ *mcp.CallToolRequest, args planArguments) (*mcp.CallToolResult, any, error) {
	var flags []string
	if len(args.Platforms) > 0 {
		flags = append(flags, "platform", strings.Join(args.Platforms, ","))
	}
	t.mu.RLock()
	defer t.mu.RUnlock()

	ran, err := t.runCommand(ctx,
		func(c *config) command {
			return &planCommand{
				config: c,
				quiet:  true,
			}
		},
		flags...,
	)
	if err != nil {
		return nil, nil, err
	}
	res := ran.result()
	// The whole plan, as `ad apply` would make it, has an id to apply
	// it by. A plan of some platforms is to read and is not applied.
	if ran.err == nil && len(args.Platforms) == 0 {
		res.Content = append(res.Content, &mcp.TextContent{
			Text: planLine + planID(ran.stdout),
		})
	}
	return res, nil, nil
}

// pull writes in the files what the accounts have, as `ad pull --yes`
// does, and alone: it writes files. Where it is asked to, it saves what
// it wrote as a revision.
func (t *tools) pull(ctx context.Context, _ *mcp.CallToolRequest, args pullArguments) (*mcp.CallToolResult, any, error) {
	flags := []string{"yes", "true"}
	if args.DryRun {
		flags = append(flags, "dry-run", "true")
	}
	if len(args.Platforms) > 0 {
		flags = append(flags, "platform", strings.Join(args.Platforms, ","))
	}
	if args.Commit && args.DryRun {
		return nil, nil, errors.New(
			"commit: with dry_run nothing is written, and there is no revision to save",
		)
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	// A revision that cannot be saved is known before a file is
	// written, and not after.
	var save adfile.SaveRevisionRequest
	if args.Commit {
		var err error
		if save, err = t.canSave(ctx, "written"); err != nil {
			return nil, nil, err
		}
	}
	var pull *pullCommand
	ran, err := t.runCommand(ctx,
		func(c *config) command {
			pull = &pullCommand{
				config: c,
			}
			return pull
		},
		flags...,
	)
	if err != nil {
		return nil, nil, err
	}
	res := ran.result()
	// A pull that wrote nothing leaves nothing to save: what else the
	// files have that no revision has is not a pull's.
	if !args.Commit || len(pull.wrote) == 0 {
		return res, nil, nil
	}
	save.Message = t.saveMessage(ctx, saveMessage{
		subject: args.Message,
		usual:   "Pull what the accounts have",
		body:    ran.stdout,
		stopped: ran.err,
		what:    "pull",
		by:      "Pulled-by",
	})
	t.save(ctx, res, save, "The files are written as said above")
	return res, nil, nil
}

// canSave returns what a revision of the project is of, for a tool that
// was asked to save one once its work is done, which is the word for
// what it does: an error where none can be saved, so that nothing is
// done.
func (t *tools) canSave(ctx context.Context, done string) (adfile.SaveRevisionRequest, error) {
	var save adfile.SaveRevisionRequest
	if t.history == nil {
		return save, errors.New(
			"commit: " + noRevisions + " Nothing is " + done + ".",
		)
	}
	assets, err := t.assetFiles()
	if err != nil {
		return save, err
	}
	save.Also = assets
	if err := t.history.CanSave(ctx, save); err != nil {
		return save, fmt.Errorf(
			"commit: a revision cannot be saved, and nothing is %s: %w",
			done, err,
		)
	}
	return save, nil
}

// save saves a revision of the project and says in the result how it
// went: a failure is one of the result, which begins with what was done
// all the same.
func (t *tools) save(ctx context.Context, res *mcp.CallToolResult, save adfile.SaveRevisionRequest, done string) {
	rev, err := t.history.Save(ctx, save)
	var said string
	switch {
	case errors.Is(err, adfile.ErrRevisionUnchanged):
		said = "No revision is saved: the files are as the latest one has them."
	case err != nil:
		said = done + ", but no revision is saved: " + err.Error()
		res.IsError = true
	default:
		said = "Saved as revision " + rev.ID + "."
	}
	res.Content = append(res.Content, &mcp.TextContent{
		Text: said,
	})
}

// planLine is what precedes a plan's id in what plan returns, on a line
// of its own after the plan.
const planLine = "Plan id, for apply: "

// apply makes the plan in the accounts, for an agent that may, and
// alone: nothing reads the files while the lock is written.
func (t *tools) apply(ctx context.Context, _ *mcp.CallToolRequest, args applyArguments) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.mayApply == nil || !t.mayApply(ctx) {
		res := result(notAllowed)
		res.IsError = true
		return res, nil, nil
	}
	if args.Plan == "" {
		return nil, nil, errors.New(
			"plan: the id of the plan to apply is needed, as plan gives it",
		)
	}
	// A revision that cannot be saved is known before an account is
	// changed, and not after.
	var save adfile.SaveRevisionRequest
	if args.Commit {
		var err error
		if save, err = t.canSave(ctx, "applied"); err != nil {
			return nil, nil, err
		}
	}
	// The yes is the person's who allowed the agent, and what the agent
	// had of them: nobody is asked here.
	ran, err := t.runCommand(ctx,
		func(c *config) command {
			return &applyCommand{
				config: c,
			}
		},
		"yes", "true",
		"plan-id", args.Plan,
	)
	if err != nil {
		return nil, nil, err
	}
	res := ran.result()
	// A plan that was not the one, and one of no changes, leave nothing
	// to save. An apply that stopped midway has changed the lock, which
	// is saved as it is.
	if !args.Commit || errors.Is(ran.err, errPlanChanged) {
		return res, nil, nil
	}
	save.Message = t.saveMessage(ctx, saveMessage{
		subject: args.Message,
		usual:   "Apply the plan " + args.Plan,
		body:    ran.stdout,
		stopped: ran.err,
		what:    "apply",
		by:      "Applied-by",
	})
	t.save(ctx, res, save, "The accounts are as said above")
	return res, nil, nil
}

// assetFiles returns the files of the assets the configuration names,
// by name: they are of a revision of it, though no tool writes them.
func (t *tools) assetFiles() ([]string, error) {
	_, schemas := t.config.platforms()
	p, err := readProject(t.file, schemas)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, a := range p.config.Assets {
		// A file that is not under the project is not the project's
		// to save.
		if a.File == "" || !filepath.IsLocal(a.File) {
			continue
		}
		files = append(files, filepath.ToSlash(filepath.Clean(a.File)))
	}
	slices.Sort(files)
	return files, nil
}

// saveMessage is what a revision's message is made of.
type saveMessage struct {
	// subject is the line of why that the agent gave, and usual the one
	// there is where it gave none.
	subject string
	usual   string

	// body is what the tool printed: the plan as it was applied, or
	// what a pull wrote.
	body string

	// stopped is what the tool failed with, having done a part.
	stopped error

	// what is the tool's work in a word, and by the trailer that says
	// this program did it.
	what string
	by   string
}

// saveMessage is what is said of the revision a tool's work is saved
// as: a line of why, what was done, and whose agent it was.
func (t *tools) saveMessage(ctx context.Context, m saveMessage) string {
	var b strings.Builder
	subject := strings.TrimSpace(m.subject)
	if i := strings.IndexByte(subject, '\n'); i >= 0 {
		subject = strings.TrimSpace(subject[:i])
	}
	if subject == "" {
		subject = m.usual
	}
	fmt.Fprintf(&b, "%s\n\n%s", subject, strings.Trim(m.body, "\n"))
	if m.stopped != nil {
		fmt.Fprintf(&b, "\n\nThe %s stopped: %v", m.what, m.stopped)
	}
	fmt.Fprintf(&b, "\n\n%s: adfile", m.by)
	if t.agent != nil {
		if g := t.agent(ctx); g.clientID != "" {
			fmt.Fprintf(&b, "\nAgent: %s", g.agent())
		}
	}
	b.WriteString("\n")
	return b.String()
}

func (t *tools) stats(ctx context.Context, _ *mcp.CallToolRequest, args statsArguments) (*mcp.CallToolResult, any, error) {
	flags := []string{
		"output", "json",
		"compact", "true",
		"utc", fmt.Sprint(args.UTC),
	}
	if args.By != "" {
		flags = append(flags, "by", args.By)
	}
	if args.Since != "" {
		flags = append(flags, "since", args.Since)
	}
	if args.Until != "" {
		flags = append(flags, "until", args.Until)
	}
	if len(args.Platforms) > 0 {
		flags = append(flags, "platform", strings.Join(args.Platforms, ","))
	}
	return t.run(ctx,
		func(c *config) command {
			return newStatsCommand(c)
		},
		flags...,
	)
}

// schema returns the JSON Schema of a configuration file. It is the
// program's and no project's, so the tool takes no project and is every
// agent's: the command reads no file and no settings.
func (sv *served) schema(ctx context.Context, _ *mcp.CallToolRequest, args schemaArguments) (*mcp.CallToolResult, any, error) {
	flags := []string{
		"compact", "true",
	}
	if len(args.Platforms) > 0 {
		flags = append(flags, "platform", strings.Join(args.Platforms, ","))
	}
	if args.Path != "" {
		flags = append(flags, "path", args.Path)
	}
	// The settings are any project's: the command reads none of them.
	first := sv.projects[0]
	first.mu.RLock()
	cfg := *first.config
	first.mu.RUnlock()
	ran, err := runCommand(ctx, cfg,
		func(c *config) command {
			return &schemaCommand{
				config: c,
			}
		},
		flags...,
	)
	if err != nil {
		return nil, nil, err
	}
	return ran.result(), nil, nil
}

func (t *tools) listAccounts(ctx context.Context, _ *mcp.CallToolRequest, args listAccountsArguments) (*mcp.CallToolResult, any, error) {
	flags := []string{
		"output", "json",
		"compact", "true",
	}
	if len(args.Platforms) > 0 {
		flags = append(flags, "platform", strings.Join(args.Platforms, ","))
	}
	return t.run(ctx,
		func(c *config) command {
			return newAccountsCommand(c)
		},
		flags...,
	)
}

// resolve returns the path of a file of the configuration by the name a
// model has for it, which is the path from where the configuration file
// is, with slashes. Only the configuration file, the YAML files of its
// drop-in directory and the lock file are such, and the lock is not for
// writing.
func (t *tools) resolve(name string, write bool) (string, error) {
	var (
		dir    = filepath.Dir(t.file)
		config = filepath.Base(t.file)
		dropIn = filepath.Base(dropInDir(t.file))
		lock   = filepath.Base(lockPath(t.file))
	)
	if !t.isFile(name) {
		return "", fmt.Errorf(
			"%q is not a file of the configuration: there are %s, %s/<name>.yaml and %s",
			name, config, dropIn, lock,
		)
	}
	if name == lock && write {
		return "", fmt.Errorf(
			"%s is not written by hand: it has the ids ad keeps",
			lock,
		)
	}
	file := filepath.Join(dir, filepath.FromSlash(name))
	// What is at the name is to be a file: a link would be followed to
	// wherever it leads.
	info, err := os.Lstat(file)
	if err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf(
			"%s is not a regular file",
			name,
		)
	}
	return file, nil
}

// isFile reports whether a name, as a tool has it, is of a file of the
// configuration: the configuration file, a YAML file of its drop-in
// directory, or the lock.
func (t *tools) isFile(name string) bool {
	var (
		config = filepath.Base(t.file)
		dropIn = filepath.Base(dropInDir(t.file))
		lock   = filepath.Base(lockPath(t.file))
	)
	in, base := path.Split(name)
	switch {
	case name == config, name == lock:
		return true
	case in == dropIn+"/" &&
		path.Ext(base) == ".yaml" &&
		!strings.HasPrefix(base, ".") &&
		!strings.ContainsAny(base, `\`):
		return true
	}
	return false
}

// files returns the files of the configuration there are, by name.
func (t *tools) files() ([]string, error) {
	files, err := configFiles(t.file)
	if err != nil {
		return nil, err
	}
	if lock := lockPath(t.file); exists(lock) {
		files = append(files, lock)
	}
	names := make([]string, len(files))
	for i, file := range files {
		name, err := filepath.Rel(filepath.Dir(t.file), file)
		if err != nil {
			return nil, err
		}
		names[i] = filepath.ToSlash(name)
	}
	return names, nil
}

func (t *tools) listFiles(ctx context.Context, _ *mcp.CallToolRequest, _ listFilesArguments) (*mcp.CallToolResult, any, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	names, err := t.files()
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintln(&b, name)
	}
	return result(b.String()), nil, nil
}

// assetRow is an asset as list_assets has it: a file, with what the
// configuration says of it and what it says of itself.
type assetRow struct {
	// File is the file's path from where the configuration file is,
	// with slashes, or as the configuration writes it where it is not
	// under the project.
	File string `json:"file"`

	// Name is optional: the name the configuration gives the asset.
	//
	// Zero means it gives it none.
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`

	// Format, Width and Height are optional: what an image is.
	//
	// Zero means the file is not an image of a kind that is known, or
	// is not read.
	Format string `json:"format,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`

	// Bytes is optional: the file's size.
	//
	// Zero means the file is not read.
	Bytes int64 `json:"bytes,omitempty"`
}

// noAssets is what list_assets says of a project that has none.
const noAssets = "There are no assets: the configuration names none, and" +
	" no file is in the assets directory."

func (t *tools) listAssets(ctx context.Context, _ *mcp.CallToolRequest, _ listAssetsArguments) (*mcp.CallToolResult, any, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	dir := filepath.Dir(t.file)
	// read fills a row with what the file under the project says of
	// itself. What is at the name is to be a file: a link would be
	// followed to wherever it leads.
	read := func(row *assetRow) {
		file := filepath.Join(dir, filepath.FromSlash(row.File))
		stat, err := os.Lstat(file)
		if err != nil || !stat.Mode().IsRegular() {
			return
		}
		row.Bytes = stat.Size()
		info, ok, err := readImageInfo(file)
		if err != nil || !ok {
			return
		}
		row.Format = info.Format
		row.Width = info.Width
		row.Height = info.Height
	}

	// The names are the configuration's, which may not read as one
	// while it is being written: the files are listed all the same.
	var (
		rows  []assetRow
		named = make(map[string]bool)
	)
	_, schemas := t.config.platforms()
	p, readErr := readProject(t.file, schemas)
	if readErr == nil {
		for name, a := range p.config.Assets {
			row := assetRow{
				File: a.File,
				Name: name,
				URL:  a.URL,
			}
			// A file that is not under the project is not the
			// project's to look in.
			if filepath.IsLocal(filepath.FromSlash(a.File)) {
				row.File = filepath.ToSlash(filepath.Clean(filepath.FromSlash(a.File)))
				named[row.File] = true
				read(&row)
			}
			rows = append(rows, row)
		}
	}
	err := filepath.WalkDir(assetsDir(t.file), func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		name, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		row := assetRow{
			File: filepath.ToSlash(name),
		}
		if named[row.File] {
			return nil
		}
		read(&row)
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(rows, func(a, b assetRow) int {
		return cmp.Or(
			strings.Compare(a.File, b.File),
			strings.Compare(a.Name, b.Name),
		)
	})

	var b strings.Builder
	for _, row := range rows {
		line, err := json.Marshal(row)
		if err != nil {
			return nil, nil, err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	texts := []string{
		b.String(),
	}
	if len(rows) == 0 {
		texts[0] = noAssets
	}
	if readErr != nil {
		texts = append(texts,
			"The configuration cannot be read, so the names it gives"+
				" assets are not listed: "+readErr.Error(),
		)
	}
	return result(texts...), nil, nil
}

// maxRevisions is the most revisions listed at once, and defaultRevisions
// how many are unless a number is given.
const (
	maxRevisions     = 100
	defaultRevisions = 20
)

// noRevisions is what list_revisions says where no history is kept.
const noRevisions = "No revisions of this project are kept: it is in no" +
	" git repository."

func (t *tools) listRevisions(ctx context.Context, _ *mcp.CallToolRequest, args listRevisionsArguments) (*mcp.CallToolResult, any, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	if args.Name != "" && !t.isFile(args.Name) {
		return nil, nil, fmt.Errorf(
			"%q is not a file of the configuration",
			args.Name,
		)
	}
	// None kept is an answer and no failure: there is no revision to
	// list, and the files are as list_files and read_file have them.
	if t.history == nil {
		return result(noRevisions), nil, nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = defaultRevisions
	}
	revisions, err := t.history.Revisions(ctx, adfile.RevisionsRequest{
		Name:  args.Name,
		Limit: min(limit, maxRevisions),
	})
	if err != nil {
		return nil, nil, err
	}
	unsaved, err := t.history.Unsaved(ctx)
	if err != nil {
		return nil, nil, err
	}
	var texts []string
	if len(revisions) == 0 {
		texts = append(texts, "There are no revisions yet.")
	} else {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		for _, r := range revisions {
			if err := enc.Encode(r); err != nil {
				return nil, nil, err
			}
		}
		texts = append(texts, b.String())
	}
	if len(unsaved) > 0 {
		texts = append(texts,
			"These files are not as the latest revision has them, and no"+
				" revision holds what they say now: "+
				strings.Join(unsaved, ", ")+".",
		)
	}
	return result(texts...), nil, nil
}

func (t *tools) readFile(ctx context.Context, _ *mcp.CallToolRequest, args readFileArguments) (*mcp.CallToolResult, any, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	file, err := t.resolve(args.Name, false)
	if err != nil {
		return nil, nil, err
	}
	if args.Revision != "" {
		if t.history == nil {
			return nil, nil, errors.New("no revisions of this project are kept")
		}
		data, err := t.history.Read(ctx, adfile.ReadRevisionRequest{
			Revision: args.Revision,
			Name:     args.Name,
		})
		switch {
		case errors.Is(err, adfile.ErrNoRevision):
			return nil, nil, fmt.Errorf(
				"%q is no revision: list_revisions has their ids",
				args.Revision,
			)
		case errors.Is(err, adfile.ErrNoRevisionFile):
			return nil, nil, fmt.Errorf(
				"the revision has no %s",
				args.Name,
			)
		case err != nil:
			return nil, nil, err
		}
		return result(string(data)), nil, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	return result(string(data)), nil, nil
}

func (t *tools) writeFile(ctx context.Context, _ *mcp.CallToolRequest, args writeFileArguments) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	file, err := t.resolve(args.Name, true)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		return nil, nil, err
	}
	// What the file said is for the log alone, and one that is not
	// there said nothing.
	before, _ := os.ReadFile(file)
	if err := writeFile(file, []byte(args.Content)); err != nil {
		return nil, nil, err
	}
	wrote(ctx, args.Name, string(before), args.Content)
	// The file is written whatever it says, as a person's is: what it
	// says wrong is told, for the next write to put right.
	_, schemas := t.config.platforms()
	if _, err := readProject(t.file, schemas); err != nil {
		res := result(
			fmt.Sprintf("Wrote %s, but the configuration is not valid now:", args.Name),
			err.Error(),
		)
		res.IsError = true
		return res, nil, nil
	}
	return result(fmt.Sprintf("Wrote %s. The configuration is valid.", args.Name)), nil, nil
}

func (t *tools) editFile(ctx context.Context, _ *mcp.CallToolRequest, args editFileArguments) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	file, err := t.resolve(args.Name, true)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf(
			"there is no %s to edit: write_file makes a file",
			args.Name,
		)
	}
	if err != nil {
		return nil, nil, err
	}
	if len(args.Edits) == 0 {
		return nil, nil, errors.New("no edits: nothing was changed")
	}
	// Every edit is made of the text the ones before it left, and the
	// file is written once all of them are: one that cannot be made
	// leaves it as it was.
	var (
		text    = string(data)
		changed strings.Builder
	)
	for i, edit := range args.Edits {
		at, err := findOnce(text, edit.OldText)
		if err != nil {
			return nil, nil, fmt.Errorf(
				"edit %d of %d: %w. Nothing was changed",
				i+1, len(args.Edits), err,
			)
		}
		if edit.NewText == edit.OldText {
			return nil, nil, fmt.Errorf(
				"edit %d of %d: new_text is the same as old_text. Nothing was changed",
				i+1, len(args.Edits),
			)
		}
		next := text[:at] + edit.NewText + text[at+len(edit.OldText):]
		writeChanged(&changed, changedRequest{
			Before: text,
			After:  next,
			At:     at,
			Old:    len(edit.OldText),
			New:    len(edit.NewText),
		})
		text = next
	}
	if err := writeFile(file, []byte(text)); err != nil {
		return nil, nil, err
	}
	wrote(ctx, args.Name, string(data), text)
	_, schemas := t.config.platforms()
	if _, err := readProject(t.file, schemas); err != nil {
		res := result(
			changed.String(),
			fmt.Sprintf("Edited %s, but the configuration is not valid now:", args.Name),
			err.Error(),
		)
		res.IsError = true
		return res, nil, nil
	}
	return result(
		changed.String(),
		fmt.Sprintf("Edited %s. The configuration is valid.", args.Name),
	), nil, nil
}

// findOnce returns where a text has the one occurrence of another. Its
// error says why there is not one, for a model to write the text again:
// that it is there several times, or not at all, and then the line that
// has its first line but for the space around it, where one does.
func findOnce(text, old string) (int, error) {
	if old == "" {
		return 0, errors.New("old_text is empty")
	}
	switch n := strings.Count(text, old); {
	case n == 1:
		return strings.Index(text, old), nil
	case n > 1:
		return 0, fmt.Errorf(
			"old_text occurs %d times in the file, and must occur once:"+
				" include more of the lines around it",
			n,
		)
	}
	first, _, _ := strings.Cut(strings.TrimLeft(old, "\n"), "\n")
	if first = strings.TrimSpace(first); first != "" {
		number := 0
		for line := range strings.Lines(text) {
			number++
			if strings.TrimSpace(line) != first {
				continue
			}
			return 0, fmt.Errorf(
				"old_text is not in the file as it is written. Its first"+
					" line is like line %d, which is %q: the text must"+
					" match exactly, with the indentation and the lines after",
				number, strings.TrimRight(line, "\n"),
			)
		}
	}
	return 0, errors.New("old_text is not in the file")
}

// changedRequest is an edit that was made of a text: Old bytes at At
// of Before are New bytes there of After.
type changedRequest struct {
	Before string
	After  string

	At  int
	Old int
	New int
}

// writeChanged writes the lines an edit changed as a diff has them:
// the number of the first, the lines as they were, each after "-", and
// as they are, each after "+".
func writeChanged(w *strings.Builder, req changedRequest) {
	// The lines are whole: from the start of the first the edit is in
	// to the end of the last, which is as far after the edit on either
	// side, as what follows it is the same text.
	var (
		start  = strings.LastIndexByte(req.Before[:req.At], '\n') + 1
		before = req.At + req.Old
		after  = req.At + req.New
	)
	// A side that ends with its line, or has no line left, takes none
	// of the next.
	ends := func(text string, end int) bool {
		return end == start || text[end-1] == '\n'
	}
	if !ends(req.Before, before) || !ends(req.After, after) {
		rest := len(req.Before) - before
		if i := strings.IndexByte(req.Before[before:], '\n'); i >= 0 {
			rest = i + 1
		}
		before += rest
		after += rest
	}
	fmt.Fprintf(w, "@@ line %d @@\n", strings.Count(req.Before[:start], "\n")+1)
	for _, side := range []struct {
		mark  string
		lines string
	}{
		{
			mark:  "-",
			lines: req.Before[start:before],
		},
		{
			mark:  "+",
			lines: req.After[start:after],
		},
	} {
		for line := range strings.Lines(side.lines) {
			w.WriteString(side.mark)
			w.WriteString(strings.TrimRight(line, "\n"))
			w.WriteString("\n")
		}
	}
}
