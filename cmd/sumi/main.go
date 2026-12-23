// Command sumi is a terminal client for WaniKani.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/termenv"

	"github.com/twinklingwitch/sumi/internal/api"
	"github.com/twinklingwitch/sumi/internal/config"
	"github.com/twinklingwitch/sumi/internal/demo"
	"github.com/twinklingwitch/sumi/internal/store"
	"github.com/twinklingwitch/sumi/internal/ui"
)

// Set at build time with -ldflags "-X main.version=…".
var (
	version = ""
	commit  = ""
)

// initVersion fills in version information for builds made without the
// Makefile's -ldflags (for example `go install …@latest`).
func initVersion() {
	bi, ok := debug.ReadBuildInfo()
	if version == "" {
		version = "dev"
		if ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			version = shortVersion(bi.Main.Version)
		}
	}
	if commit == "" && ok {
		for _, st := range bi.Settings {
			if st.Key == "vcs.revision" && len(st.Value) >= 7 {
				commit = st.Value[:7]
			}
		}
	}
	if commit == "" {
		commit = "unknown"
	}
}

// shortVersion shows a pseudo-version, such as
// v0.0.0-20261217005050-6708aee6f0e1+dirty, as dev+6708aee.
func shortVersion(v string) string {
	base, _, _ := strings.Cut(v, "+")
	if parts := strings.Split(base, "-"); len(parts) >= 3 && len(parts[len(parts)-1]) == 12 {
		return "dev+" + parts[len(parts)-1][:7]
	}
	return v
}

// reportedError has already been shown to the user.
type reportedError struct{ error }

// flagErr converts an error from FlagSet.Parse, which prints its own.
func flagErr(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return reportedError{err}
}

const usage = `Sumi — a WaniKani client for the terminal

Usage:
  sumi [flags]            Open the interactive app
  sumi <command> [flags]

Commands:
  login        Store a WaniKani personal access token
  logout       Remove the stored token and local cache
  sync         Download changes and deliver anything queued
  status       Print lesson/review counts (for scripts and status bars)
  doctor       Check configuration, connectivity and dependencies
  version      Print version information

Flags:
  --demo       Explore Sumi with a built-in sample account (no token needed)
  --simple     Plain, Unix-style interface (mutt/newsboat-like keys and layout)
  --no-color   Disable colours (NO_COLOR is honoured too)
  --theme      Override colour theme: auto, dark or light
  -h, --help   Show help for a command

Environment:
  WANIKANI_API_TOKEN   Use this token instead of the stored credentials
  SUMI_HOME            Keep all config, cache and logs under this directory
  SUMI_API_URL         Override the API endpoint (default https://api.wanikani.com/v2)

Unofficial client. Not affiliated with Tofugu LLC or WaniKani.
`

func main() {
	initVersion()
	if err := run(os.Args[1:]); err != nil {
		if !errors.As(err, new(reportedError)) {
			fmt.Fprintln(os.Stderr, "sumi: "+err.Error())
		}
		os.Exit(1)
	}
}

func userAgent() string { return "sumi/" + version + " (+terminal client)" }

func run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		switch a := args[0]; {
		case a == "--version" || a == "-version":
			cmd = "version"
		case !strings.HasPrefix(a, "-"):
			cmd, args = a, args[1:]
		}
	}
	switch cmd {
	case "", "tui", "open":
		return runTUI(args)
	case "login":
		return runLogin(args)
	case "logout":
		return runLogout(args)
	case "sync":
		return runSync(args)
	case "status":
		return runStatus(args)
	case "doctor":
		return runDoctor(args)
	case "version":
		fmt.Printf("sumi %s (%s)\n", version, commit)
		return nil
	case "help":
		fmt.Print(usage)
		return nil
	case "_demo-server":
		// Development aid: serve the demo API until interrupted.
		srv := demo.Start()
		defer srv.Close()
		fmt.Println(srv.URL())
		fmt.Println("token:", demo.Token)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		<-ctx.Done()
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: sumi %s [flags]\n\nFlags:\n", name)
		fs.PrintDefaults()
	}
	return fs
}

// maxLogSize is when the log is moved to sumi.log.old.
const maxLogSize = 1 << 20

type runtimeEnv struct {
	paths    config.Paths
	settings config.Settings
	token    string
	tokenSrc config.TokenSource
	store    *store.Store
	logger   *log.Logger
	logFile  io.Closer
	baseURL  string
	cleanup  func()
	locked   bool // no other copy of Sumi can change the data
}

// lockMode says what a command does about another running copy of Sumi.
type lockMode int

const (
	lockNone lockMode = iota // only reads local data
	lockTry                  // changes it if possible
	lockMust                 // changes it
)

// lockWait allows for a `sumi sync` run from cron to finish first.
var lockWait = 3 * time.Second

func lockData(dir string, mode lockMode) (unlock func(), err error) {
	deadline := time.Now().Add(lockWait)
	for {
		unlock, err = store.Lock(dir)
		if !errors.Is(err, store.ErrLocked) || mode == lockTry || time.Now().After(deadline) {
			return unlock, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func setup(isDemo bool, mode lockMode) (*runtimeEnv, error) {
	re := &runtimeEnv{cleanup: func() {}}
	ready := false
	defer func() {
		if !ready {
			re.close()
		}
	}()
	var srv *demo.Server
	if isDemo {
		dir, err := os.MkdirTemp("", "sumi-demo-*")
		if err != nil {
			return nil, err
		}
		re.paths = config.Paths{ConfigDir: dir + "/config", CacheDir: dir + "/cache", StateDir: dir + "/state"}
		srv = demo.Start()
		re.baseURL = srv.URL()
		re.token, re.tokenSrc = demo.Token, config.TokenFromFile
		re.cleanup = func() { srv.Close(); _ = os.RemoveAll(dir) }
	} else {
		p, err := config.DefaultPaths()
		if err != nil {
			return nil, err
		}
		re.paths = p
		re.baseURL = os.Getenv("SUMI_API_URL")
	}
	if err := re.paths.Ensure(); err != nil {
		return nil, err
	}
	if mode != lockNone && !isDemo {
		unlock, err := lockData(re.paths.DataDir(), mode)
		switch {
		case err == nil:
			re.locked = true
			re.cleanup = unlock
		case !errors.Is(err, store.ErrLocked) || mode == lockMust:
			return nil, err
		}
	}
	s, err := config.LoadSettings(re.paths)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}
	re.settings = s
	if !isDemo {
		re.token, re.tokenSrc, err = config.LoadToken(re.paths)
		if err != nil {
			return nil, err
		}
	}
	if fi, err := os.Stat(re.paths.LogFile()); err == nil && fi.Size() > maxLogSize {
		_ = os.Rename(re.paths.LogFile(), re.paths.LogFile()+".old")
	}
	lf, err := os.OpenFile(re.paths.LogFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		re.logger = log.New(io.Discard, "", 0)
	} else {
		re.logger = log.New(lf, "", log.LstdFlags)
		re.logFile = lf
	}
	re.store, err = store.Open(re.paths.DataDir())
	if err != nil {
		// Never delete it here: it may hold answers not yet delivered.
		return nil, err
	}
	if msg := re.store.Recovered(); msg != "" {
		re.logger.Print(msg)
		fmt.Fprintln(os.Stderr, "warning:", msg)
	}
	ready = true
	return re, nil
}

func (re *runtimeEnv) client(token string) *api.Client {
	c := api.New(token, userAgent())
	if re.baseURL != "" {
		c.BaseURL = re.baseURL
	}
	return c
}

func (re *runtimeEnv) close() {
	if re.logFile != nil {
		re.logFile.Close()
	}
	re.cleanup()
}

func runTUI(args []string) error {
	fs := newFlags("")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	isDemo := fs.Bool("demo", false, "use a built-in sample account")
	theme := fs.String("theme", "", "colour theme: auto, dark or light")
	simple := fs.Bool("simple", false, "plain, Unix-style interface (also: \"simple\": true in config.json)")
	noColor := fs.Bool("no-color", false, "disable colours (also honours NO_COLOR)")
	if err := fs.Parse(args); err != nil {
		return flagErr(err)
	}
	if !term.IsTerminal(os.Stdout.Fd()) {
		return errors.New("the interactive app needs a terminal; try `sumi status` for scripts")
	}
	re, err := setup(*isDemo, lockMust)
	if errors.Is(err, store.ErrLocked) {
		return errors.New("already running in another terminal; use that one, or quit it first")
	}
	if err != nil {
		return err
	}
	defer re.close()
	if *theme != "" {
		re.settings.Theme = *theme
		re.settings.Validate()
	}
	ui.ApplyTheme(re.settings.Theme)
	simpleSet := false
	fs.Visit(func(f *flag.Flag) { simpleSet = simpleSet || f.Name == "simple" })
	if (simpleSet && *simple) || (!simpleSet && re.settings.Simple) {
		ui.SetPlain()
	}
	if *noColor || os.Getenv("NO_COLOR") != "" {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	re.logger.Printf("sumi %s starting (demo=%v)", version, *isDemo)

	env := &ui.Env{
		Store:     re.store,
		Paths:     re.paths,
		Settings:  &re.settings,
		Log:       re.logger,
		Version:   version,
		Demo:      *isDemo,
		TokenSrc:  re.tokenSrc,
		NewClient: re.client,
	}
	if re.token != "" {
		env.Client = re.client(re.token)
	}
	app := ui.NewApp(env)
	p := tea.NewProgram(app, tea.WithAltScreen())
	// Closing the terminal window sends SIGHUP, which would otherwise kill
	// the process before the last answer is saved.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		for range hup {
			p.Quit()
		}
	}()
	_, err = p.Run()
	app.Shutdown()
	return err
}

func runLogin(args []string) error {
	fs := newFlags("login")
	tokenFlag := fs.String("token", "", "token to store (otherwise read from the terminal or stdin)")
	if err := fs.Parse(args); err != nil {
		return flagErr(err)
	}
	re, err := setup(false, lockMust)
	if errors.Is(err, store.ErrLocked) {
		return errors.New("the app is running in another terminal; quit it first")
	}
	if err != nil {
		return err
	}
	defer re.close()
	tok := strings.TrimSpace(*tokenFlag)
	if tok == "" {
		if term.IsTerminal(os.Stdin.Fd()) {
			fmt.Println("Create a token at https://www.wanikani.com/settings/personal_access_tokens")
			fmt.Print("Paste your WaniKani API token: ")
			b, err := term.ReadPassword(os.Stdin.Fd())
			fmt.Println()
			if err != nil {
				return err
			}
			tok = strings.TrimSpace(string(b))
		} else {
			line, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil && err != io.EOF {
				return err
			}
			tok = strings.TrimSpace(line)
		}
	}
	if !config.ValidTokenShape(tok) {
		return errors.New("that doesn't look like a WaniKani v2 token (expected a 36-character UUID)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	u, err := re.client(tok).User(ctx)
	if err != nil {
		return fmt.Errorf("verifying token: %w", err)
	}
	if err := config.SaveToken(re.paths, tok); err != nil {
		return err
	}
	if n := re.store.SetUser(u.Data); n > 0 {
		fmt.Fprintf(os.Stderr, "warning: discarded %d undelivered changes that belonged to another account\n", n)
	}
	if err := re.store.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ Signed in as %s (level %d). Token saved to %s\n", u.Data.Username, u.Data.Level, re.paths.CredentialFile())
	fmt.Println("  Run `sumi` to open the app.")
	return nil
}

func runLogout(args []string) error {
	fs := newFlags("logout")
	keep := fs.Bool("keep-cache", false, "keep downloaded data")
	if err := fs.Parse(args); err != nil {
		return flagErr(err)
	}
	re, err := setup(false, lockMust)
	if errors.Is(err, store.ErrLocked) {
		return errors.New("the app is running in another terminal; quit it first")
	}
	if err != nil {
		return err
	}
	defer re.close()
	if n := len(re.store.Pending()); n > 0 && !*keep {
		fmt.Fprintf(os.Stderr, "warning: %d queued changes have not been delivered and will be discarded\n", n)
	}
	if err := config.DeleteToken(re.paths); err != nil {
		return err
	}
	if !*keep {
		if err := re.store.Clear(); err != nil {
			return err
		}
	}
	fmt.Println("✓ Signed out.")
	if v := re.tokenSrc.EnvVar(); v != "" {
		fmt.Printf("  Note: %s is still set in your environment.\n", v)
	}
	return nil
}

func runSync(args []string) error {
	fs := newFlags("sync")
	full := fs.Bool("full", false, "discard cursors and re-download everything")
	quiet := fs.Bool("quiet", false, "only print errors")
	if err := fs.Parse(args); err != nil {
		return flagErr(err)
	}
	re, err := setup(false, lockMust)
	if errors.Is(err, store.ErrLocked) {
		// Not a failure: a sync from cron may well meet a running app.
		if !*quiet {
			fmt.Fprintln(os.Stderr, "Sumi is running and keeps itself in sync; nothing done. Press ctrl+r there to sync now.")
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer re.close()
	if re.token == "" {
		return errors.New("not signed in; run `sumi login` first")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tty := term.IsTerminal(os.Stderr.Fd()) && !*quiet
	rep, err := re.store.Sync(ctx, re.client(re.token), *full, func(p store.Progress) {
		if !tty {
			return
		}
		line := p.Stage
		if p.Total > 0 {
			line = fmt.Sprintf("%s %d/%d", p.Stage, p.Done, p.Total)
		}
		fmt.Fprintf(os.Stderr, "\r\x1b[2K  ⟳ %s", line)
	})
	if tty {
		fmt.Fprint(os.Stderr, "\r\x1b[2K")
	}
	for _, r := range rep.Reasons {
		re.logger.Print("queued change ", r)
	}
	if rep.Dropped > 0 {
		fmt.Fprintf(os.Stderr, "warning: %d queued changes were declined and dropped; see %s\n", rep.Dropped, re.paths.LogFile())
	}
	if rep.Blocked > 0 {
		fmt.Fprintf(os.Stderr, "warning: %d queued changes can't be sent: the token lacks permission (reviews:create, assignments:start, study_materials:create and :update)\n", rep.Blocked)
	}
	if err != nil {
		return err
	}
	if !*quiet {
		kind := "Incremental"
		if rep.Full {
			kind = "Full"
		}
		fmt.Printf("✓ %s sync in %s — %d subjects, %d assignments, %d statistics updated",
			kind, rep.Duration.Round(time.Millisecond), rep.Subjects, rep.Assignments, rep.Statistics)
		if rep.Flushed > 0 {
			fmt.Printf(", %d queued changes delivered", rep.Flushed)
		}
		fmt.Println()
	}
	return nil
}

func runStatus(args []string) error {
	fs := newFlags("status")
	asJSON := fs.Bool("json", false, "print JSON")
	format := fs.String("format", "", "custom format, e.g. '{lessons}L {reviews}R'. Fields: lessons reviews level next next24h pending user")
	doSync := fs.Bool("sync", false, "sync before printing")
	if err := fs.Parse(args); err != nil {
		return flagErr(err)
	}
	mode := lockNone
	if *doSync {
		mode = lockTry // a running app does the syncing itself
	}
	re, err := setup(false, mode)
	if err != nil {
		return err
	}
	defer re.close()
	if *doSync && re.locked && re.token != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := re.store.Sync(ctx, re.client(re.token), false, nil); err != nil {
			fmt.Fprintln(os.Stderr, "warning: sync failed:", err)
		}
	}
	if !re.store.HasData() {
		return errors.New("no local data; run `sumi sync` first")
	}
	now := time.Now()
	u := re.store.User()
	lessons := len(re.store.AvailableLessons())
	reviews := len(re.store.AvailableReviews(now))
	next := ""
	if t := re.store.NextReviewAt(now); t != nil {
		next = t.Format(time.RFC3339)
	}
	sum24 := 0
	for _, v := range re.store.Forecast(now, 24) {
		sum24 += v
	}
	fields := map[string]any{
		"user": u.Username, "level": u.Level, "lessons": lessons, "reviews": reviews,
		"next": next, "next24h": sum24, "pending": len(re.store.Pending()),
		"last_sync": re.store.LastSync().Format(time.RFC3339),
	}
	switch {
	case *asJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(fields)
	case *format != "":
		out := *format
		for k, v := range fields {
			out = strings.ReplaceAll(out, "{"+k+"}", fmt.Sprint(v))
		}
		fmt.Println(out)
	default:
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "User\t%s (level %d)\n", u.Username, u.Level)
		fmt.Fprintf(tw, "Lessons\t%d\n", lessons)
		fmt.Fprintf(tw, "Reviews\t%d\n", reviews)
		if t := re.store.NextReviewAt(now); t != nil && reviews == 0 {
			fmt.Fprintf(tw, "Next review\t%s\n", t.Local().Format("Mon 15:04"))
		}
		fmt.Fprintf(tw, "Next 24h\t%d\n", sum24)
		if p := len(re.store.Pending()); p > 0 {
			fmt.Fprintf(tw, "Queued\t%d (run `sumi sync`)\n", p)
		}
		fmt.Fprintf(tw, "Last sync\t%s\n", re.store.LastSync().Local().Format("2 Jan 15:04"))
		tw.Flush()
	}
	return nil
}

func runDoctor(args []string) error {
	fs := newFlags("doctor")
	if err := fs.Parse(args); err != nil {
		return flagErr(err)
	}
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render("✓")
	bad := lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render("✕")
	warn := lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Render("!")
	re, err := setup(false, lockNone)
	if err != nil {
		fmt.Println(bad, "Setup:", err)
		return err
	}
	defer re.close()
	fmt.Printf("Sumi %s\n\n", version)
	fmt.Println(ok, "Config  ", re.paths.SettingsFile())
	fmt.Println(ok, "Cache   ", re.paths.CacheDir)
	fmt.Println(ok, "Log     ", re.paths.LogFile())
	failed := false
	if re.token == "" {
		fmt.Println(bad, "Token    not configured — run `sumi login`")
		failed = true
	} else {
		fmt.Println(ok, "Token   ", re.tokenSrc)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		start := time.Now()
		u, err := re.client(re.token).User(ctx)
		if err != nil {
			fmt.Println(bad, "API     ", err)
			failed = true
		} else {
			fmt.Printf("%s API      reachable in %s · signed in as %s (level %d)\n", ok, time.Since(start).Round(time.Millisecond), u.Data.Username, u.Data.Level)
		}
	}
	if re.store.HasData() {
		fmt.Printf("%s Data     %d subjects · last sync %s\n", ok, re.store.SubjectCount(), re.store.LastSync().Local().Format("2 Jan 15:04"))
	} else {
		fmt.Println(warn, "Data     not downloaded yet — run `sumi sync`")
	}
	if n := len(re.store.Pending()); n > 0 {
		fmt.Printf("%s Queue    %d changes waiting to be delivered\n", warn, n)
	}
	for _, p := range []string{"mpv", "ffplay", "mpg123", "afplay", "cvlc"} {
		if path, err := lookPath(p); err == nil {
			fmt.Println(ok, "Audio   ", path)
			goto done
		}
	}
	fmt.Println(warn, "Audio    no player found (optional: install mpv for pronunciation audio)")
done:
	if failed {
		return errors.New("some checks failed")
	}
	return nil
}
