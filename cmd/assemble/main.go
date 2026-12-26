// Command assemble is the single process for every Assemble service.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway" // pragma: allowlist secret
)

func main() {
	os.Exit(dispatch(os.Args[1:]))
}

func dispatch(args []string) int {
	if len(args) == 0 {
		usage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		usage(os.Stdout)
		return 0
	case "all":
		return runAll(args[1:])
	case "healthcheck":
		return runFn(args[1:], "healthcheck", gateway.Healthcheck)
	default:
		for _, s := range serviceList {
			if s.name == args[0] {
				return s.runArgs(args[1:])
			}
		}
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage(os.Stderr)
		return 2
	}
}

func runAll(args []string) int {
	if len(args) != 0 {
		usage(os.Stderr)
		return 2
	}
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		deps := runtime.Deps{Handlers: make(map[string]http.Handler, len(serviceList))}
		for _, s := range serviceList {
			h, err := s.mount(ctx, a, deps)
			if err != nil {
				return fmt.Errorf("%s: %w", s.name, err)
			}
			if h != nil {
				deps.Handlers[s.name] = h
			}
		}
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
	return 0
}

func (s command) runArgs(args []string) int {
	sub := "serve"
	if len(args) > 0 {
		sub = args[0]
	}
	if len(args) > 1 || !contains(s.subs, sub) {
		usage(os.Stderr)
		return 2
	}
	switch sub {
	case "serve":
		if err := s.run(); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", s.name, err)
			return 1
		}
		return 0
	case "healthcheck":
		return runFn(nil, s.name+" healthcheck", s.health)
	case "migrate":
		if err := s.migrate(); err != nil {
			fmt.Fprintf(os.Stderr, "%s migrate: %v\n", s.name, err)
			return 1
		}
		return 0
	default:
		usage(os.Stderr)
		return 2
	}
}

func runFn(args []string, name string, fn func() error) int {
	if len(args) != 0 || fn == nil {
		usage(os.Stderr)
		return 2
	}
	if err := fn(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	return 0
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "usage: assemble <command>\n\n")
	fmt.Fprintf(w, "  all\n        Run every service in one process. Accounts, stations, the board, and artifacts are called in-process.\n")
	fmt.Fprintf(w, "  healthcheck\n        Probe the public gateway listener (for assemble all).\n")
	for _, s := range serviceList {
		fmt.Fprintf(w, "  %s [%s]\n        %s\n", s.name, strings.Join(s.subs, "|"), s.summary)
	}
}
