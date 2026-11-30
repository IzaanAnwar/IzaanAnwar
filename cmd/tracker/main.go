package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
	"github.com/IzaanAnwar/IzaanAnwar/internal/github"
	"github.com/IzaanAnwar/IzaanAnwar/internal/render"
	"github.com/IzaanAnwar/IzaanAnwar/internal/tracker"
)

const (
	failure        = 1
	usageError     = 2
	authRejected   = 3
	accountWarning = 4
)

const usage = `Usage: tracker COMMAND [flags]
  doctor     Check GitHub identities, public visibility signals, and historical calendars
  sync       Update recent or missing days, reconcile monthly, and render the profile
  backfill   Fetch missing historical coverage and render the profile
  reconcile  Refetch all years and render the profile
  render     Regenerate the profile from local archives and configuration
  archive    Mark --account USERNAME as archived and render the profile
  status     Report local account state and coverage
Use tracker COMMAND --help for command flags.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	result := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(result)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	report := func(err error, code int) int {
		fmt.Fprintln(stderr, "tracker:", err)
		return code
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return usageError
	}
	command := args[0]
	if command == "-h" || command == "--help" || command == "help" {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	switch command {
	case "doctor", "sync", "backfill", "reconcile", "render", "archive", "status":
	default:
		return report(fmt.Errorf("unknown command %q", command), usageError)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "repository root")
	var account, viewer string
	var acceptReductions bool
	switch command {
	case "doctor", "backfill", "reconcile", "archive":
		flags.StringVar(&account, "account", "", "configured GitHub username")
	}
	if command == "doctor" {
		flags.StringVar(&viewer, "verify-viewer", "", "verify the user credential belongs to this GitHub login and exit")
	}
	if command == "reconcile" {
		flags.BoolVar(&acceptReductions, "accept-reductions", false, "accept reviewed suspicious reductions for --account")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return usageError
	}
	if flags.NArg() != 0 || ((command == "archive" || acceptReductions) && account == "") ||
		(viewer != "" && (account != "" || !config.ValidLogin(viewer))) {
		return report(errors.New("invalid arguments; see tracker "+command+" --help"), usageError)
	}

	client := github.New(os.Getenv("GH_TOKEN"))
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	if viewer != "" {
		login, err := client.Viewer(ctx)
		if err == nil && !strings.EqualFold(login, viewer) {
			err = fmt.Errorf("credential does not belong to %s", viewer)
		}
		if err != nil {
			return report(err, authRejected)
		}
		fmt.Fprintf(stdout, "Verified GitHub credential for @%s\n", login)
		return 0
	}

	if command != "status" && command != "doctor" {
		lock := filepath.Join(*root, ".tracker-lock")
		if err := os.Mkdir(lock, 0700); err != nil {
			if errors.Is(err, os.ErrExist) {
				err = errors.New("archive is locked by another operation; see CONTRIBUTIONS.md")
			}
			return report(err, failure)
		}
		defer os.Remove(lock)
	}
	configPath := filepath.Join(*root, "accounts.yaml")
	cfg, err := config.Load(configPath)
	if err != nil {
		return report(err, failure)
	}
	store, err := archive.Load(filepath.Join(*root, "data"))
	if err != nil {
		return report(err, failure)
	}
	if command == "archive" {
		data, err := os.ReadFile(configPath)
		if err != nil {
			return report(err, failure)
		}
		archived, err := config.Archive(data, account)
		if err != nil {
			return report(err, failure)
		}
		if err := archive.WriteFile(configPath, archived); err != nil {
			return report(err, failure)
		}
		cfg, err = config.Load(configPath)
		if err != nil {
			return report(err, failure)
		}
	}
	if command == "status" {
		return status(cfg, store, stdout, report)
	}
	var syncErr error
	if command == "sync" || command == "backfill" || command == "reconcile" || command == "doctor" {
		engine := tracker.Engine{Config: cfg, Store: store, Client: client, Now: time.Now(), Output: stdout}
		syncErr = engine.Run(ctx, tracker.Options{Mode: command, Account: account, AcceptReductions: acceptReductions})
		if errors.Is(syncErr, github.ErrAuth) {
			return report(syncErr, authRejected)
		}
		if syncErr != nil && !tracker.APIOnly(syncErr) {
			return report(syncErr, failure)
		}
	}
	if command != "doctor" {
		accounts, err := render.Accounts(cfg, store)
		if err == nil {
			err = render.Render(*root, accounts)
		}
		if err != nil {
			return report(err, failure)
		}
	}
	if syncErr != nil {
		return report(syncErr, accountWarning)
	}
	return 0
}
